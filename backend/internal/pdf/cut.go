package pdf

import (
	"errors"
	"fmt"
	"strings"
)

// PieceMove cuts a rectangle out of a page and moves it. Every number is a
// fraction of the page as it is shown (top left is 0, 0; bottom right is
// 1, 1), so it does not depend on the page's size or rotation.
type PieceMove struct {
	Page int     `json:"page"`
	X    float64 `json:"x"` // the piece: its top left corner and size
	Y    float64 `json:"y"`
	W    float64 `json:"w"`
	H    float64 `json:"h"`
	DX   float64 `json:"dx"` // how far it moves
	DY   float64 `json:"dy"`
}

// view returns the matrix that turns PDF space into the page as it is shown
// (y down, rotation applied) and the size of the shown page.
func (pg page) view() (base matrix, w, h float64) {
	x0, y0, x1, y1 := pg.box[0], pg.box[1], pg.box[2], pg.box[3]
	w, h = x1-x0, y1-y0
	base = matrix{1, 0, 0, -1, -x0, y1}
	switch pg.rotate {
	case 90:
		base, w, h = matrix{0, 1, 1, 0, -y0, -x0}, h, w
	case 180:
		base = matrix{-1, 0, 0, 1, x1, -y0}
	case 270:
		base, w, h = matrix{0, -1, -1, 0, y1, x1}, h, w
	}
	return base, w, h
}

// LongestSide is the longest side any page has, as it is shown, in points.
func (d *Doc) LongestSide() float64 {
	longest := 0.0
	for _, pg := range d.pages() {
		_, w, h := pg.view()
		longest = max(longest, w, h)
	}
	return longest
}

// invert returns the matrix that undoes m.
func (m matrix) invert() matrix {
	det := m[0]*m[3] - m[1]*m[2]
	if det == 0 {
		return identity
	}
	return matrix{
		m[3] / det, -m[1] / det,
		-m[2] / det, m[0] / det,
		(m[2]*m[5] - m[3]*m[4]) / det, (m[1]*m[4] - m[0]*m[5]) / det,
	}
}

// MovePiece moves a piece of a page to another place on the same page and
// returns the PDF with an incremental update appended. Whatever the piece
// covered turns white, as the paper is, and what was under its new place is
// covered by it.
//
// The page content is not rewritten: a copy of it is kept as a form XObject
// and drawn again, clipped to the piece and shifted, after a white
// rectangle over the old place. So text, images and vector drawings move
// alike. Operators that were already on the page keep their numbers, so
// text edits and clicks made before still match. Text inside the moved
// piece is a picture of the text from then on: it cannot be edited.
func (d *Doc) MovePiece(req PieceMove) ([]byte, error) {
	pages := d.pages()
	if req.Page < 0 || req.Page >= len(pages) {
		return nil, errors.New("page out of range")
	}
	// The piece stays inside the page, and so does the place it moves to.
	x0, y0 := clamp(req.X, 0, 1), clamp(req.Y, 0, 1)
	w, h := clamp(req.W, 0, 1-x0), clamp(req.H, 0, 1-y0)
	if w < 0.001 || h < 0.001 {
		return nil, errors.New("the piece is empty")
	}
	dx, dy := clamp(req.DX, -x0, 1-x0-w), clamp(req.DY, -y0, 1-y0-h)
	if abs64(dx) < 0.0005 && abs64(dy) < 0.0005 {
		return d.data, nil
	}

	pg := pages[req.Page]
	base, pw, ph := pg.view()
	to := base.invert()

	// The piece and its move in PDF space.
	cx0, cy0, cx1, cy1 := 1e9, 1e9, -1e9, -1e9
	for _, c := range [][2]float64{{x0, y0}, {x0 + w, y0}, {x0, y0 + h}, {x0 + w, y0 + h}} {
		x, y := to.apply(c[0]*pw, c[1]*ph)
		cx0, cy0, cx1, cy1 = min(cx0, x), min(cy0, y), max(cx1, x), max(cy1, y)
	}
	mx, my := dx*pw, dy*ph
	moveX, moveY := mx*to[0]+my*to[2], mx*to[1]+my*to[3]

	content := d.content(pg)
	depth := 0 // q operators still open at the end of the page: close them first
	for _, o := range parseContent(content) {
		switch o.name {
		case "q":
			depth++
		case "Q":
			depth = max(0, depth-1)
		}
	}

	// A copy of the page as it is now, to draw the piece from.
	formRes := pg.resources.clone()
	xobjects := d.dict(formRes["XObject"]).clone()
	name := Name("TinyCut1")
	for n := 2; xobjects[name] != nil; n++ {
		name = Name(fmt.Sprintf("TinyCut%d", n))
	}
	copyOf := flateStream(content)
	copyOf.Dict["Type"], copyOf.Dict["Subtype"] = Name("XObject"), Name("Form")
	copyOf.Dict["BBox"] = Array{pg.box[0], pg.box[1], pg.box[2], pg.box[3]}
	copyOf.Dict["Resources"] = formRes

	u := d.newUpdate()
	xobjects[name] = u.add(copyOf)
	res := formRes.clone()
	res["XObject"] = xobjects

	rect := fmt.Sprintf("%s %s %s %s re", fnum(cx0), fnum(cy0), fnum(cx1-cx0), fnum(cy1-cy0))
	moved := fmt.Sprintf("%s %s %s %s re", fnum(cx0+moveX), fnum(cy0+moveY), fnum(cx1-cx0), fnum(cy1-cy0))
	var tail strings.Builder
	tail.Write(content)
	tail.WriteString("\n")
	tail.WriteString(strings.Repeat("Q\n", depth))
	fmt.Fprintf(&tail, "q 1 1 1 rg %s f Q\n", rect)                                                  // the old place turns white
	fmt.Fprintf(&tail, "q 1 1 1 rg %s f Q\n", moved)                                                 // so does the new one: the piece is opaque
	fmt.Fprintf(&tail, "q 1 0 0 1 %s %s cm %s W n /%s Do Q\n", fnum(moveX), fnum(moveY), rect, name) // the piece, drawn again, shifted

	pd := u.edit(widget{pg.ref, pg.dict, true})
	pd["Contents"] = u.add(flateStream([]byte(tail.String())))
	pd["Resources"] = res
	return u.bytes(), nil
}

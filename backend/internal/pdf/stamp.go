package pdf

import (
	"errors"
	"fmt"
	"image"
	"image/color"
	"math"
	"strings"
)

var (
	ErrNoPage  = errors.New("pdf: there is no such page")
	ErrOffPage = errors.New("pdf: it doesn’t fit on the page")
)

// Stamp draws img on a page and returns the PDF with an incremental update
// appended. x and y are its top left corner and w its width, as fractions of the
// page as it is shown (see PieceMove); its height follows the shape of the
// picture. It is upright however the page is turned.
//
// The content of the page is not decoded into a new stream, so nothing of it is
// lost, whatever its filters: what was there is drawn between a new stream
// before it and one after it, which also draws the picture.
func (d *Doc) Stamp(page int, img image.Image, x, y, w float64) ([]byte, error) {
	pages := d.pages()
	if page < 0 || page >= len(pages) || pages[page].ref.Num == 0 {
		return nil, ErrNoPage
	}
	pg := pages[page]
	base, pw, ph := pg.view()
	size := img.Bounds()
	if size.Empty() || pw <= 0 || ph <= 0 {
		return nil, ErrOffPage
	}
	width := w * pw
	height := width * float64(size.Dy()) / float64(size.Dx())
	const slack = 1e-9 // of rounding, edge to edge
	// Written so that what is not a number fails.
	if !(x >= 0 && y >= 0 && w > 0 && x+w <= 1+slack && y+height/ph <= 1+slack) {
		return nil, ErrOffPage
	}
	// A picture is the unit square with its top left at (0, 1). First onto the
	// page as shown, then into the space of the PDF.
	place := matrix{width, 0, 0, -height, x * pw, y*ph + height}.mul(base.invert())
	for _, v := range place {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return nil, ErrOffPage
		}
	}

	res := pg.resources.clone()
	xobjects := d.dict(res["XObject"]).clone()
	name := Name("TinySign1")
	for n := 2; xobjects[name] != nil; n++ {
		name = Name(fmt.Sprintf("TinySign%d", n))
	}
	u := d.newUpdate()
	xobjects[name] = u.imageXObject(img)
	res["XObject"] = xobjects

	extra, open, text := d.unbalanced(pg)
	var before, after strings.Builder
	before.WriteString(strings.Repeat("q\n", 1+extra)) // one for each Q too many
	after.WriteString("\n")
	if text {
		after.WriteString("ET\n")
	}
	after.WriteString(strings.Repeat("Q\n", open+1))
	fmt.Fprintf(&after, "q %s cm /%s Do Q\n", place, name)

	contents := Array{u.add(flateStream([]byte(before.String())))}
	old := d.array(pg.dict["Contents"])
	if old == nil {
		old = Array{pg.dict["Contents"]}
	}
	for _, o := range old {
		if _, ok := o.(Ref); ok {
			if _, ok := d.Resolve(o).(*Stream); ok {
				contents = append(contents, o)
			}
		}
	}
	pd := u.edit(widget{pg.ref, pg.dict, true})
	pd["Contents"] = append(contents, u.add(flateStream([]byte(after.String()))))
	pd["Resources"] = res
	return u.bytes(), nil
}

// unbalanced is what the content of a page leaves undone: how many Q it has
// with nothing to restore, how many q are still open at its end, and whether a
// text object is.
func (d *Doc) unbalanced(pg page) (extra, open int, text bool) {
	for _, o := range parseContent(d.content(pg)) {
		switch o.name {
		case "q":
			open++
		case "Q":
			if open == 0 {
				extra++
			} else {
				open--
			}
		case "BT":
			text = true
		case "ET":
			text = false
		}
	}
	return extra, open, text
}

// imageXObject adds img as an image of 8 bit RGB, with its transparency in a
// soft mask.
func (u *update) imageXObject(img image.Image) Ref {
	b := img.Bounds()
	rgb := make([]byte, 0, 3*b.Dx()*b.Dy())
	alpha := make([]byte, 0, b.Dx()*b.Dy())
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			// Not premultiplied, as a PDF keeps color and transparency apart.
			c := color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA)
			rgb = append(rgb, c.R, c.G, c.B)
			alpha = append(alpha, c.A)
		}
	}
	xobject := func(data []byte, space Name) *Stream {
		s := flateStream(data)
		s.Dict["Type"], s.Dict["Subtype"] = Name("XObject"), Name("Image")
		s.Dict["Width"], s.Dict["Height"] = b.Dx(), b.Dy()
		s.Dict["ColorSpace"], s.Dict["BitsPerComponent"] = space, 8
		return s
	}
	picture := xobject(rgb, "DeviceRGB")
	picture.Dict["SMask"] = u.add(xobject(alpha, "DeviceGray"))
	return u.add(picture)
}

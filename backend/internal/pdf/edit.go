package pdf

import (
	"errors"
	"math"
	"strings"
	"unicode/utf16"
)

// ErrStale means the selection was made on an older version of the page.
var ErrStale = errors.New("the page changed since the text was selected, select it again")

// TextEdit is a replaced piece of text. Edits live in the PDF itself as
// "/TinyEdit <</Id n /Orig (...)>> BDC ... EMC" so they can be changed again.
type TextEdit struct {
	Page     int    `json:"page"`
	ID       int    `json:"id"`
	Original string `json:"original"`
	Text     string `json:"text"`
}

// TextPos points into the text of a run: data-r and a UTF-16 offset, as
// the browser's Selection API reports them.
type TextPos struct {
	Run    int `json:"run"`
	Offset int `json:"offset"`
}

// TextRequest either starts an edit from a selection (Start, End and
// Selected) or changes the text of an existing edit (Edit).
type TextRequest struct {
	Page     int      `json:"page"`
	Edit     int      `json:"edit,omitempty"`
	Start    *TextPos `json:"start,omitempty"`
	End      *TextPos `json:"end,omitempty"`
	Selected string   `json:"selected,omitempty"`
	Text     string   `json:"text"`
}

// EditText applies a text change to the page content and returns the PDF
// with an incremental update appended.
func (d *Doc) EditText(req TextRequest) ([]byte, TextEdit, error) {
	pages := d.pages()
	if req.Page < 0 || req.Page >= len(pages) {
		return nil, TextEdit{}, errors.New("page out of range")
	}
	pg := pages[req.Page]
	r, ops := d.renderPage(pg, req.Page, nil)

	var repl map[int][]op
	var edit TextEdit
	helv := false
	if req.Edit != 0 {
		var m *marker
		for _, mk := range r.markers {
			if mk.id == req.Edit && mk.end > mk.op {
				m = mk
			}
		}
		if m == nil {
			return nil, TextEdit{}, errors.New("edit not found")
		}
		var inner []op
		inner, helv = encodeOps(m.font, m.fontName, m.size, req.Text)
		repl = map[int][]op{m.op: append([]op{ops[m.op]}, inner...)}
		for i := m.op + 1; i < m.end; i++ {
			repl[i] = nil
		}
		edit = TextEdit{Page: req.Page, ID: m.id, Original: m.orig, Text: req.Text}
	} else {
		var err error
		if repl, edit, helv, err = r.newEdit(req, ops); err != nil {
			return nil, TextEdit{}, err
		}
	}

	out := make([]op, 0, len(ops)+8)
	for i, o := range ops {
		if p, ok := repl[i]; ok {
			out = append(out, p...)
		} else {
			out = append(out, o)
		}
	}
	u := d.newUpdate()
	pd := u.edit(widget{pg.ref, pg.dict, true})
	pd["Contents"] = u.add(flateStream(writeContent(out)))
	if helv {
		res := pg.resources.clone()
		fonts := d.dict(res["Font"]).clone()
		fonts["TPHelv"] = Dict{"Type": Name("Font"), "Subtype": Name("Type1"), "BaseFont": Name("Helvetica"), "Encoding": Name("WinAnsiEncoding")}
		res["Font"] = fonts
		pd["Resources"] = res
	}
	return u.bytes(), edit, nil
}

// newEdit wraps the selected glyphs in a TinyEdit marker. A selection
// inside one run keeps its exact glyphs; the text of later runs it covers
// is removed while their spacing is kept, so nothing else on the page moves.
func (r *renderer) newEdit(req TextRequest, ops []op) (map[int][]op, TextEdit, bool, error) {
	none := TextEdit{}
	if req.Start == nil || req.End == nil {
		return nil, none, false, errors.New("missing selection")
	}
	var involved []*run
	for _, rn := range r.runs {
		if rn.op >= req.Start.Run && rn.op <= req.End.Run {
			involved = append(involved, rn)
		}
	}
	if len(involved) == 0 || involved[0].op != req.Start.Run || involved[len(involved)-1].op != req.End.Run {
		return nil, none, false, ErrStale
	}
	sr, er := involved[0], involved[len(involved)-1]
	selected := ""
	for _, rn := range involved {
		if rn.edit != 0 {
			return nil, none, false, errors.New("the selection overlaps an earlier edit, change that one in the side panel")
		}
		lo, hi := 0, utf16Len(rn.text)
		if rn == sr {
			lo = req.Start.Offset
		}
		if rn == er {
			hi = req.End.Offset
		}
		selected += utf16Slice(rn.text, lo, hi)
	}
	if selected != req.Selected {
		return nil, none, false, ErrStale
	}
	a, b := glyphAt(sr, req.Start.Offset, true), glyphAt(er, req.End.Offset, false)
	if sr == er && a >= b {
		return nil, none, false, errors.New("select some text first")
	}

	id := 1
	for _, m := range r.markers {
		id = max(id, m.id+1)
	}
	var text strings.Builder
	for i, rn := range involved {
		lo, hi := 0, len(rn.glyphs)
		if rn == sr {
			lo = a
		}
		if rn == er {
			hi = b
		}
		if i > 0 && needsSpace(involved[i-1], rn, text.String()) {
			text.WriteByte(' ')
		}
		for _, g := range rn.glyphs[lo:hi] {
			text.WriteString(g.text)
		}
	}
	orig := text.String()

	var inner []op
	helv := false
	if sr == er {
		inner = tjOps(tjArray(sr, a, b, false, false))
	} else {
		inner, helv = encodeOps(sr.font, sr.fontName, sr.size, orig)
	}
	bdc := op{args: []Object{Name("TinyEdit"), Dict{"Id": id, "Orig": encodeText(orig)}}, name: "BDC"}

	repl := map[int][]op{}
	for _, rn := range involved {
		pieces := lineOps(ops[rn.op])
		n := len(rn.glyphs)
		switch {
		case rn == sr:
			pieces = append(pieces, tjOps(tjArray(sr, 0, a, true, true))...)
			pieces = append(pieces, bdc)
			pieces = append(pieces, inner...)
			pieces = append(pieces, op{name: "EMC"})
			if sr == er {
				pieces = append(pieces, tjOps(tjArray(sr, b, n, true, true))...)
			}
		case rn == er && b < n:
			skip := Array{tjNum(-rn.glyphs[b].x * 1000)}
			pieces = append(pieces, tjOps(append(skip, tjArray(rn, b, n, false, true)...))...)
		default:
			pieces = append(pieces, tjOps(Array{tjNum(-rn.adv * 1000)})...)
		}
		repl[rn.op] = pieces
	}
	return repl, TextEdit{Page: req.Page, ID: id, Original: orig, Text: orig}, helv, nil
}

// encodeOps shows text in the original font when it has every character,
// otherwise in Helvetica, switching back to the original font afterwards.
func encodeOps(f *font, name Name, size float64, text string) ([]op, bool) {
	if f != nil {
		if arr, ok := f.encode(text); ok {
			return tjOps(arr), false
		}
	}
	out := []op{
		{args: []Object{Name("TPHelv"), size}, name: "Tf"},
		{args: []Object{encodeHelv(text)}, name: "TJ"},
	}
	if name != "" {
		out = append(out, op{args: []Object{name, size}, name: "Tf"})
	}
	return out, true
}

func tjOps(arr Array) []op {
	if len(arr) == 0 {
		return nil
	}
	return []op{{args: []Object{arr}, name: "TJ"}}
}

// tjArray rebuilds glyphs [a,b) of a run as a TJ operand. lead keeps the
// adjustment before glyph a, trail the one after glyph b-1.
func tjArray(rn *run, a, b int, lead, trail bool) Array {
	var arr Array
	var cur []byte
	flush := func() {
		if len(cur) > 0 {
			arr = append(arr, String(cur))
			cur = nil
		}
	}
	kern := func(k float64) {
		if k != 0 {
			flush()
			arr = append(arr, tjNum(k))
		}
	}
	for i := a; i < b; i++ {
		if i > a || lead {
			kern(rn.glyphs[i].kern)
		}
		cur = append(cur, rn.glyphs[i].bytes...)
	}
	if trail {
		if b < len(rn.glyphs) {
			kern(rn.glyphs[b].kern)
		} else {
			kern(rn.trail)
		}
	}
	flush()
	return arr
}

func tjNum(v float64) Object {
	if r := math.Round(v); math.Abs(v-r) < 1e-6 {
		return int(r)
	}
	return math.Round(v*1000) / 1000
}

// lineOps keeps the line move of the ' and " operators when they are split.
func lineOps(o op) []op {
	switch o.name {
	case "'":
		return []op{{name: "T*"}}
	case "\"":
		if len(o.args) >= 3 {
			return []op{{args: o.args[0:1], name: "Tw"}, {args: o.args[1:2], name: "Tc"}, {name: "T*"}}
		}
	}
	return nil
}

// needsSpace reports whether two runs are visually apart, as when a PDF
// positions each word separately instead of drawing space characters.
func needsSpace(p, q *run, sofar string) bool {
	if strings.HasSuffix(sofar, " ") || strings.HasPrefix(q.text, " ") || sofar == "" {
		return false
	}
	ex, ey := p.trm.apply(p.adv, 0)
	sx, sy := q.trm.apply(0, 0)
	em := math.Hypot(p.trm[2], p.trm[3])
	return math.Hypot(sx-ex, sy-ey) > 0.15*em
}

// glyphAt maps a UTF-16 offset to a glyph index: the first glyph ending
// after it (start) or the first glyph starting at or after it (end).
func glyphAt(rn *run, off int, start bool) int {
	cu := 0
	for i, g := range rn.glyphs {
		l := utf16Len(g.text)
		if start && cu+l > off || !start && cu >= off {
			return i
		}
		cu += l
	}
	return len(rn.glyphs)
}

func utf16Len(s string) int { return len(utf16.Encode([]rune(s))) }

func utf16Slice(s string, lo, hi int) string {
	u := utf16.Encode([]rune(s))
	lo, hi = max(0, min(lo, len(u))), max(0, min(hi, len(u)))
	if lo >= hi {
		return ""
	}
	return string(utf16.Decode(u[lo:hi]))
}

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
		inner = fitOps(inner, emWidth(m.font, req.Text, m.tc, m.tw, m.size), m.fit, m.tz)
		repl = map[int][]op{m.op: append([]op{ops[m.op]}, inner...)}
		for i := m.op + 1; i < m.end; i++ {
			repl[i] = nil
		}
		edit = TextEdit{Page: req.Page, ID: m.id, Original: m.orig, Text: req.Text}
	} else {
		if e, ok := r.exactEdit(req); ok {
			return d.data, e, nil // the selection is an existing edit: reuse it
		}
		nextID := r.lastID + 1 // ids are never reused, even for dissolved edits
		// Earlier edits the selection touches become plain text again; the
		// new edit takes their place. The operator count stays the same, so
		// the run numbers of the selection still match.
		if ids := r.overlapping(req); len(ids) > 0 {
			for _, m := range r.markers {
				if ids[m.id] && m.end > m.op {
					ops[m.op] = op{args: []Object{Name("TinyPrev"), Dict{"Id": m.id}}, name: "BDC"}
				}
			}
			r = d.renderOps(pg, req.Page, nil, ops)
		}
		var err error
		if repl, edit, helv, err = r.newEdit(req, ops, nextID); err != nil {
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
// involved lists the runs a selection spans, nil when it does not match
// the page (made on an older version of it).
func (r *renderer) involved(req TextRequest) []*run {
	if req.Start == nil || req.End == nil {
		return nil
	}
	var out []*run
	for _, rn := range r.runs {
		if rn.op >= req.Start.Run && rn.op <= req.End.Run {
			out = append(out, rn)
		}
	}
	if len(out) == 0 || out[0].op != req.Start.Run || out[len(out)-1].op != req.End.Run {
		return nil
	}
	return out
}

// overlapping returns the ids of earlier edits the selection touches.
func (r *renderer) overlapping(req TextRequest) map[int]bool {
	ids := map[int]bool{}
	for _, rn := range r.involved(req) {
		if rn.edit != 0 {
			ids[rn.edit] = true
		}
	}
	return ids
}

// exactEdit reports whether the selection covers exactly one earlier edit:
// all of its text and nothing else.
func (r *renderer) exactEdit(req TextRequest) (TextEdit, bool) {
	inv := r.involved(req)
	if len(inv) == 0 || inv[0].edit == 0 || req.Start.Offset != 0 || req.End.Offset != utf16Len(inv[len(inv)-1].text) {
		return TextEdit{}, false
	}
	id, n := inv[0].edit, 0
	for _, rn := range inv {
		if rn.edit != id {
			return TextEdit{}, false
		}
	}
	for _, rn := range r.runs {
		if rn.edit == id {
			n++
		}
	}
	for _, m := range r.markers {
		if m.id == id && n == len(inv) && m.text == req.Selected {
			return TextEdit{Page: req.Page, ID: m.id, Original: m.orig, Text: m.text}, true
		}
	}
	return TextEdit{}, false
}

func (r *renderer) newEdit(req TextRequest, ops []op, nextID int) (map[int][]op, TextEdit, bool, error) {
	none := TextEdit{}
	if req.Start == nil || req.End == nil {
		return nil, none, false, errors.New("missing selection")
	}
	involved := r.involved(req)
	if involved == nil {
		return nil, none, false, ErrStale
	}
	sr, er := involved[0], involved[len(involved)-1]
	selected := ""
	for _, rn := range involved {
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

	id := nextID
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
	fit, tz := r.room(involved, a, b), sr.th*100
	if sr == er {
		inner = tjOps(tjArray(sr, a, b, false, false))
	} else {
		inner, helv = encodeOps(sr.font, sr.fontName, sr.size, orig)
		inner = fitOps(inner, emWidth(sr.font, orig, sr.tc, sr.tw, sr.size), fit, tz)
	}
	props := Dict{"Id": id, "Orig": encodeText(orig)}
	if fit > 0 {
		props["Fit"], props["Tz"] = tjNum(fit), tjNum(tz)
	}
	bdc := op{args: []Object{Name("TinyEdit"), props}, name: "BDC"}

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

// room measures, in em of the first run's font, how far an edit starting
// at glyph a may extend: up to the next text on the same line, or the right
// edge of the page's text when nothing follows. Text of the same run that
// comes after the selection moves along with the edit, so it is subtracted.
// It never returns less than the width of the selection. 0 means no limit.
func (r *renderer) room(involved []*run, a, b int) float64 {
	sr, er := involved[0], involved[len(involved)-1]
	unit := math.Hypot(sr.trm[0], sr.trm[1]) // user space length of 1 em
	em := math.Hypot(sr.trm[2], sr.trm[3])
	if unit == 0 || em == 0 {
		return 0
	}
	ux, uy := sr.trm[0]/unit, sr.trm[1]/unit
	px, py := sr.trm.apply(glyphX(sr, a), 0)
	along := func(m matrix, x float64) (dist float64, sameLine bool) {
		qx, qy := m.apply(x, 0)
		dx, dy := qx-px, qy-py
		return dx*ux + dy*uy, math.Abs(dx*uy-dy*ux) < 0.4*em
	}
	skip := map[*run]bool{}
	for _, rn := range involved {
		skip[rn] = true
	}
	edge, next := 0.0, math.Inf(1)
	for _, rn := range r.runs {
		l := math.Hypot(rn.trm[0], rn.trm[1])
		if strings.TrimSpace(rn.text) == "" || l == 0 || (rn.trm[0]*ux+rn.trm[1]*uy)/l < 0.99 {
			continue // blank or drawn in another direction
		}
		if d, _ := along(rn.trm, rn.adv); d > edge {
			edge = d
		}
		if d, line := along(rn.trm, 0); !skip[rn] && line && d > 0.01*em && d < next {
			next = d
		}
	}
	follow := 0.0
	if b < len(er.glyphs) {
		if sr == er {
			follow = (sr.adv - sr.glyphs[b].x) * unit
		} else if d, _ := along(er.trm, er.glyphs[b].x); d < next {
			next = d
		}
	}
	limit := edge
	if !math.IsInf(next, 1) {
		limit = min(edge, next-0.25*unit) // keep about a space before it
	}
	if limit <= 0 {
		return 0
	}
	selected, _ := along(er.trm, glyphX(er, b))
	return max(selected, limit-follow) / unit
}

// glyphX is where glyph i of a run starts, in em from the run start.
func glyphX(rn *run, i int) float64 {
	if i < len(rn.glyphs) {
		return rn.glyphs[i].x
	}
	return rn.adv
}

// emWidth measures text the way encodeOps draws it, in em.
func emWidth(f *font, text string, tc, tw, size float64) float64 {
	var arr Array
	ok := false
	if f != nil {
		arr, ok = f.encode(text)
	}
	if !ok {
		f, arr = helvFont, encodeHelv(text)
	}
	w := 0.0
	for _, e := range arr {
		switch v := e.(type) {
		case String:
			for _, g := range f.glyphs(v) {
				w += g.w
				if size != 0 {
					extra := tc
					if g.space {
						extra += tw
					}
					w += extra / size
				}
			}
		case int:
			w -= float64(v) / 1000
		}
	}
	return w
}

// minSqueeze is the narrowest horizontal scale used to fit longer text.
const minSqueeze = 0.4

// fitOps narrows text that is wider than its room with horizontal scaling
// (Tz), so it does not run over the text that follows it.
func fitOps(inner []op, width, fit, tz float64) []op {
	if fit <= 0 || width <= fit*1.001 {
		return inner
	}
	if tz <= 0 {
		tz = 100
	}
	scale := max(minSqueeze, fit/width)
	out := []op{{args: []Object{tjNum(tz * scale)}, name: "Tz"}}
	out = append(out, inner...)
	return append(out, op{args: []Object{tjNum(tz)}, name: "Tz"})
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

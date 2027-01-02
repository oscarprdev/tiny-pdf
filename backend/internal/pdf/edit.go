package pdf

import (
	"errors"
	"math"
	"sort"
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
		width := emWidth(m.font, req.Text, m.tc, m.tw, m.size)
		repl = map[int][]op{}

		// The text after the edit follows its new width. Positions are
		// relative to the page as it is now, so this works the same for
		// the first change and for every later one.
		var mine []*run
		for _, rn := range r.runs {
			if rn.edit == m.id {
				mine = append(mine, rn)
			}
		}
		if len(mine) > 0 && unitOf(mine[0]) > 0 {
			first := mine[0]
			fl := r.layout(mine, 0, len(mine[len(mine)-1].glyphs))
			unit := unitOf(first)
			normal := unit // length of 1 em before squeezing
			if m.tz > 0 && first.th > 0 {
				normal = unit / first.th * m.tz / 100
			}
			newUnit := normal * squeeze(width, m.fit)
			// Text before this one may have pushed it along: keep that.
			lead := 0.0
			if len(first.glyphs) > 0 {
				lead = glyphX(first, 0) * unit
			}
			if lead != 0 {
				inner = append(tjOps(Array{tjNum(-lead / newUnit * 1000)}), inner...)
			}
			oldW := -lead
			adv := map[*run]float64{}
			for _, rn := range mine {
				oldW += rn.adv * unitOf(rn)
				adv[rn] = -rn.adv * unitOf(rn) // the old text goes away
			}
			newW := width * newUnit
			adv[first] += lead + newW
			r.reflow(fl, adv, newW-oldW, ops, repl)
		}
		inner = fitOps(inner, width, m.fit, m.tz)
		repl[m.op] = append([]op{ops[m.op]}, inner...)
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
	data, err := u.bytes()
	if err != nil {
		return nil, TextEdit{}, err
	}
	return data, edit, nil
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
	fl := r.layout(involved, a, b)
	fit, tz := fl.fit, sr.th*100
	adv, delta := map[*run]float64{}, 0.0
	if sr == er {
		inner = tjOps(tjArray(sr, a, b, false, false))
	} else {
		width := emWidth(sr.font, orig, sr.tc, sr.tw, sr.size)
		inner, helv = encodeOps(sr.font, sr.fontName, sr.size, orig)
		inner = fitOps(inner, width, fit, tz)
		newW := width * squeeze(width, fit) * fl.unit
		adv[sr] = newW - (sr.adv-glyphX(sr, a))*fl.unit // the rest of the first run goes away
		delta = newW - fl.span
	}
	props := Dict{"Id": id, "Orig": encodeText(orig)}
	if fit > 0 {
		props["Fit"], props["Tz"] = tjNum(fit), tjNum(tz)
	}
	bdc := op{args: []Object{Name("TinyEdit"), props}, name: "BDC"}

	repl := map[int][]op{}
	moved := r.reflow(fl, adv, delta, ops, repl)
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
			skip := Array{tjNum(-(rn.glyphs[b].x + moved[rn]) * 1000)}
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

// maxGap is the widest space, in em, between two pieces of text that still
// read as one line. Wider gaps are columns, and columns stay where they are.
const maxGap = 0.75

// flow describes the line an edit sits on: what follows it and how much
// room it has.
type flow struct {
	skip      map[*run]bool // runs the edit replaces
	moving    map[*run]bool // text after the edit on its line that moves with it
	rest      *run          // last replaced run when some of its text is left after the edit
	restMoves bool          // that text is on the edit's line, so it moves too
	fit       float64       // room for the edit in em of the first run's font, 0 for no limit
	span      float64       // length of the replaced text, in user space
	unit      float64       // user space length of 1 em of the first run, 0 if unusable
}

// layout looks at the line of an edit that replaces glyphs [a,b) of the
// involved runs. The text that follows closely (a space apart) moves with
// the edit. The room is how far the edit may extend: up to the next text on
// the line that does not move, or the right edge of the page's text. It
// never is less than the width of the selection.
func (r *renderer) layout(involved []*run, a, b int) flow {
	sr, er := involved[0], involved[len(involved)-1]
	f := flow{skip: map[*run]bool{}, moving: map[*run]bool{}}
	for _, rn := range involved {
		f.skip[rn] = true
	}
	unit, em := unitOf(sr), math.Hypot(sr.trm[2], sr.trm[3])
	if unit == 0 || em == 0 {
		return f
	}
	f.unit = unit
	ux, uy := sr.trm[0]/unit, sr.trm[1]/unit
	px, py := sr.trm.apply(glyphX(sr, a), 0)
	along := func(m matrix, x float64) (dist float64, sameLine bool) {
		qx, qy := m.apply(x, 0)
		dx, dy := qx-px, qy-py
		return dx*ux + dy*uy, math.Abs(dx*uy-dy*ux) < 0.4*em
	}

	type piece struct {
		run        *run
		start, end float64
	}
	var after []piece // text on the line, past the start of the edit
	edge := 0.0
	for _, rn := range r.runs {
		l := unitOf(rn)
		if strings.TrimSpace(rn.text) == "" || l == 0 || (rn.trm[0]*ux+rn.trm[1]*uy)/l < 0.99 {
			continue // blank or drawn in another direction
		}
		end, _ := along(rn.trm, rn.adv)
		edge = max(edge, end)
		if start, line := along(rn.trm, glyphX(rn, 0)); !f.skip[rn] && line && start > 0.01*em {
			after = append(after, piece{rn, start, end})
		}
	}
	sort.Slice(after, func(i, j int) bool { return after[i].start < after[j].start })

	selEnd, sameLine := along(er.trm, glyphX(er, b))
	f.span = selEnd
	tailEnd, next := selEnd, math.Inf(1) // where the moving text ends, where fixed text starts
	if b < len(er.glyphs) {
		if sr != er {
			f.rest, f.restMoves = er, sameLine
		}
		if end, _ := along(er.trm, er.adv); sameLine {
			tailEnd = max(tailEnd, end)
		} else if sr != er {
			next = selEnd
		}
	}
	for _, p := range after {
		if sameLine && math.IsInf(next, 1) && p.start >= selEnd-0.01*em && p.start-tailEnd <= maxGap*unit {
			f.moving[p.run] = true
			tailEnd = max(tailEnd, p.end)
		} else {
			next = min(next, p.start)
		}
	}

	limit := edge
	if !math.IsInf(next, 1) {
		limit = min(edge, next-0.25*unit) // keep about a space before it
	}
	if limit > 0 {
		f.fit = max(selEnd, limit-(tailEnd-selEnd)) / unit
	}
	return f
}

// reflow moves the text that follows an edit so the line stays whole: it
// shifts by delta, how much the edit grew or shrank, while everything else
// stays where it was. adv holds how much the advance of each run changes,
// since a run that continues where the previous one ended follows by itself
// and must not be shifted twice. It writes the shifted operators into repl
// and returns the shift of the run left over from the selection, in em.
func (r *renderer) reflow(f flow, adv map[*run]float64, delta float64, ops []op, repl map[int][]op) map[*run]float64 {
	if f.unit == 0 {
		return nil
	}
	shifts := map[*run]float64{}
	cur := 0.0 // how far the text position has moved at the end of the previous run
	for _, rn := range r.runs {
		start, shift := 0.0, 0.0
		if rn.cont {
			start = cur
		}
		isRest := rn == f.rest
		if u := unitOf(rn); u > 0 && (isRest || !f.skip[rn]) && strings.TrimSpace(rn.text) != "" {
			want := 0.0
			if f.moving[rn] || isRest && f.restMoves {
				want = delta
			}
			if math.Abs(want-start) > 0.01 {
				shift = want - start
				shifts[rn] = shift / u
				if !f.skip[rn] {
					repl[rn.op] = shiftOps(ops[rn.op], shift/u)
				}
			}
		}
		cur = start + shift + adv[rn]
	}
	return shifts
}

// shiftOps moves what a text-showing operator draws right by em (left when
// negative) with a leading TJ number. The operator count of the page stays
// the same, so selections made on the old page still line up.
func shiftOps(o op, em float64) []op {
	arr := Array{o.args[len(o.args)-1]}
	if a, ok := arr[0].(Array); ok {
		arr = a
	}
	k := -em * 1000
	if len(arr) > 0 {
		switch v := arr[0].(type) {
		case int:
			k, arr = k+float64(v), arr[1:]
		case float64:
			k, arr = k+v, arr[1:]
		}
	}
	if k != 0 {
		arr = append(Array{tjNum(k)}, arr...)
	}
	return append(lineOps(o), tjOps(arr)...)
}

// unitOf is the user space length of 1 em of a run.
func unitOf(rn *run) float64 { return math.Hypot(rn.trm[0], rn.trm[1]) }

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

// squeeze is the horizontal scale text of the given width (em) needs to fit
// in its room: 1 when it fits.
func squeeze(width, fit float64) float64 {
	if fit <= 0 || width <= fit*1.001 {
		return 1
	}
	return max(minSqueeze, fit/width)
}

// fitOps narrows text that is wider than its room with horizontal scaling
// (Tz), so it does not run over the text that follows it.
func fitOps(inner []op, width, fit, tz float64) []op {
	scale := squeeze(width, fit)
	if scale == 1 {
		return inner
	}
	if tz <= 0 {
		tz = 100
	}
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
	sx, sy := q.trm.apply(glyphX(q, 0), 0) // where its first glyph is, after any shift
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

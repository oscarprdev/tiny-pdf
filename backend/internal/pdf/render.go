package pdf

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"strconv"
	"strings"
)

// Page is one rendered page: an SVG whose text is real, selectable text.
// Text drawn by the page's own content stream carries data-r (the index of
// its operator) so a selection can be mapped back to the PDF.
type Page struct {
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
	SVG    string  `json:"svg"`
}

type matrix [6]float64

var identity = matrix{1, 0, 0, 1, 0, 0}

// mul returns a×b (apply a first, then b), PDF's row-vector convention.
func (a matrix) mul(b matrix) matrix {
	return matrix{
		a[0]*b[0] + a[1]*b[2], a[0]*b[1] + a[1]*b[3],
		a[2]*b[0] + a[3]*b[2], a[2]*b[1] + a[3]*b[3],
		a[4]*b[0] + a[5]*b[2] + b[4], a[4]*b[1] + a[5]*b[3] + b[5],
	}
}

func (m matrix) apply(x, y float64) (float64, float64) {
	return x*m[0] + y*m[2] + m[4], x*m[1] + y*m[3] + m[5]
}

func (m matrix) String() string {
	s := make([]string, 6)
	for i, v := range m {
		s[i] = fnum(v)
	}
	return strings.Join(s, " ")
}

func fnum(v float64) string { return strconv.FormatFloat(v, 'f', -1, 32) }

type colorSpace struct {
	kind   string // gray rgb cmyk sep indexed pattern
	base   *colorSpace
	lookup []byte
}

type gstate struct {
	ctm              matrix
	fill, stroke     string // CSS color, "" means none (patterns)
	fillCS, strokeCS *colorSpace
	fillA, strokeA   float64
	lw               float64
	cap, join        int
	dash             string
	groups           int // <g clip-path> elements opened at this level

	font                       *font
	fontName                   Name
	size, tc, tw, th, tl, rise float64
	mode                       int
}

type runGlyph struct {
	glyph
	kern float64 // TJ adjustment (thousandths of em) just before this glyph
	x    float64 // position in em from the run start
	adv  float64 // advance in em
}

// run is one text-showing operator of the page content.
type run struct {
	op       int
	font     *font
	fontName Name
	size     float64
	tc, tw   float64 // character and word spacing
	th       float64 // horizontal scale (Tz / 100)
	glyphs   []runGlyph
	trail    float64 // TJ adjustment after the last glyph
	adv      float64 // total advance in em
	trm      matrix  // text rendering matrix at the start
	cont     bool    // starts where the previous run ended (no Td, Tm, T* or BT between)
	edit     int     // id of the TinyEdit marker around it, 0 if none
	text     string
}

// marker is a "/TinyEdit <<...>> BDC ... EMC" sequence written by EditText.
type marker struct {
	id, op, end int
	orig, text  string
	font        *font
	fontName    Name
	size        float64
	tc, tw      float64
	fit         float64 // room for the text in em, 0 for no limit
	tz          float64 // horizontal scale to restore after squeezing
}

// placement is an image drawn on the page: its object number and the matrix
// that maps the unit square onto the page.
type placement struct {
	num int
	ctm matrix
}

type renderer struct {
	d        *Doc
	out      bytes.Buffer
	prefix   string
	clips    int
	imageURL func(int) string
	fonts    map[Ref]*font
	runs     []*run
	shown    []*run      // every text run, also those drawn by form XObjects
	placed   []placement // every image drawn
	markers  []*marker
	marks    []int // open marked-content sequences (TinyEdit id or 0)
	lastID   int   // highest edit id used on the page, replaced edits included
	depth    int
	forms    int                           // form XObjects drawn, see maxFormDraws
	read     func(*Stream) ([]byte, error) // unpacks a form; nil for d.decode
	unread   bool                          // part of what is drawn was left out
}

const textScale = 100.0 // SVG font-size; the matrix scales it back

func (d *Doc) renderPage(pg page, index int, imageURL func(int) string) (*renderer, []op) {
	ops := parseContent(d.content(pg))
	return d.renderOps(pg, index, imageURL, ops), ops
}

// renderOps renders a page from the given content operations.
func (d *Doc) renderOps(pg page, index int, imageURL func(int) string, ops []op) *renderer {
	r := &renderer{d: d, prefix: fmt.Sprintf("p%d", index), imageURL: imageURL, fonts: map[Ref]*font{}}
	fresh := func() *gstate {
		return &gstate{ctm: identity, fill: "#000", stroke: "#000", fillA: 1, strokeA: 1, lw: 1, th: 1}
	}
	r.exec(ops, pg.resources, fresh(), true)
	for _, o := range d.array(pg.dict["Annots"]) {
		a := d.dict(o)
		r.annotation(a, fresh())
		if ref, ok := o.(Ref); ok {
			r.hotspot(ref, a)
		}
	}
	for _, m := range r.markers {
		for _, rn := range r.runs {
			if rn.edit == m.id {
				m.text += rn.text
			}
		}
	}
	return r
}

// Pages renders every page and lists the text edits found in them.
func (d *Doc) Pages(imageURL func(int) string) ([]Page, []TextEdit) {
	pages := []Page{}
	edits := []TextEdit{}
	for i, pg := range d.pages() {
		r, _ := d.renderPage(pg, i, imageURL)
		base, w, h := pg.view()
		svg := fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %s %s"><rect width="100%%" height="100%%" fill="#fff"/><g transform="matrix(%s)">%s</g></svg>`,
			fnum(w), fnum(h), base, r.out.String())
		pages = append(pages, Page{Width: w, Height: h, SVG: svg})
		for _, m := range r.markers {
			edits = append(edits, TextEdit{Page: i, ID: m.id, Original: m.orig, Text: m.text})
		}
	}
	return pages, edits
}

func nums(args []Object) []float64 {
	out := make([]float64, 0, len(args))
	for _, a := range args {
		switch v := a.(type) {
		case int:
			out = append(out, float64(v))
		case float64:
			out = append(out, v)
		}
	}
	return out
}

func (r *renderer) exec(ops []op, res Dict, gs *gstate, top bool) {
	d := r.d
	var stack []gstate
	var path strings.Builder
	var cx, cy float64
	clip := ""
	tm, tlm := identity, identity
	moved := true // the text position was set since the last text was shown
	nextLine := func() {
		tlm = matrix{1, 0, 0, 1, 0, -gs.tl}.mul(tlm)
		tm = tlm
		moved = true
	}

	for i, o := range ops {
		n := nums(o.args)
		switch o.name {
		case "q":
			stack = append(stack, *gs)
			gs.groups = 0
		case "Q":
			r.closeGroups(gs)
			if len(stack) > 0 {
				*gs = stack[len(stack)-1]
				stack = stack[:len(stack)-1]
			}
		case "cm":
			if len(n) == 6 {
				gs.ctm = matrix(n).mul(gs.ctm)
			}
		case "w":
			if len(n) == 1 {
				gs.lw = n[0]
			}
		case "J":
			if len(n) == 1 {
				gs.cap = int(n[0])
			}
		case "j":
			if len(n) == 1 {
				gs.join = int(n[0])
			}
		case "d":
			gs.dash = ""
			if len(o.args) > 0 {
				var parts []string
				for _, v := range nums(d.array(o.args[0])) {
					parts = append(parts, fnum(v))
				}
				gs.dash = strings.Join(parts, " ")
			}
		case "gs":
			if len(o.args) == 1 {
				if name, ok := o.args[0].(Name); ok {
					ext := d.dict(d.dict(res["ExtGState"])[name])
					if _, ok := ext["CA"]; ok {
						gs.strokeA = d.num(ext["CA"])
					}
					if _, ok := ext["ca"]; ok {
						gs.fillA = d.num(ext["ca"])
					}
					if _, ok := ext["LW"]; ok {
						gs.lw = d.num(ext["LW"])
					}
				}
			}
		case "g", "rg", "k":
			gs.fillCS = nil
			gs.fill = toCSS(nil, n)
		case "G", "RG", "K":
			gs.strokeCS = nil
			gs.stroke = toCSS(nil, n)
		case "cs", "CS":
			if len(o.args) == 1 {
				cs := r.colorSpace(o.args[0], res, 0)
				col := "#000"
				if cs != nil && cs.kind == "pattern" {
					col = ""
				}
				if o.name == "cs" {
					gs.fillCS, gs.fill = cs, col
				} else {
					gs.strokeCS, gs.stroke = cs, col
				}
			}
		case "sc", "scn":
			gs.fill = toCSS(gs.fillCS, n)
		case "SC", "SCN":
			gs.stroke = toCSS(gs.strokeCS, n)

		case "m":
			if len(n) == 2 {
				fmt.Fprintf(&path, "M%s %s", fnum(n[0]), fnum(n[1]))
				cx, cy = n[0], n[1]
			}
		case "l":
			if len(n) == 2 {
				fmt.Fprintf(&path, "L%s %s", fnum(n[0]), fnum(n[1]))
				cx, cy = n[0], n[1]
			}
		case "c":
			if len(n) == 6 {
				fmt.Fprintf(&path, "C%s %s %s %s %s %s", fnum(n[0]), fnum(n[1]), fnum(n[2]), fnum(n[3]), fnum(n[4]), fnum(n[5]))
				cx, cy = n[4], n[5]
			}
		case "v":
			if len(n) == 4 {
				fmt.Fprintf(&path, "C%s %s %s %s %s %s", fnum(cx), fnum(cy), fnum(n[0]), fnum(n[1]), fnum(n[2]), fnum(n[3]))
				cx, cy = n[2], n[3]
			}
		case "y":
			if len(n) == 4 {
				fmt.Fprintf(&path, "C%s %s %s %s %s %s", fnum(n[0]), fnum(n[1]), fnum(n[2]), fnum(n[3]), fnum(n[2]), fnum(n[3]))
				cx, cy = n[2], n[3]
			}
		case "h":
			path.WriteString("Z")
		case "re":
			if len(n) == 4 {
				x, y, w, h := n[0], n[1], n[2], n[3]
				fmt.Fprintf(&path, "M%s %sH%sV%sH%sZ", fnum(x), fnum(y), fnum(x+w), fnum(y+h), fnum(x))
				cx, cy = x, y
			}
		case "W":
			clip = "nonzero"
		case "W*":
			clip = "evenodd"
		case "S", "s", "f", "F", "f*", "B", "B*", "b", "b*", "n":
			p := path.String()
			if o.name == "s" || o.name == "b" || o.name == "b*" {
				p += "Z"
			}
			fill := strings.ContainsAny(o.name[:1], "fFBb")
			stroke := strings.ContainsAny(o.name[:1], "SsBb")
			if o.name != "n" {
				r.paint(gs, p, fill, stroke, strings.HasSuffix(o.name, "*"))
			}
			if clip != "" && p != "" {
				r.clip(gs, p, clip)
			}
			clip = ""
			path.Reset()

		case "BT":
			tm, tlm = identity, identity
			moved = true
		case "Tc":
			if len(n) == 1 {
				gs.tc = n[0]
			}
		case "Tw":
			if len(n) == 1 {
				gs.tw = n[0]
			}
		case "Tz":
			if len(n) == 1 {
				gs.th = n[0] / 100
			}
		case "TL":
			if len(n) == 1 {
				gs.tl = n[0]
			}
		case "Ts":
			if len(n) == 1 {
				gs.rise = n[0]
			}
		case "Tr":
			if len(n) == 1 {
				gs.mode = int(n[0])
			}
		case "Tf":
			if len(o.args) == 2 {
				name, _ := o.args[0].(Name)
				gs.fontName, gs.font, gs.size = name, r.font(d.dict(res["Font"])[name]), d.num(o.args[1])
			}
		case "Td", "TD":
			if len(n) == 2 {
				if o.name == "TD" {
					gs.tl = -n[1]
				}
				tlm = matrix{1, 0, 0, 1, n[0], n[1]}.mul(tlm)
				tm = tlm
				moved = true
			}
		case "Tm":
			if len(n) == 6 {
				tlm = matrix(n)
				tm = tlm
				moved = true
			}
		case "T*":
			nextLine()
		case "Tj", "TJ", "'", "\"":
			if len(o.args) == 0 {
				continue
			}
			last := o.args[len(o.args)-1]
			if o.name == "\"" && len(n) >= 2 {
				gs.tw, gs.tc = n[0], n[1]
			}
			if o.name == "'" || o.name == "\"" {
				nextLine()
			}
			elems, ok := last.(Array)
			if !ok {
				elems = Array{last}
			}
			tm = r.show(i, elems, gs, tm, top)
			if top && len(r.runs) > 0 {
				r.runs[len(r.runs)-1].cont = !moved
			}
			moved = false

		case "Do":
			if len(o.args) == 1 {
				if name, ok := o.args[0].(Name); ok {
					r.xobject(d.dict(res["XObject"])[name], res, gs)
				}
			}
		case "BDC", "BMC":
			id := 0
			if top && o.name == "BDC" && len(o.args) == 2 && o.args[0] == Name("TinyEdit") {
				props := d.dict(o.args[1])
				id, _ = d.int(props["Id"])
				orig, _ := d.Resolve(props["Orig"]).(String)
				r.markers = append(r.markers, &marker{id: id, op: i, end: -1, orig: decodeText(orig), font: gs.font, fontName: gs.fontName, size: gs.size,
					tc: gs.tc, tw: gs.tw, fit: d.num(props["Fit"]), tz: d.num(props["Tz"])})
				r.lastID = max(r.lastID, id)
			}
			if top && o.name == "BDC" && len(o.args) == 2 && o.args[0] == Name("TinyPrev") {
				prev, _ := d.int(d.dict(o.args[1])["Id"]) // a replaced edit
				r.lastID = max(r.lastID, prev)
			}
			r.marks = append(r.marks, id)
		case "EMC":
			if len(r.marks) > 0 {
				id := r.marks[len(r.marks)-1]
				r.marks = r.marks[:len(r.marks)-1]
				for _, m := range r.markers {
					if top && id != 0 && m.id == id && m.end < 0 {
						m.end = i
					}
				}
			}
		}
	}
	for len(stack) > 0 {
		r.closeGroups(gs)
		*gs = stack[len(stack)-1]
		stack = stack[:len(stack)-1]
	}
}

func (r *renderer) closeGroups(gs *gstate) {
	for ; gs.groups > 0; gs.groups-- {
		r.out.WriteString("</g>")
	}
}

func (r *renderer) font(o Object) *font {
	ref, isRef := o.(Ref)
	if f, ok := r.fonts[ref]; ok && isRef {
		return f
	}
	f := r.d.loadFont(o)
	if isRef {
		r.fonts[ref] = f
	}
	return f
}

// show handles one text-showing operator and returns the new text matrix.
func (r *renderer) show(i int, elems Array, gs *gstate, tm matrix, top bool) matrix {
	f := gs.font
	if f == nil {
		f = r.font(nil)
		gs.font = f
	}
	fs, th := gs.size, gs.th
	rn := &run{op: i, font: f, fontName: gs.fontName, size: fs, tc: gs.tc, tw: gs.tw, th: th, trm: matrix{fs * th, 0, 0, fs, 0, gs.rise}.mul(tm).mul(gs.ctm)}
	x, kern := 0.0, 0.0
	var text strings.Builder
	for _, e := range elems {
		switch v := e.(type) {
		case String:
			for _, g := range f.glyphs(v) {
				if f.seen != nil {
					f.seen[g.code] = true
				}
				adv := g.w
				if fs != 0 {
					extra := gs.tc
					if g.space {
						extra += gs.tw
					}
					adv += extra / fs
				}
				rn.glyphs = append(rn.glyphs, runGlyph{glyph: g, kern: kern, x: x, adv: adv})
				text.WriteString(g.text)
				x += adv
				kern = 0
			}
		case int, float64:
			k := r.d.num(v)
			x -= k / 1000
			kern += k
		}
	}
	rn.trail, rn.adv, rn.text = kern, x, text.String()
	r.shown = append(r.shown, rn)
	if top {
		for j := len(r.marks) - 1; j >= 0; j-- {
			if r.marks[j] != 0 {
				rn.edit = r.marks[j]
				break
			}
		}
		r.runs = append(r.runs, rn)
	}
	r.text(rn, gs, top)
	return matrix{1, 0, 0, 1, x * fs * th, 0}.mul(tm)
}

func (r *renderer) text(rn *run, gs *gstate, top bool) {
	if rn.text == "" {
		return
	}
	m := matrix{1 / textScale, 0, 0, -1 / textScale, 0, 0}.mul(rn.trm)
	b := &r.out
	b.WriteString("<text")
	if top {
		fmt.Fprintf(b, ` data-r="%d"`, rn.op)
		if rn.edit != 0 {
			fmt.Fprintf(b, ` data-e="%d"`, rn.edit) // lets the page tell which edit a click landed on
		}
	}
	fmt.Fprintf(b, ` transform="matrix(%s)" font-size="%s" font-family="%s"`, m, fnum(textScale), rn.font.family)
	if rn.font.bold {
		b.WriteString(` font-weight="bold"`)
	}
	if rn.font.italic {
		b.WriteString(` font-style="italic"`)
	}
	switch gs.mode {
	case 3, 7:
		b.WriteString(` fill="#000" fill-opacity="0"`)
	case 1, 5:
		fmt.Fprintf(b, ` fill="none" stroke="%s" stroke-width="2"`, orNone(gs.stroke))
	default:
		fmt.Fprintf(b, ` fill="%s"`, orNone(gs.fill))
		if gs.fillA < 1 {
			fmt.Fprintf(b, ` fill-opacity="%s"`, fnum(gs.fillA))
		}
	}
	b.WriteString(` x="`)
	first := true
	for _, g := range rn.glyphs {
		runes := []rune(g.text)
		for j := range runes {
			if !first {
				b.WriteByte(' ')
			}
			first = false
			b.WriteString(fnum((g.x + g.adv*float64(j)/float64(len(runes))) * textScale))
		}
	}
	b.WriteString(`" xml:space="preserve">`)
	xml.EscapeText(b, []byte(rn.text))
	b.WriteString("</text>")
}

func orNone(c string) string {
	if c == "" {
		return "none"
	}
	return c
}

func (r *renderer) paint(gs *gstate, p string, fill, stroke, evenodd bool) {
	if p == "" {
		return
	}
	b := &r.out
	fmt.Fprintf(b, `<path transform="matrix(%s)" d="%s"`, gs.ctm, p)
	if fill && gs.fill != "" {
		fmt.Fprintf(b, ` fill="%s"`, gs.fill)
		if evenodd {
			b.WriteString(` fill-rule="evenodd"`)
		}
		if gs.fillA < 1 {
			fmt.Fprintf(b, ` fill-opacity="%s"`, fnum(gs.fillA))
		}
	} else {
		b.WriteString(` fill="none"`)
	}
	if stroke && gs.stroke != "" {
		fmt.Fprintf(b, ` stroke="%s"`, gs.stroke)
		if gs.lw <= 0 {
			b.WriteString(` stroke-width="1" vector-effect="non-scaling-stroke"`)
		} else {
			fmt.Fprintf(b, ` stroke-width="%s"`, fnum(gs.lw))
		}
		if gs.cap > 0 {
			fmt.Fprintf(b, ` stroke-linecap="%s"`, []string{"butt", "round", "square"}[min(gs.cap, 2)])
		}
		if gs.join > 0 {
			fmt.Fprintf(b, ` stroke-linejoin="%s"`, []string{"miter", "round", "bevel"}[min(gs.join, 2)])
		}
		if gs.dash != "" {
			fmt.Fprintf(b, ` stroke-dasharray="%s"`, gs.dash)
		}
		if gs.strokeA < 1 {
			fmt.Fprintf(b, ` stroke-opacity="%s"`, fnum(gs.strokeA))
		}
	}
	b.WriteString("/>")
}

func (r *renderer) clip(gs *gstate, p, rule string) {
	id := fmt.Sprintf("%sc%d", r.prefix, r.clips)
	r.clips++
	fmt.Fprintf(&r.out, `<clipPath id="%s"><path transform="matrix(%s)" d="%s" clip-rule="%s"/></clipPath><g clip-path="url(#%s)">`, id, gs.ctm, p, rule, id)
	gs.groups++
}

func (r *renderer) xobject(o Object, res Dict, gs *gstate) {
	s, ok := r.d.Resolve(o).(*Stream)
	if !ok {
		r.unread = r.unread || r.d.lost(o)
		return
	}
	switch r.d.name(s.Dict["Subtype"]) {
	case "Image":
		ref, isRef := o.(Ref)
		if !isRef || r.imageURL == nil || s.Dict["ImageMask"] == true {
			return
		}
		r.placed = append(r.placed, placement{num: ref.Num, ctm: gs.ctm})
		m := matrix{1, 0, 0, -1, 0, 1}.mul(gs.ctm)
		fmt.Fprintf(&r.out, `<image href="%s" width="1" height="1" preserveAspectRatio="none" transform="matrix(%s)"`, r.imageURL(ref.Num), m)
		if gs.fillA < 1 {
			fmt.Fprintf(&r.out, ` opacity="%s"`, fnum(gs.fillA))
		}
		r.out.WriteString("/>")
	case "Form":
		m := identity
		if a := nums(r.d.array(s.Dict["Matrix"])); len(a) == 6 {
			m = matrix(a)
		}
		r.form(s, m, res, gs)
	}
}

func (r *renderer) form(s *Stream, m matrix, res Dict, gs *gstate) {
	if r.depth > 8 || r.forms >= maxFormDraws {
		r.unread = true
		return
	}
	r.forms++
	read := r.read
	if read == nil {
		read = r.d.decode
	}
	data, err := read(s)
	if err != nil {
		r.unread = true
		return
	}
	saved := *gs
	gs.ctm, gs.groups = m.mul(gs.ctm), 0
	if b := nums(r.d.array(s.Dict["BBox"])); len(b) == 4 {
		r.clip(gs, fmt.Sprintf("M%s %sH%sV%sH%sZ", fnum(b[0]), fnum(b[1]), fnum(b[2]), fnum(b[3]), fnum(b[0])), "nonzero")
	}
	if fr := r.d.dict(s.Dict["Resources"]); fr != nil {
		res = fr
	}
	r.depth++
	r.exec(parseContent(data), res, gs, false)
	r.depth--
	r.closeGroups(gs)
	*gs = saved
}

// annotation draws an annotation's normal appearance (filled form fields,
// stamps, ...) inside its rectangle.
func (r *renderer) annotation(a Dict, gs *gstate) {
	d := r.d
	if a == nil || d.name(a["Subtype"]) == "Popup" {
		return
	}
	if flags, _ := d.int(a["F"]); flags&2 != 0 {
		return
	}
	var s *Stream
	switch n := d.Resolve(d.dict(a["AP"])["N"]).(type) {
	case *Stream:
		s = n
	case Dict:
		s, _ = d.Resolve(n[d.name(a["AS"])]).(*Stream)
	}
	if s == nil {
		return
	}
	rect := nums(d.array(a["Rect"]))
	bbox := nums(d.array(s.Dict["BBox"]))
	if len(rect) != 4 || len(bbox) != 4 {
		return
	}
	m := identity
	if v := nums(d.array(s.Dict["Matrix"])); len(v) == 6 {
		m = matrix(v)
	}
	bx0, by0, bx1, by1 := 1e9, 1e9, -1e9, -1e9
	for _, c := range [][2]float64{{bbox[0], bbox[1]}, {bbox[2], bbox[1]}, {bbox[0], bbox[3]}, {bbox[2], bbox[3]}} {
		x, y := m.apply(c[0], c[1])
		bx0, by0, bx1, by1 = min(bx0, x), min(by0, y), max(bx1, x), max(by1, y)
	}
	rx0, ry0, rx1, ry1 := min(rect[0], rect[2]), min(rect[1], rect[3]), max(rect[0], rect[2]), max(rect[1], rect[3])
	if bx1-bx0 <= 0 || by1-by0 <= 0 {
		return
	}
	sx, sy := (rx1-rx0)/(bx1-bx0), (ry1-ry0)/(by1-by0)
	fit := matrix{sx, 0, 0, sy, rx0 - bx0*sx, ry0 - by0*sy}
	r.form(s, m.mul(fit), nil, gs)
}

func (r *renderer) colorSpace(o Object, res Dict, depth int) *colorSpace {
	d := r.d
	if depth > 4 {
		return nil
	}
	if n, ok := o.(Name); ok {
		switch n {
		case "DeviceGray", "G", "CalGray":
			return &colorSpace{kind: "gray"}
		case "DeviceRGB", "RGB", "CalRGB":
			return &colorSpace{kind: "rgb"}
		case "DeviceCMYK", "CMYK":
			return &colorSpace{kind: "cmyk"}
		case "Pattern":
			return &colorSpace{kind: "pattern"}
		}
		o = d.dict(res["ColorSpace"])[n]
	}
	switch v := d.Resolve(o).(type) {
	case Name:
		return r.colorSpace(v, res, depth+1)
	case Array:
		if len(v) == 0 {
			return nil
		}
		switch d.name(v[0]) {
		case "ICCBased":
			if len(v) > 1 {
				switch n, _ := d.int(d.dict(v[1])["N"]); n {
				case 1:
					return &colorSpace{kind: "gray"}
				case 4:
					return &colorSpace{kind: "cmyk"}
				}
			}
			return &colorSpace{kind: "rgb"}
		case "CalRGB":
			return &colorSpace{kind: "rgb"}
		case "CalGray":
			return &colorSpace{kind: "gray"}
		case "Separation", "DeviceN", "Lab":
			return &colorSpace{kind: "sep"}
		case "Pattern":
			return &colorSpace{kind: "pattern"}
		case "Indexed", "I":
			if len(v) < 4 {
				return nil
			}
			cs := &colorSpace{kind: "indexed", base: r.colorSpace(v[1], res, depth+1)}
			switch l := d.Resolve(v[3]).(type) {
			case String:
				cs.lookup = l
			case *Stream:
				cs.lookup, _ = d.decode(l)
			}
			return cs
		}
	}
	return nil
}

func toCSS(cs *colorSpace, n []float64) string {
	kind := ""
	if cs != nil {
		kind = cs.kind
	}
	if kind == "" {
		switch len(n) {
		case 1:
			kind = "gray"
		case 3:
			kind = "rgb"
		case 4:
			kind = "cmyk"
		default:
			return "#000"
		}
	}
	rgb := func(r, g, b float64) string {
		c := func(v float64) int { return int(max(0, min(1, v))*255 + 0.5) }
		return fmt.Sprintf("#%02x%02x%02x", c(r), c(g), c(b))
	}
	switch {
	case kind == "pattern":
		return ""
	case kind == "gray" && len(n) >= 1:
		return rgb(n[0], n[0], n[0])
	case kind == "rgb" && len(n) >= 3:
		return rgb(n[0], n[1], n[2])
	case kind == "cmyk" && len(n) >= 4:
		return rgb((1-n[0])*(1-n[3]), (1-n[1])*(1-n[3]), (1-n[2])*(1-n[3]))
	case kind == "sep" && len(n) >= 1:
		t := 0.0
		for _, v := range n {
			t = max(t, v)
		}
		return rgb(1-t, 1-t, 1-t)
	case kind == "indexed" && len(n) >= 1 && cs.base != nil:
		comps := map[string]int{"gray": 1, "rgb": 3, "cmyk": 4}[cs.base.kind]
		i := int(n[0]) * comps
		if comps == 0 || i+comps > len(cs.lookup) {
			return "#000"
		}
		vals := make([]float64, comps)
		for j := range vals {
			vals[j] = float64(cs.lookup[i+j]) / 255
		}
		return toCSS(cs.base, vals)
	}
	return "#000"
}

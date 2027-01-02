package pdf

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// Field is an AcroForm field as the API exposes it.
type Field struct {
	Name      string   `json:"name"`
	Label     string   `json:"label,omitempty"` // tooltip (/TU), friendlier than Name
	Type      string   `json:"type"`            // text | checkbox | radio | choice
	Value     string   `json:"value"`
	Options   []string `json:"options,omitempty"`
	Multiline bool     `json:"multiline,omitempty"`
	ReadOnly  bool     `json:"readOnly,omitempty"`
	MaxLen    int      `json:"maxLen,omitempty"`
}

type widget struct {
	ref  Ref
	dict Dict
	ok   bool // false when the widget is an inline (non-indirect) dict
}

type field struct {
	Field
	self     widget
	widgets  []widget
	flags    int
	da       string
	quadding int
}

type inherited struct {
	ft     Name
	ff     int
	v      Object
	da     string
	q      int
	maxLen int
}

// Field flags (PDF 32000-1, section 12.7).
const (
	flagReadOnly  = 1 << 0
	flagMultiline = 1 << 12
	flagPassword  = 1 << 13
	flagRadio     = 1 << 15
	flagPush      = 1 << 16
)

// Fields lists the fillable fields in document order.
func (d *Doc) Fields() []Field {
	out := []Field{}
	for _, f := range d.fields() {
		out = append(out, f.Field)
	}
	return out
}

func (d *Doc) acroForm() Dict {
	return d.dict(d.dict(d.trailer["Root"])["AcroForm"])
}

func (d *Doc) fields() []*field {
	af := d.acroForm()
	in := inherited{}
	if s, ok := d.Resolve(af["DA"]).(String); ok {
		in.da = string(s)
	}
	var out []*field
	visited := map[Ref]bool{}
	for _, f := range d.array(af["Fields"]) {
		d.walk(f, "", in, &out, visited, 0)
	}
	seen := map[string]bool{}
	uniq := out[:0]
	for _, f := range out {
		if !seen[f.Name] {
			seen[f.Name] = true
			uniq = append(uniq, f)
		}
	}
	return uniq
}

func (d *Doc) walk(o Object, parent string, in inherited, out *[]*field, visited map[Ref]bool, depth int) {
	dict := d.dict(o)
	if dict == nil || depth > 32 {
		return
	}
	ref, isRef := o.(Ref)
	if isRef && visited[ref] {
		return // listed twice: a field that lists itself would double at every level
	}
	if isRef {
		visited[ref] = true
	}
	name := parent
	if t, ok := d.Resolve(dict["T"]).(String); ok {
		if name != "" {
			name += "."
		}
		name += decodeText(t)
	}
	if v, ok := dict["FT"]; ok {
		in.ft = d.name(v)
	}
	if v, ok := d.int(dict["Ff"]); ok {
		in.ff = v
	}
	if v, ok := dict["V"]; ok {
		in.v = v
	}
	if s, ok := d.Resolve(dict["DA"]).(String); ok {
		in.da = string(s)
	}
	if v, ok := d.int(dict["Q"]); ok {
		in.q = v
	}
	if v, ok := d.int(dict["MaxLen"]); ok {
		in.maxLen = v
	}

	kids := d.array(dict["Kids"])
	var widgets []widget
	for _, k := range kids {
		kd := d.dict(k)
		if kd == nil {
			continue
		}
		if _, isField := kd["T"]; isField {
			d.walk(k, name, in, out, visited, depth+1)
			continue
		}
		kr, kok := k.(Ref)
		widgets = append(widgets, widget{kr, kd, kok})
	}
	self := widget{ref, dict, isRef}
	if len(kids) == 0 {
		widgets = []widget{self} // field and widget merged in one dict
	}
	if len(widgets) == 0 || name == "" {
		return
	}

	f := &field{self: self, widgets: widgets, flags: in.ff, da: in.da, quadding: in.q}
	f.Name, f.ReadOnly, f.MaxLen = name, in.ff&flagReadOnly != 0, in.maxLen
	if tu, ok := d.Resolve(dict["TU"]).(String); ok {
		f.Label = strings.TrimSpace(decodeText(tu))
	}
	switch in.ft {
	case "Tx":
		f.Type, f.Multiline, f.Value = "text", in.ff&flagMultiline != 0, d.textValue(in.v)
	case "Ch":
		f.Type, f.Value = "choice", d.textValue(in.v)
		for _, opt := range d.array(dict["Opt"]) {
			if pair := d.array(opt); len(pair) > 0 {
				opt = pair[0] // [export display]
			}
			f.Options = append(f.Options, d.textValue(opt))
		}
	case "Btn":
		if in.ff&flagPush != 0 {
			return
		}
		f.Type = "checkbox"
		if in.ff&flagRadio != 0 {
			f.Type = "radio"
		}
		for _, w := range widgets {
			for _, s := range d.states(w.dict) {
				if !contains(f.Options, s) {
					f.Options = append(f.Options, s)
				}
			}
		}
		f.Value = string(d.name(in.v))
		if f.Value == "" {
			for _, w := range widgets {
				if as := d.name(w.dict["AS"]); as != "" && as != "Off" {
					f.Value = string(as)
				}
			}
		}
		if f.Value == "" {
			f.Value = "Off"
		}
	default:
		return // signatures and unknown types are not editable
	}
	*out = append(*out, f)
}

func (d *Doc) textValue(o Object) string {
	v := d.Resolve(o)
	// Several selected values: the first. One level only, as a list can hold itself.
	if a, ok := v.(Array); ok && len(a) > 0 {
		v = d.Resolve(a[0])
	}
	switch v := v.(type) {
	case String:
		return decodeText(v)
	case Name:
		return string(v)
	}
	return ""
}

// states returns the "on" appearance states of a button widget.
func (d *Doc) states(w Dict) []string {
	var out []string
	for k := range d.dict(d.dict(w["AP"])["N"]) {
		if k != "Off" {
			out = append(out, string(k))
		}
	}
	sort.Strings(out)
	return out
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// widgetFields maps every widget annotation to the field it belongs to.
func (d *Doc) widgetFields() map[Ref]*field {
	if d.widgetIdx == nil {
		d.widgetIdx = map[Ref]*field{}
		for _, f := range d.fields() {
			for _, w := range f.widgets {
				if w.ok {
					d.widgetIdx[w.ref] = f
				}
			}
		}
	}
	return d.widgetIdx
}

// hotspot draws an invisible rectangle over a fillable widget. It carries
// what the page needs to let the user fill the field right there: the
// field's name, type and value, and for buttons the state this widget turns
// on. Read-only and hidden widgets get none.
func (r *renderer) hotspot(ref Ref, a Dict) {
	d := r.d
	f := d.widgetFields()[ref]
	if f == nil || f.ReadOnly {
		return
	}
	if flags, _ := d.int(a["F"]); flags&(2|32) != 0 { // hidden, or not for the screen
		return
	}
	rect := nums(d.array(a["Rect"]))
	if len(rect) != 4 {
		return
	}
	w, h := abs64(rect[2]-rect[0]), abs64(rect[3]-rect[1])
	if w <= 0 || h <= 0 {
		return
	}
	da := f.da
	if s, ok := d.Resolve(a["DA"]).(String); ok {
		da = string(s)
	}
	_, size, _ := parseDA(da)

	b := &r.out
	attr := func(name, value string) {
		fmt.Fprintf(b, ` %s="`, name)
		xml.EscapeText(b, []byte(value))
		b.WriteByte('"')
	}
	fmt.Fprintf(b, `<rect class="ff" x="%s" y="%s" width="%s" height="%s"`, fnum(min(rect[0], rect[2])), fnum(min(rect[1], rect[3])), fnum(w), fnum(h))
	attr("data-f", f.Name)
	attr("data-t", f.Type)
	attr("data-v", f.Value)
	switch f.Type {
	case "checkbox", "radio":
		if on := d.states(a); len(on) > 0 {
			attr("data-s", on[0])
		}
	case "choice":
		if opts, err := json.Marshal(f.Options); err == nil {
			attr("data-o", string(opts))
		}
	}
	if f.Multiline {
		attr("data-ml", "1")
	}
	if f.flags&flagPassword != 0 {
		attr("data-pw", "1")
	}
	if f.MaxLen > 0 {
		attr("data-max", strconv.Itoa(f.MaxLen))
	}
	if size > 0 {
		attr("data-fs", fnum(size))
	}
	if f.quadding > 0 {
		attr("data-q", strconv.Itoa(f.quadding))
	}
	b.WriteString("/>")
}

// Fill sets field values and returns the PDF with an incremental update
// appended (the original bytes are untouched). Unknown names are ignored.
func (d *Doc) Fill(values map[string]string) ([]byte, error) {
	u := d.newUpdate()
	for _, f := range d.fields() {
		v, ok := values[f.Name]
		if !ok || f.ReadOnly || !f.self.ok {
			continue
		}
		switch f.Type {
		case "text", "choice":
			if v == f.Value {
				continue
			}
			u.edit(f.self)["V"] = encodeText(v)
			for _, w := range f.widgets {
				if w.ok {
					wd := u.edit(w)
					wd["AP"] = Dict{"N": u.add(d.appearance(f, wd, v))}
				}
			}
		case "checkbox", "radio":
			state := v
			if v == "" || v == "false" {
				state = "Off"
			}
			if !contains(f.Options, state) {
				if f.Type == "checkbox" && state != "Off" && len(f.Options) > 0 {
					state = f.Options[0] // "true", "on", ... mean checked
				} else {
					state = "Off"
				}
			}
			if state == f.Value {
				continue
			}
			u.edit(f.self)["V"] = Name(state)
			for _, w := range f.widgets {
				if w.ok {
					as := Name("Off")
					if contains(d.states(w.dict), state) {
						as = Name(state)
					}
					u.edit(w)["AS"] = as
				}
			}
		}
	}
	if len(u.objs) == 0 {
		return d.data, nil
	}
	u.markAcroForm()
	return u.bytes()
}

// update collects modified and new objects for an incremental save.
type update struct {
	d    *Doc
	objs map[int]Object
	gens map[int]int
	next int
	// inUse is what the document refers to. It is nil until numbers run out.
	inUse map[int]bool
}

func (d *Doc) newUpdate() *update {
	size, _ := d.int(d.trailer["Size"])
	for n := range d.xref {
		size = max(size, n+1)
	}
	return &update{d: d, objs: map[int]Object{}, gens: map[int]int{}, next: size}
}

// edit returns a mutable copy of an indirect dict, shared per object.
func (u *update) edit(w widget) Dict {
	if o, ok := u.objs[w.ref.Num]; ok {
		return o.(Dict)
	}
	c := w.dict.clone()
	u.objs[w.ref.Num], u.gens[w.ref.Num] = c, w.ref.Gen
	return c
}

func (u *update) add(o Object) Ref {
	n := u.number()
	u.objs[n] = o
	return Ref{n, 0}
}

// number gives out the number of a new object. It counts on from where
// newUpdate started; past maxObjectNum it goes back and takes the numbers that
// the document neither lists nor refers to, so a reference to nothing stays one.
func (u *update) number() int {
	if u.next > maxObjectNum && u.inUse == nil {
		u.next, u.inUse = 1, u.d.reachable()
	}
	for u.inUse != nil {
		_, listed := u.d.xref[u.next]
		_, given := u.objs[u.next]
		if !listed && !given && !u.inUse[u.next] {
			break
		}
		u.next++
	}
	n := u.next
	u.next++
	return n
}

// size is the /Size of the update: one more than its highest number. xnum is
// the number of its cross-reference stream, or 0 without one.
func (u *update) size(xnum int) int {
	if u.inUse == nil {
		return u.next
	}
	highest := xnum
	for n := range u.d.xref {
		highest = max(highest, n)
	}
	for n := range u.objs {
		highest = max(highest, n)
	}
	return highest + 1
}

// markAcroForm asks viewers to rebuild appearances and drops XFA so
// viewers that prefer XFA still show the AcroForm values.
func (u *update) markAcroForm() {
	rootRef, ok := u.d.trailer["Root"].(Ref)
	if !ok {
		return
	}
	catalog := u.d.dict(rootRef)
	var af Dict
	if r, ok := catalog["AcroForm"].(Ref); ok {
		af = u.edit(widget{r, u.d.dict(r), true})
	} else if inline, ok := catalog["AcroForm"].(Dict); ok {
		af = inline.clone()
		u.edit(widget{rootRef, catalog, true})["AcroForm"] = af
	} else {
		return
	}
	af["NeedAppearances"] = true
	delete(af, "XFA")
}

// Repaired returns the file with a complete table appended when it had to be
// rebuilt, for a program that adds its own update to it. Otherwise it returns
// the file as it is.
func (d *Doc) Repaired() ([]byte, error) {
	if !d.rebuilt {
		return d.data, nil
	}
	return d.newUpdate().bytes()
}

// bytes returns the document with the update appended. A rebuilt document has
// no table an update could point back to, so it gets one of all its objects.
func (u *update) bytes() ([]byte, error) {
	var b bytes.Buffer
	b.Write(u.d.data)
	if len(u.d.data) > 0 && u.d.data[len(u.d.data)-1] != '\n' {
		b.WriteByte('\n')
	}
	entries := map[int]xrefEntry{} // what the new table lists
	if u.d.rebuilt {
		for n, e := range u.d.xref {
			if e.typ != 0 {
				entries[n] = e
			}
		}
		entries[0] = xrefEntry{gen: 65535} // the head of the free list
	}
	write := func(n, gen int, o Object) {
		entries[n] = xrefEntry{typ: 1, off: b.Len(), gen: gen}
		fmt.Fprintf(&b, "%d %d obj\n", n, gen)
		writeObject(&b, o)
		b.WriteString("\nendobj\n")
	}
	nums := make([]int, 0, len(u.objs))
	for n := range u.objs {
		nums = append(nums, n)
	}
	sort.Ints(nums)
	for _, n := range nums {
		write(n, u.gens[n], u.objs[n])
	}

	nums = slices.Sorted(maps.Keys(entries))
	// A plain table can't list objects held in object streams.
	stream := u.d.xrefIsStream
	for _, e := range entries {
		stream = stream || e.typ == 2
	}

	xnum := 0
	if stream {
		xnum = u.number()
	}
	trailer := Dict{"Size": u.size(xnum), "Root": u.d.trailer["Root"]}
	for _, k := range []Name{"Info", "ID"} {
		if v, ok := u.d.trailer[k]; ok {
			trailer[k] = v
		}
	}
	if u.d.startxref > 0 && !u.d.rebuilt {
		trailer["Prev"] = u.d.startxref
	}
	xrefOff := b.Len()
	// Readers drop higher numbers, so the file would be missing objects.
	if max(xnum, slices.Max(nums)) > maxObjectNum {
		return nil, errNoNumbers
	}

	if stream {
		nums = append(nums, xnum)
		sort.Ints(nums)
		entries[xnum] = xrefEntry{typ: 1, off: xrefOff}
		// The last column holds a generation, or a place in an object stream,
		// which in a rebuilt document can take more than two bytes.
		last := 2
		if u.d.rebuilt {
			last = 3
		}
		var index Array
		var data []byte
		for i := 0; i < len(nums); {
			j := i
			for j+1 < len(nums) && nums[j+1] == nums[j]+1 {
				j++
			}
			index = append(index, nums[i], j-i+1)
			for _, n := range nums[i : j+1] {
				e := entries[n]
				second, third := e.off, e.gen
				if e.typ == 2 {
					second, third = e.stm, e.idx
				}
				data = append(data, byte(e.typ), byte(second>>24), byte(second>>16), byte(second>>8), byte(second))
				for shift := 8 * (last - 1); shift >= 0; shift -= 8 {
					data = append(data, byte(third>>shift))
				}
			}
			i = j + 1
		}
		trailer["Type"] = Name("XRef")
		trailer["W"], trailer["Index"] = Array{1, 4, last}, index
		write(xnum, 0, &Stream{Dict: trailer, Data: data})
	} else {
		b.WriteString("xref\n")
		for i := 0; i < len(nums); {
			j := i
			for j+1 < len(nums) && nums[j+1] == nums[j]+1 {
				j++
			}
			fmt.Fprintf(&b, "%d %d\n", nums[i], j-i+1)
			for _, n := range nums[i : j+1] {
				e, kind := entries[n], 'n'
				if e.typ == 0 {
					kind = 'f'
				}
				fmt.Fprintf(&b, "%010d %05d %c\r\n", e.off, e.gen, kind)
			}
			i = j + 1
		}
		b.WriteString("trailer\n")
		writeObject(&b, trailer)
		b.WriteByte('\n')
	}
	fmt.Fprintf(&b, "startxref\n%d\n%%%%EOF\n", xrefOff)
	return b.Bytes(), nil
}

// appearance builds a simple /AP /N stream for a text or combo field so the
// value shows even in viewers that ignore NeedAppearances.
func (d *Doc) appearance(f *field, w Dict, value string) *Stream {
	r := d.array(w["Rect"])
	width, height := 100.0, 20.0
	if len(r) == 4 {
		width = abs64(d.num(r[2]) - d.num(r[0]))
		height = abs64(d.num(r[3]) - d.num(r[1]))
	}
	da := f.da
	if s, ok := d.Resolve(w["DA"]).(String); ok {
		da = string(s)
	}
	font, size, color := parseDA(da)
	if f.flags&flagPassword != 0 {
		value = strings.Repeat("*", len([]rune(value)))
	}

	const pad = 2.0
	lines := []string{strings.ReplaceAll(value, "\n", " ")}
	if f.Multiline {
		if size <= 0 {
			size = 10
		}
		lines = wrap(value, size, width-2*pad)
	} else {
		if size <= 0 {
			size = clamp((height-2*pad)*0.75, 4, 12)
		}
		if tw := textWidth(lines[0], size); tw > width-2*pad && tw > 0 {
			size = max(4, size*(width-2*pad)/tw)
		}
	}

	var c bytes.Buffer
	fmt.Fprintf(&c, "/Tx BMC\nq\n1 1 %s %s re W n\nBT\n", ftoa(width-2), ftoa(height-2))
	writeName(&c, font)
	fmt.Fprintf(&c, " %s Tf\n%s\n", ftoa(size), color)
	for i, line := range lines {
		tw := textWidth(line, size)
		x := pad
		switch f.quadding {
		case 1:
			x = (width - tw) / 2
		case 2:
			x = width - pad - tw
		}
		y := (height - size*0.72) / 2
		if f.Multiline {
			y = height - pad - size*0.9 - float64(i)*size*1.15
		}
		fmt.Fprintf(&c, "1 0 0 1 %s %s Tm ", ftoa(x), ftoa(y))
		writeString(&c, toWinAnsi(line))
		c.WriteString(" Tj\n")
	}
	c.WriteString("ET\nQ\nEMC")

	// Reuse the form's font when it is a simple font, else plain Helvetica.
	var fontObj Object = Dict{"Type": Name("Font"), "Subtype": Name("Type1"), "BaseFont": Name("Helvetica"), "Encoding": Name("WinAnsiEncoding")}
	if fo, ok := d.dict(d.dict(d.acroForm()["DR"])["Font"])[font]; ok {
		if st := d.name(d.dict(fo)["Subtype"]); st == "Type1" || st == "TrueType" {
			fontObj = fo
		}
	}
	return &Stream{
		Dict: Dict{
			"Type":      Name("XObject"),
			"Subtype":   Name("Form"),
			"BBox":      Array{0, 0, width, height},
			"Resources": Dict{"Font": Dict{font: fontObj}},
		},
		Data: c.Bytes(),
	}
}

// parseDA extracts font, size and color from a default appearance string
// such as "/Helv 12 Tf 0 g".
func parseDA(da string) (font Name, size float64, color string) {
	font, color = "Helv", "0 g"
	t := strings.Fields(da)
	for i, tok := range t {
		switch {
		case tok == "Tf" && i >= 2:
			font = Name(strings.TrimPrefix(t[i-2], "/"))
			size, _ = strconv.ParseFloat(t[i-1], 64)
		case tok == "g" && i >= 1:
			color = strings.Join(t[i-1:i+1], " ")
		case tok == "rg" && i >= 3:
			color = strings.Join(t[i-3:i+1], " ")
		case tok == "k" && i >= 4:
			color = strings.Join(t[i-4:i+1], " ")
		}
	}
	return
}

// textWidth approximates Helvetica: good enough for alignment and wrapping.
func textWidth(s string, size float64) float64 {
	return float64(len([]rune(s))) * size * 0.52
}

func wrap(s string, size, width float64) []string {
	var out []string
	for _, para := range strings.Split(s, "\n") {
		line := ""
		for _, word := range strings.Fields(para) {
			if line != "" && textWidth(line+" "+word, size) > width {
				out = append(out, line)
				line = word
			} else if line == "" {
				line = word
			} else {
				line += " " + word
			}
		}
		out = append(out, line)
	}
	return out
}

func toWinAnsi(s string) []byte {
	out := make([]byte, 0, len(s))
	for _, r := range s {
		switch b, ok := winAnsi[r]; {
		case ok:
			out = append(out, b)
		case r >= 0x20 && r < 0x7f, r >= 0xa0 && r <= 0xff:
			out = append(out, byte(r))
		default:
			out = append(out, '?')
		}
	}
	return out
}

func ftoa(f float64) string { return strconv.FormatFloat(f, 'f', 2, 64) }

func abs64(f float64) float64 {
	if f < 0 {
		return -f
	}
	return f
}

func clamp(v, lo, hi float64) float64 { return max(lo, min(hi, v)) }

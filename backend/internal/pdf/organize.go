package pdf

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"slices"
)

// Organize makes a new PDF of the pages asked for, in the order given: a page
// may be left out, repeated or turned.
//
// The result is built from nothing: only what the chosen pages draw, their
// annotations and their form fields are copied over. A reference to a page left out, to one of its annotations or to a field
// that only it had is dropped wherever it is found, and shared resources are cut
// down to what the chosen pages use. Bookmarks, named destinations, page labels,
// the structure tree and the XML metadata are not carried over, since they are
// about the document as a whole. When pages are left out, neither are the title,
// the author and the rest of the document information, and layers, form fonts,
// color spaces, button values and private data of other programs are cut down in
// the same way.

// ErrInseparable is returned when a page can't be read well enough to tell what
// it shares with the pages to leave out.
var ErrInseparable = errors.New("pdf: the pages cannot be told apart")

// ErrTooMuchToRepeat is returned when the copies of pages add up to too much.
var ErrTooMuchToRepeat = errors.New("pdf: the pages are too large to repeat this often")

// PagePick is one page of an organized document.
type PagePick struct {
	Index  int // of the source page, from 0
	Rotate int // turned clockwise by 0, 90, 180 or 270 degrees, on top of its own
}

// Keys of a page that are copied. The others point elsewhere (article beads,
// actions, the structure tree, thumbnails, private data of other programs).
var pageKeys = []Name{"BleedBox", "TrimBox", "ArtBox", "UserUnit", "Group", "Trans", "Dur", "Tabs", "Contents"}

// Keys that belong to a form field, and not to the widget that shows it, when
// the two share one dictionary.
var fieldKeys = []Name{"FT", "T", "TU", "TM", "Ff", "V", "DV", "MaxLen", "Opt", "Lock", "SV"}

// Where each operator that takes a name looks it up in the resources. Images,
// shadings, other color spaces and transparency groups name color spaces too:
// see colorSpaces.
var looksIn = map[string]Name{
	"Tf": "Font", "Do": "XObject", "gs": "ExtGState", "sh": "Shading",
	"cs": "ColorSpace", "CS": "ColorSpace",
	"sc": "Pattern", "SC": "Pattern", "scn": "Pattern", "SCN": "Pattern",
	"BDC": "Properties", "DP": "Properties",
}

// resource is a name content draws with, in its category of the resources.
type resource struct{ category, name Name }

type organizer struct {
	d     *Doc
	u     *update
	c     *copier
	pages []page

	picks     []PagePick
	out       []Ref          // the new pages, one for each pick
	annots    [][]organAnnot // of each new page
	copies    map[int][]Ref  // source annotation -> its copies
	parents   map[Ref]Ref    // copy of a widget -> the field it hangs from
	fields    map[int]Ref    // source field -> the new one
	dropped   map[int]bool   // objects of the pages left out
	removing  bool           // some page is left out
	unread    bool           // a page or a drawing could not be read
	resources map[int]Object // source page -> its resources in the new file
	visited   map[int]bool   // fields walked and widgets taken
	buttons   map[Ref]button // new widget or field -> what it holds
}

// button is what is on the new pages of a button, or of a part of its field.
type button struct {
	kind   Name            // of the field, when it has widgets under it
	states map[string]bool // its widgets can be set to
	lost   bool            // some widget is left out
}

// organAnnot is an annotation of a new page: a copy of ref, or of the dictionary
// written in the list itself.
type organAnnot struct {
	src  Object
	num  int // of the source, 0 for one written in the list
	dict Dict
	ref  Ref
}

// Organize returns the new PDF. The document is only read.
func (d *Doc) Organize(picks []PagePick) ([]byte, error) {
	return d.build(picks, false)
}

// build is Organize. With grouped, the pages of each PDF of a merged document
// stay together under a node of their own, so the result is a merged document
// too; picks must then list the pages of one PDF next to each other.
func (d *Doc) build(picks []PagePick, grouped bool) ([]byte, error) {
	o := &organizer{
		d: d, pages: d.pages(), picks: picks,
		copies: map[int][]Ref{}, parents: map[Ref]Ref{}, fields: map[int]Ref{}, dropped: map[int]bool{},
		resources: map[int]Object{}, visited: map[int]bool{}, buttons: map[Ref]button{},
	}
	if len(picks) == 0 {
		return nil, errors.New("pdf: there are no pages to take")
	}
	for _, p := range picks {
		if p.Index < 0 || p.Index >= len(o.pages) {
			return nil, fmt.Errorf("pdf: there is no page %d", p.Index+1)
		}
		if !slices.Contains([]int{0, 90, 180, 270}, p.Rotate) {
			return nil, errors.New("pdf: pages turn in steps of 90 degrees")
		}
	}

	// A new file: a header to write after, and the catalog as object 1.
	blank := &Doc{data: []byte("%PDF-1.7\n%\xe2\xe3\xcf\xd3\n"), trailer: Dict{"Root": Ref{1, 0}}}
	o.u = &update{d: blank, objs: map[int]Object{}, gens: map[int]int{}, next: 1}
	root, tree := o.u.add(nil), o.u.add(nil)
	o.c = &copier{u: o.u, src: d, refs: map[int]Ref{}, skip: o.skip, limit: maxOrganized}

	o.drop()
	if o.removing {
		o.c.prepare = o.trim // before anything is copied
	}
	if err := o.reserve(); err != nil {
		return nil, err
	}
	catalog := Dict{"Type": Name("Catalog"), "Pages": tree}
	form := o.form()
	if form != nil {
		catalog["AcroForm"] = o.u.add(form)
	}
	if grouped {
		o.parts(tree)
	} else {
		for i := 0; i < len(o.picks) && !o.c.over(); i++ {
			o.page(i, tree)
		}
		o.u.objs[tree.Num] = Dict{"Type": Name("Pages"), "Kids": refArray(o.out), "Count": len(o.out)}
	}

	source := d.dict(d.trailer["Root"])
	for _, k := range []Name{"Lang", "OCProperties", "OutputIntents"} {
		if v, ok := source[k]; ok && (k != "OCProperties" || !o.removing) {
			catalog[k] = o.c.value(v)
		}
	}
	o.u.objs[root.Num] = catalog
	o.info(blank)
	o.c.run()
	if o.removing { // both depend on what was copied
		if layers := o.layers(source["OCProperties"]); layers != nil {
			catalog["OCProperties"] = layers
		}
		if form != nil {
			o.formFonts(form)
		}
		o.c.run()
	}

	switch {
	case o.unread:
		return nil, ErrInseparable
	case o.c.over() || !o.fits():
		return nil, ErrTooMuchToRepeat
	}
	data, err := o.u.bytes()
	if err != nil {
		return nil, err
	}
	out, err := Open(data)
	if err != nil {
		return nil, err
	}
	return out.Rewrite(), nil
}

// drop lists what belongs to the pages left out: the pages, their content and
// their annotations, unless a chosen page has them too.
func (o *organizer) drop() {
	taken := map[int]bool{}
	for _, p := range o.picks {
		taken[p.Index] = true
	}
	kept := map[int]bool{}
	mark := func(pg page, set map[int]bool) {
		if pg.ref.Num != 0 {
			set[pg.ref.Num] = true
		}
		for _, key := range []Name{"Contents", "Annots"} {
			if r, ok := pg.dict[key].(Ref); ok {
				set[r.Num] = true
			}
			for _, e := range o.d.array(pg.dict[key]) {
				if r, ok := e.(Ref); ok {
					set[r.Num] = true
				}
			}
		}
	}
	for i, pg := range o.pages {
		if taken[i] {
			mark(pg, kept)
		} else {
			o.removing = true
			mark(pg, o.dropped)
		}
	}
	for n := range kept {
		delete(o.dropped, n)
	}
	if o.removing {
		o.dropResources()
	}
}

// dropResources adds the resource lists of the document. A new file gets its
// own, cut down to what is drawn, so no reference to an old one is followed.
func (o *organizer) dropResources() {
	add := func(v Object) {
		if r, ok := v.(Ref); ok {
			o.dropped[r.Num] = true
		}
	}
	for _, pg := range o.pages {
		add(pg.inh["Resources"])
		for category, v := range pg.resources {
			if category != "ProcSet" { // kept whole
				add(v)
			}
		}
	}
}

// skip tells the copier what never to follow a reference into: whatever was
// dropped, and anything of the document's structure that wasn't given a copy of
// its own, wherever it hangs from.
func (o *organizer) skip(num int) bool {
	if o.dropped[num] {
		return true
	}
	// The catalog by its number too, as not every one says what it is.
	if root, ok := o.d.trailer["Root"].(Ref); ok && root.Num == num {
		return true
	}
	dict := o.d.dict(Ref{Num: num})
	switch o.d.name(dict["Type"]) {
	case "Page", "Pages", "Catalog", "StructTreeRoot", "StructElem", "Outlines", "Annot":
		return true
	}
	_, field := dict["FT"]
	_, kids := dict["Kids"]
	_, placed := dict["Rect"]
	return field || kids || placed && dict["Subtype"] != nil
}

// reserve gives every new page and annotation its number, so references between
// them resolve however they are met.
func (o *organizer) reserve() error {
	repeats := 0                 // annotations copied more than once
	listed := map[*Object]bool{} // the lists of annotations taken, by their first entry
	for _, p := range o.picks {
		pg := o.pages[p.Index]
		ref := o.u.add(nil)
		o.out = append(o.out, ref)
		if _, again := o.c.refs[pg.ref.Num]; pg.ref.Num != 0 && !again {
			o.c.refs[pg.ref.Num] = ref // links go to the first copy
		}
		var list []organAnnot
		seen := map[int]bool{}
		source := o.d.array(pg.dict["Annots"])
		again := len(source) > 0 && listed[&source[0]] // picked twice, or shared by pages
		if len(source) > 0 {
			listed[&source[0]] = true
		}
		for _, a := range source {
			r, isRef := a.(Ref)
			dict := o.d.dict(a)
			if dict == nil || isRef && seen[r.Num] {
				continue
			}
			repeat := again // for one written in the list
			if isRef {
				repeat = len(o.copies[r.Num]) > 0
			}
			if repeat {
				if repeats++; repeats > maxCopiedAnnots {
					return ErrTooMuchToRepeat
				}
			}
			an := organAnnot{src: a, dict: dict, ref: o.u.add(nil)}
			if isRef {
				seen[r.Num], an.num = true, r.Num
				o.copies[r.Num] = append(o.copies[r.Num], an.ref)
				if _, again := o.c.refs[r.Num]; !again {
					o.c.refs[r.Num] = an.ref
				}
			}
			list = append(list, an)
		}
		o.annots = append(o.annots, list)
	}
	return nil
}

// form rebuilds the form from the widgets on the new pages, or returns nil when
// they have none.
func (o *organizer) form() Dict {
	source := o.d.acroForm()
	var fields Array
	for _, f := range o.d.array(source["Fields"]) {
		if r, ok := f.(Ref); ok {
			for _, n := range o.field(r, Ref{}, "", 0) {
				fields = append(fields, n)
			}
		}
	}
	if len(fields) == 0 {
		return nil
	}
	form := Dict{"Fields": fields}
	for _, k := range []Name{"DA", "Q", "NeedAppearances"} {
		if v, ok := source[k]; ok {
			form[k] = o.c.value(v)
		}
	}
	if !o.removing { // otherwise formFonts does it, once the fields are written
		dr := Dict{}
		for _, k := range []Name{"Font", "Encoding"} {
			if v, ok := o.d.dict(source["DR"])[k]; ok {
				dr[k] = o.c.value(v)
			}
		}
		if len(dr) > 0 {
			form["DR"] = dr
		}
	}
	var order Array
	for _, f := range o.d.array(source["CO"]) {
		if r, ok := f.(Ref); ok {
			if n, kept := o.fields[r.Num]; kept {
				order = append(order, n)
			}
		}
	}
	if len(order) > 0 {
		form["CO"] = order
	}
	return form
}

// field copies a field and what hangs from it, and returns what takes its place
// in the list it is in: nothing when none of its widgets is on a new page.
func (o *organizer) field(ref, parent Ref, kind Name, depth int) []Ref {
	dict := o.d.dict(ref)
	if dict == nil || depth > 32 || o.visited[ref.Num] {
		return nil
	}
	o.visited[ref.Num] = true
	if ft := o.d.name(dict["FT"]); ft != "" {
		kind = ft
	}
	kids := o.d.array(dict["Kids"])
	if kids == nil { // the field and its only widget are one dictionary
		copies := o.copies[ref.Num]
		switch len(copies) {
		case 0:
			return nil
		case 1:
			o.fields[ref.Num] = copies[0]
			if parent.Num != 0 {
				o.parents[copies[0]] = parent
			}
			o.buttons[copies[0]] = o.leaf(dict)
			return copies
		}
		// Several copies show one field: it moves to a dictionary of its own.
		own := o.u.add(nil)
		o.fields[ref.Num], o.c.refs[ref.Num] = own, own
		fd := Dict{}
		for _, k := range append(slices.Clone(fieldKeys), "DA", "Q", "DS", "RV", "I", "TI", "AA") {
			if v, ok := dict[k]; ok {
				fd[k] = o.c.value(v)
			}
		}
		fd["Kids"] = refArray(copies)
		o.buttons[own] = o.leaf(dict)
		if parent.Num != 0 {
			fd["Parent"] = parent
		}
		for _, w := range copies {
			o.parents[w] = own
		}
		o.u.objs[own.Num] = fd
		return []Ref{own}
	}

	own := o.u.add(nil)
	options := o.d.array(dict["Opt"])
	perWidget := kind == "Btn" && len(options) == len(kids)
	var out []Ref
	var values Array
	lost := false // a kid has nothing on the new pages
	taken := button{kind: kind, states: map[string]bool{}}
	for i, k := range kids {
		r, ok := k.(Ref)
		kd := o.d.dict(k)
		if !ok || kd == nil {
			lost = true
			continue
		}
		_, named := kd["T"]
		if _, parented := kd["Kids"]; named || parented {
			below := o.field(r, own, kind, depth+1)
			lost = lost || len(below) == 0
			for _, b := range below {
				taken.lost = taken.lost || o.buttons[b].lost
				maps.Copy(taken.states, o.buttons[b].states)
			}
			out = append(out, below...)
			continue
		}
		if o.visited[r.Num] {
			continue // a widget is taken once, however often it is listed
		}
		o.visited[r.Num] = true
		lost = lost || len(o.copies[r.Num]) == 0
		if len(o.copies[r.Num]) > 0 {
			maps.Copy(taken.states, o.leaf(kd).states)
		}
		for _, w := range o.copies[r.Num] {
			o.parents[w] = own
			out = append(out, w)
			if perWidget {
				values = append(values, o.c.value(options[i]))
			}
		}
	}
	if len(out) == 0 {
		return nil // nothing reaches own, so it isn't written
	}
	o.fields[ref.Num], o.c.refs[ref.Num] = own, own
	fd := dict.clone()
	delete(fd, "Kids")
	delete(fd, "Parent")
	delete(fd, "P")
	// A button's export values that can't be matched to its widgets go when
	// some widget does.
	if perWidget || kind == "Btn" && lost && o.removing {
		delete(fd, "Opt")
	}
	taken.lost = taken.lost || lost
	o.buttons[own] = taken
	if taken.lost && o.removing {
		o.unchoose(fd, kind, taken.states) // before the values are copied
	}
	fd, _ = o.c.value(fd).(Dict)
	fd["Kids"] = refArray(out)
	if perWidget {
		fd["Opt"] = values
	}
	if parent.Num != 0 {
		fd["Parent"] = parent
	}
	o.u.objs[own.Num] = fd
	return []Ref{own}
}

// leaf is what a widget that is on a new page holds. It is only looked at when
// pages are left out.
func (o *organizer) leaf(widget Dict) button {
	states := map[string]bool{}
	if !o.removing {
		return button{states: states}
	}
	for _, s := range o.d.states(widget) {
		states[s] = true
	}
	if as := o.d.name(widget["AS"]); as != "" {
		states[string(as)] = true
	}
	return button{states: states}
}

// unchoose removes from a field the chosen values that none of its widgets has.
// The value of any other kind of field belongs to all of its widgets.
func (o *organizer) unchoose(field Dict, kind Name, states map[string]bool) {
	for _, k := range []Name{"V", "DV"} {
		v := o.d.Resolve(field[k])
		switch v.(type) {
		case Name:
		case String:
			if kind != "Btn" {
				continue
			}
		default:
			if kind == "Btn" {
				delete(field, k)
			}
			continue
		}
		if s := o.d.textValue(v); s != "Off" && !states[s] {
			delete(field, k)
		}
	}
}

// parts writes the pages under one node for each PDF they come from, and the
// page tree root that marks the document as merged (see Parts).
func (o *organizer) parts(tree Ref) {
	_, node, _ := o.d.partsRoot()
	source := o.d.array(node["Kids"])
	var order Array
	var kids Array // of the part being written
	var own Ref
	for i := 0; i < len(o.picks) && !o.c.over(); i++ {
		part := o.pages[o.picks[i].Index].part
		if i == 0 || part != o.pages[o.picks[i-1].Index].part {
			own, kids = o.u.add(nil), nil
			order = append(order, own)
		}
		o.page(i, own)
		kids = append(kids, o.out[i])
		pd := Dict{"Type": Name("Pages"), "Parent": tree, "Kids": kids, "Count": len(kids)}
		if part < len(source) {
			if name, ok := o.d.Resolve(o.d.dict(source[part])["TinyName"]).(String); ok {
				pd["TinyName"] = name
			}
		}
		o.u.objs[own.Num] = pd
	}
	o.u.objs[tree.Num] = Dict{"Type": Name("Pages"), "Kids": order, "Count": len(o.out), "TinyParts": true}
}

// page writes the i-th new page and its annotations.
func (o *organizer) page(i int, tree Ref) {
	pick := o.picks[i]
	pg := o.pages[pick.Index]
	pd := Dict{"Type": Name("Page"), "Parent": tree, "MediaBox": Array{0, 0, 612, 792}}
	for _, k := range pageKeys {
		if v, ok := pg.dict[k]; ok {
			pd[k] = o.c.value(v)
		}
	}
	// The new tree has nothing to inherit from.
	for _, k := range []Name{"MediaBox", "CropBox"} {
		if v, ok := pg.inh[k]; ok {
			pd[k] = o.c.value(v)
		}
	}
	if turn := (pg.rotate/90*90 + pick.Rotate) % 360; turn != 0 {
		pd["Rotate"] = turn
	}
	res, ok := o.resources[pick.Index]
	if !ok { // copies of a page share them
		res = o.pageResources(pg)
		o.resources[pick.Index] = res
	}
	pd["Resources"] = res

	here := map[int]Ref{} // the annotations of this page
	var list Array
	for _, a := range o.annots[i] {
		if a.num != 0 {
			here[a.num] = a.ref
		}
		list = append(list, a.ref)
	}
	for _, a := range o.annots[i] {
		if o.c.over() {
			break
		}
		o.u.objs[a.ref.Num] = o.annotation(a, o.out[i], here)
	}
	if list != nil {
		pd["Annots"] = list
	}
	o.u.objs[o.out[i].Num] = pd
}

func (o *organizer) pageResources(pg page) Object {
	if !o.removing {
		if r, ok := pg.inh["Resources"].(Ref); ok {
			return o.c.value(r)
		}
		return o.u.add(o.c.value(pg.resources))
	}
	// Only what this page draws, as the list may name what other pages use.
	var content [][]byte
	size := 0
	streams := o.d.array(pg.dict["Contents"])
	if streams == nil {
		streams = Array{pg.dict["Contents"]}
	}
	for _, c := range streams {
		s, ok := o.d.Resolve(c).(*Stream)
		if !ok {
			continue
		}
		data, cost, err := o.d.decodeCost(s)
		if size += cost; err != nil || size > maxContent {
			o.unread = true
			break
		}
		content = append(content, data)
	}
	used := map[resource]bool{}
	o.names(bytes.Join(content, []byte("\n")), pg.resources, used, map[int]bool{}, 0)
	o.keepGroupSpace(pg.dict, pg.resources, used)
	return o.u.add(o.c.value(o.cut(pg.resources, used)))
}

// cut keeps of a resource dictionary what is named in used. The result is
// written out in full, so nothing it was shared with comes along.
func (o *organizer) cut(res Dict, used map[resource]bool) Dict {
	out := Dict{}
	for category, v := range res {
		switch category {
		case "XObject", "Pattern", "Shading", "Properties", "Font", "ExtGState", "ColorSpace":
			kept := Dict{}
			for name, entry := range o.d.dict(v) {
				if used[resource{category, name}] {
					kept[name] = entry
				}
			}
			out[category] = kept
		case "ProcSet":
			out[category] = v
		}
	}
	return out
}

// names collects in used the names content draws with, looking into the drawings
// that borrow res, as they have no resources of their own.
func (o *organizer) names(content []byte, res Dict, used map[resource]bool, seen map[int]bool, depth int) {
	var found []resource
	space := o.colorSpaces(res, used)
	// Device colors use the default spaces without naming them.
	for _, name := range []Name{"DefaultGray", "DefaultRGB", "DefaultCMYK"} {
		space(name, 0)
	}
	for _, op := range parseContent(content) {
		if op.name == "BI" {
			space(inlineSpace(op.raw), 0)
		}
		category, takesName := looksIn[op.name]
		if !takesName {
			continue
		}
		args := op.args
		if category == "Properties" {
			args = args[min(1, len(args)):] // the first operand is a tag
		}
		for _, a := range args {
			name, ok := a.(Name)
			if r := (resource{category, name}); ok && !used[r] {
				used[r] = true
				found = append(found, r)
			}
		}
	}
	borrowed := func(v Object) {
		ref, ok := v.(Ref)
		s, isStream := o.d.Resolve(v).(*Stream)
		if isStream { // readers may look its group up where it is drawn from
			o.keepGroupSpace(s.Dict, res, used)
		}
		if !ok || !isStream || seen[ref.Num] || s.Dict["Resources"] != nil ||
			o.d.name(s.Dict["Subtype"]) == "Image" {
			return
		}
		seen[ref.Num] = true
		data, err := o.d.decode(s)
		if err != nil || depth > 8 {
			o.unread = true
			return
		}
		o.names(data, res, used, seen, depth+1)
	}
	glyphs := func(v Object) {
		if font := o.d.dict(v); font["Resources"] == nil {
			for _, glyph := range o.d.dict(font["CharProcs"]) {
				borrowed(glyph)
			}
		}
	}
	state := func(v Object) { // a graphics state may draw a mask and set a font
		gs := o.d.dict(v)
		borrowed(o.d.dict(gs["SMask"])["G"])
		if font := o.d.array(gs["Font"]); len(font) > 0 {
			glyphs(font[0])
		}
	}
	for _, r := range found {
		entry := o.d.dict(res[r.category])[r.name]
		switch r.category {
		case "XObject":
			borrowed(entry)
			if image := o.d.dict(entry); o.d.name(image["Subtype"]) == "Image" {
				space(image["ColorSpace"], 0)
			}
		case "Pattern":
			borrowed(entry)
			pattern := o.d.dict(entry)
			state(pattern["ExtGState"])
			space(o.d.dict(pattern["Shading"])["ColorSpace"], 0)
		case "Shading":
			space(o.d.dict(entry)["ColorSpace"], 0)
		case "ColorSpace":
			space(entry, 0)
		case "ExtGState":
			state(entry)
		case "Font":
			glyphs(entry)
		}
	}
}

// colorSpaces returns a function that marks as used the entries of res that a
// color space names: itself, or the space it is based on.
func (o *organizer) colorSpaces(res Dict, used map[resource]bool) func(Object, int) {
	var mark func(Object, int)
	mark = func(space Object, depth int) {
		if depth > 8 {
			o.unread = true
			return
		}
		switch v := o.d.Resolve(space).(type) {
		case Name:
			if r := (resource{"ColorSpace", v}); !used[r] {
				used[r] = true
				mark(o.d.dict(res["ColorSpace"])[v], depth+1)
			}
		case Array:
			if len(v) == 0 {
				return
			}
			base := 0
			switch o.d.name(v[0]) {
			case "Indexed", "I", "Pattern":
				base = 1
			case "Separation", "DeviceN":
				base = 2 // before it are the names of the colorants
			}
			if base > 0 && base < len(v) {
				mark(v[base], depth+1)
			}
		}
	}
	return mark
}

// keepGroupSpace marks as used what the transparency group of a page or a
// drawing names in res. A group never gets the pages refused: a color space
// that can't be followed to its end is left as it is.
func (o *organizer) keepGroupSpace(dict, res Dict, used map[resource]bool) {
	unread := o.unread
	o.colorSpaces(res, used)(o.d.dict(dict["Group"])["CS"], 0)
	o.unread = unread
}

// inlineSpace is the color space the entries of an inline image name, or nil.
func inlineSpace(raw []byte) Object {
	p := &parser{b: raw[min(2, len(raw)):]} // past BI
	for {
		key, err := p.parse()
		if err != nil || key == keyword("ID") {
			return nil
		}
		value, err := p.parse()
		if err != nil {
			return nil
		}
		if key == Name("CS") || key == Name("ColorSpace") {
			return value
		}
	}
}

// trim prepares a dictionary or a stream to be copied when pages are left out.
// It drops what may be about other pages (private data of other programs, the
// targets of actions that name structure elements or article threads) and cuts
// the resources of a drawing (a form, a pattern or a font made of drawings) down
// to what it draws with: they are often the list every page shares.
func (o *organizer) trim(v Object) Object {
	switch v := v.(type) {
	case *Stream:
		v = &Stream{Dict: o.strip(v.Dict), Data: v.Data}
		if v.Dict["Resources"] == nil {
			return v
		}
		res := o.d.dict(v.Dict["Resources"])
		data, err := o.d.decode(v)
		if err != nil {
			o.unread = true
			return v
		}
		used := map[resource]bool{}
		o.names(data, res, used, map[int]bool{}, 0)
		o.keepGroupSpace(v.Dict, res, used)
		dict := v.Dict.clone()
		dict["Resources"] = o.cut(res, used)
		return &Stream{Dict: dict, Data: v.Data}
	case Dict:
		v = o.strip(v)
		if v["CharProcs"] == nil || v["Resources"] == nil {
			return v
		}
		res := o.d.dict(v["Resources"])
		used := map[resource]bool{}
		for _, glyph := range o.d.dict(v["CharProcs"]) {
			if s, ok := o.d.Resolve(glyph).(*Stream); ok {
				data, err := o.d.decode(s)
				if err != nil {
					o.unread = true
				}
				o.names(data, res, used, map[int]bool{}, 0)
			}
		}
		dict := v.clone()
		dict["Resources"] = o.cut(res, used)
		return dict
	}
	return v
}

// strip returns the dictionary without the entries trim drops, copying it only
// when it has any.
func (o *organizer) strip(dict Dict) Dict {
	drop := []Name{"PieceInfo"}
	switch o.d.name(dict["S"]) {
	case "GoTo":
		drop = append(drop, "SD")
	case "Thread":
		drop = append(drop, "D", "B")
	}
	if !slices.ContainsFunc(drop, func(k Name) bool { _, has := dict[k]; return has }) {
		return dict
	}
	out := dict.clone()
	for _, k := range drop {
		delete(out, k)
	}
	return out
}

// layers rebuilds the optional content properties from the layers the new pages
// use, with their default visibility, or returns nil when they use none. The
// order, the labels and the alternative configurations are free text about the
// whole document, so they stay behind.
func (o *organizer) layers(source Object) Dict {
	props := o.d.dict(source)
	used := func(list Object) Array {
		out := Array{}
		for _, e := range o.d.array(list) {
			if r, ok := e.(Ref); ok {
				if n, copied := o.c.refs[r.Num]; copied {
					out = append(out, n)
				}
			}
		}
		return out
	}
	all := used(props["OCGs"])
	if len(all) == 0 {
		return nil
	}
	from := o.d.dict(props["D"])
	config := Dict{}
	if v, ok := from["BaseState"]; ok {
		config["BaseState"] = o.c.value(v)
	}
	for _, k := range []Name{"ON", "OFF"} {
		if list := used(from[k]); len(list) > 0 {
			config[k] = list
		}
	}
	var automatic Array
	for _, e := range o.d.array(from["AS"]) {
		usage := o.d.dict(e)
		list := used(usage["OCGs"])
		if len(list) == 0 {
			continue
		}
		entry := Dict{"OCGs": list}
		for _, k := range []Name{"Event", "Category"} {
			if v, ok := usage[k]; ok {
				entry[k] = o.c.value(v)
			}
		}
		automatic = append(automatic, entry)
	}
	if len(automatic) > 0 {
		config["AS"] = automatic
	}
	return Dict{"OCGs": all, "D": config}
}

// formFonts gives the form the fonts that it and what was copied of it write
// with, as the default appearance strings name them.
func (o *organizer) formFonts(form Dict) {
	named := map[Name]bool{}
	collect := func(da Object) {
		if r, ok := da.(Ref); ok {
			da = o.u.objs[r.Num]
		}
		s, _ := da.(String)
		for _, op := range parseContent(s) {
			for _, a := range op.args {
				if name, ok := a.(Name); ok {
					named[name] = true
				}
			}
		}
	}
	collect(form["DA"])
	for _, v := range o.u.objs {
		if dict, ok := v.(Dict); ok {
			collect(dict["DA"])
		}
	}
	source := o.d.dict(o.d.acroForm()["DR"])
	dr := Dict{}
	fonts := Dict{}
	for name, f := range o.d.dict(source["Font"]) {
		if named[name] {
			fonts[name] = o.c.value(f)
		}
	}
	if len(fonts) > 0 {
		dr["Font"] = fonts
	}
	if v, ok := source["Encoding"]; ok {
		dr["Encoding"] = o.c.value(v)
	}
	if len(dr) > 0 {
		form["DR"] = dr
	}
}

// annotation is the copy of one annotation for the page it is now on.
func (o *organizer) annotation(a organAnnot, on Ref, here map[int]Ref) Dict {
	src := a.dict.clone()
	for _, k := range []Name{"P", "Popup", "Parent", "IRT", "StructParent"} {
		delete(src, k)
	}
	// A jump inside the document only stays when it names a page that did.
	if dest, ok := src["Dest"]; ok && !o.lands(dest) {
		delete(src, "Dest")
	}
	if action := o.d.dict(src["A"]); o.d.name(action["S"]) == "GoTo" && !o.lands(action["D"]) {
		delete(src, "A")
	}
	if own, ok := o.fields[a.num]; ok && own != a.ref { // the field moved out of its widget
		for _, k := range fieldKeys {
			delete(src, k)
		}
		delete(src, "AA")
	}
	// A widget may hold a chosen value of its own.
	if field, ok := o.parents[a.ref]; ok && o.removing && o.buttons[field].lost {
		o.unchoose(src, o.buttons[field].kind, o.buttons[field].states)
	}
	out, _ := o.c.value(src).(Dict)
	out["P"] = on
	for _, k := range []Name{"Popup", "Parent", "IRT"} {
		if r, ok := a.dict[k].(Ref); ok {
			if n, same := here[r.Num]; same {
				out[k] = n
			}
		}
	}
	if field, ok := o.parents[a.ref]; ok {
		out["Parent"] = field
	}
	return out
}

// lands tells whether a destination names a page that is in the new file.
func (o *organizer) lands(dest Object) bool {
	a := o.d.array(dest)
	if len(a) == 0 {
		return false // a name: the list they are looked up in is left behind
	}
	r, ok := a[0].(Ref)
	_, kept := o.c.refs[r.Num]
	return ok && kept
}

// info carries over what the document says about itself. It describes the whole
// of it, so it is left behind with the pages.
func (o *organizer) info(blank *Doc) {
	if o.removing {
		return
	}
	source := o.d.dict(o.d.trailer["Info"])
	info := Dict{}
	for _, k := range []Name{"Title", "Author", "Subject", "Keywords", "Creator", "Producer", "CreationDate", "ModDate"} {
		if s, ok := o.d.Resolve(source[k]).(String); ok {
			info[k] = s
		}
	}
	if len(info) > 0 {
		blank.trailer["Info"] = o.u.add(info)
	}
}

// fits tells whether the objects stay within maxOrganized, before they are all
// written out. Drawings aren't counted: each is stored once however often its
// page is repeated.
func (o *organizer) fits() bool {
	var b bytes.Buffer
	total := 0
	for _, v := range o.u.objs {
		if _, stream := v.(*Stream); stream {
			continue
		}
		b.Reset()
		writeObject(&b, v)
		if total += b.Len(); total > maxOrganized {
			return false
		}
	}
	return true
}

func refArray(refs []Ref) Array {
	out := make(Array, len(refs))
	for i, r := range refs {
		out[i] = r
	}
	return out
}

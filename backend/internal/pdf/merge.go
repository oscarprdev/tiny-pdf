package pdf

import (
	"errors"
	"fmt"
)

// PageCount is the number of pages of the document.
func (d *Doc) PageCount() int { return len(d.pages()) }

// copier copies objects from another document into an update, giving them
// new numbers and rewriting every reference on the way.
type copier struct {
	u     *update
	src   *Doc
	refs  map[int]Ref // source object number -> its copy
	queue []int       // copies whose content is still to be written

	skip    func(num int) bool  // optional: objects not to follow, a reference to one is left out
	prepare func(Object) Object // optional: what to copy in place of a dictionary or a stream

	limit, spent int // optional: what the copies may add up to, and do so far
}

// over tells whether the copies went past the limit. Lists and dictionaries are
// copied empty from then on, so the result is of no use.
func (c *copier) over() bool { return c.limit > 0 && c.spent > c.limit }

// spend counts n more bytes and tells whether the copies are still within the
// limit.
func (c *copier) spend(n int) bool {
	c.spent += n
	return !c.over()
}

func (c *copier) ref(r Ref) Ref {
	if n, ok := c.refs[r.Num]; ok {
		return n
	}
	n := c.u.add(nil) // reserved now, filled by run
	c.refs[r.Num] = n
	c.queue = append(c.queue, r.Num)
	return n
}

// value returns a copy of o that only points at copied objects.
func (c *copier) value(o Object) Object {
	switch v := o.(type) {
	case Ref:
		if _, done := c.refs[v.Num]; !done && c.skip != nil && c.skip(v.Num) {
			return nil
		}
		return c.ref(v)
	case String:
		c.spend(len(v))
	case Name:
		c.spend(len(v))
	case Array:
		if !c.spend(copiedValue * len(v)) {
			return Array{}
		}
		out := make(Array, len(v))
		for i, e := range v {
			out[i] = c.value(e)
		}
		return out
	case Dict:
		if c.over() {
			return Dict{}
		}
		if c.prepare != nil {
			v = c.prepare(v).(Dict)
		}
		size := copiedValue * len(v)
		for k := range v {
			size += len(k)
		}
		if !c.spend(size) {
			return Dict{}
		}
		out := make(Dict, len(v))
		for k, e := range v {
			if x := c.value(e); x != nil || e == nil {
				out[k] = x
			}
		}
		return out
	case *Stream:
		if c.over() {
			return &Stream{Dict: Dict{}}
		}
		if c.prepare != nil {
			v = c.prepare(v).(*Stream)
		}
		dict := v.Dict.clone()
		delete(dict, "Length") // written from the data
		return &Stream{Dict: c.value(dict).(Dict), Data: v.Data}
	}
	return o
}

// run writes the content of every reserved object, following references
// until nothing new is reached.
func (c *copier) run() {
	for len(c.queue) > 0 && !c.over() {
		n := c.queue[0]
		c.queue = c.queue[1:]
		c.u.objs[c.refs[n].Num] = c.value(c.src.object(n))
	}
}

// Merge appends the pages of other after the last page of d and returns
// the PDF with an incremental update appended: the original bytes stay
// untouched and other is not modified.
//
// The page trees of both documents become children of a new root marked
// /TinyParts (see Parts), so each keeps its own inherited resources and
// sizes and can be moved or removed later. Merging again adds one more
// child to that root. name and otherName label the two PDFs. Form fields of
// other join the form of d; a field whose name is already taken is renamed
// "name (2)", since fields with the same name would share one value.
func (d *Doc) Merge(other *Doc, name, otherName string) ([]byte, error) {
	rootRef, ok := d.trailer["Root"].(Ref)
	catalog := d.dict(rootRef)
	if !ok || catalog == nil || d.dict(catalog["Pages"]) == nil {
		return nil, errors.New("pdf: the document has no pages")
	}
	srcPages := other.dict(other.trailer["Root"])["Pages"]
	added := other.PageCount()
	if added == 0 || other.dict(srcPages) == nil {
		return nil, errors.New("pdf: the PDF to add has no pages")
	}

	u := d.newUpdate()
	c := &copier{u: u, src: other, refs: map[int]Ref{}}
	treeRef, tree, appending := d.partsRoot() // d is already a merged document
	root, first := treeRef, Ref{}
	if !appending {
		root = u.add(nil) // the new top of the page tree
		if r, ok := catalog["Pages"].(Ref); ok {
			first = r
			pd := u.edit(widget{r, d.dict(r), true})
			pd["Parent"] = root
			if _, named := pd["TinyName"]; !named {
				pd["TinyName"] = encodeText(name)
			}
		} else {
			pages := d.dict(catalog["Pages"]).clone()
			pages["Parent"] = root
			pages["TinyName"] = encodeText(name)
			first = u.add(pages)
		}
	}

	var second Ref // the page tree of other
	if r, ok := srcPages.(Ref); ok {
		second = c.ref(r)
	} else {
		second = u.add(c.value(srcPages))
	}

	// What the form of other brings along.
	oform := other.acroForm()
	var fields []Ref
	for _, f := range other.array(oform["Fields"]) {
		switch v := f.(type) {
		case Ref:
			fields = append(fields, c.ref(v))
		case Dict:
			fields = append(fields, u.add(c.value(v)))
		default:
			fields = append(fields, Ref{}) // keeps fields aligned with the originals
		}
	}
	fonts := map[Name]Object{}
	for name, f := range other.dict(other.dict(oform["DR"])["Font"]) {
		fonts[name] = c.value(f)
	}
	c.run()

	parent, ok := u.objs[second.Num].(Dict)
	if !ok {
		return nil, errors.New("pdf: the PDF to add has a broken page tree")
	}
	parent["Parent"] = root
	parent["TinyName"] = encodeText(otherName)
	delete(parent, "TinyParts") // a merged file added to another is one part
	cat := u.edit(widget{rootRef, catalog, true})
	if appending {
		kids := append(Array{}, d.array(tree["Kids"])...)
		rd := u.edit(widget{treeRef, tree, true})
		rd["Kids"], rd["Count"] = append(kids, second), d.PageCount()+added
	} else {
		u.objs[root.Num] = Dict{
			"Type":      Name("Pages"),
			"Kids":      Array{first, second},
			"Count":     d.PageCount() + added,
			"TinyParts": true,
		}
		cat["Pages"] = root
	}

	if len(fields) > 0 {
		d.mergeForm(u, cat, other, fields, fonts)
	}
	return u.bytes()
}

// mergeForm adds the copied top-level fields of other to the form of d.
func (d *Doc) mergeForm(u *update, cat Dict, other *Doc, fields []Ref, fonts map[Name]Object) {
	oform := other.acroForm()
	oda, _ := other.Resolve(oform["DA"]).(String)

	// A reference above the limit can't be read, and what is written there is lost.
	if r, ok := cat["AcroForm"].(Ref); ok && r.Num > maxObjectNum {
		delete(cat, "AcroForm")
	}

	var form Dict
	switch v := cat["AcroForm"].(type) {
	case Ref:
		form = u.edit(widget{v, d.dict(v), true})
	case Dict:
		form = v.clone()
		cat["AcroForm"] = form
	default:
		form = Dict{}
		if oda != nil {
			form["DA"] = oda
		}
		cat["AcroForm"] = form
	}

	taken := map[string]bool{}
	list := append(Array{}, d.array(form["Fields"])...)
	for _, f := range list {
		if t, ok := d.Resolve(d.dict(f)["T"]).(String); ok {
			taken[decodeText(t)] = true
		}
	}
	for i, f := range other.array(oform["Fields"]) {
		ref := fields[i]
		fd, ok := u.objs[ref.Num].(Dict)
		if !ok || ref.Num == 0 {
			continue
		}
		if t, ok := other.Resolve(other.dict(f)["T"]).(String); ok {
			name := decodeText(t)
			for n := 2; taken[name]; n++ {
				name = fmt.Sprintf("%s (%d)", decodeText(t), n)
			}
			taken[name] = true
			if name != decodeText(t) {
				fd["T"] = encodeText(name)
			}
		}
		if _, has := fd["DA"]; !has && oda != nil { // it was inherited from the form of other
			fd["DA"] = oda
		}
		list = append(list, ref)
	}
	form["Fields"] = list

	if len(fonts) > 0 {
		dr := d.dict(form["DR"]).clone()
		fontDict := d.dict(dr["Font"]).clone()
		for name, f := range fonts {
			if _, exists := fontDict[name]; !exists {
				fontDict[name] = f
			}
		}
		dr["Font"] = fontDict
		form["DR"] = dr
	}
	if on, _ := other.Resolve(oform["NeedAppearances"]).(bool); on {
		form["NeedAppearances"] = true
	}
	delete(form, "XFA") // viewers that prefer XFA would hide the merged fields
}

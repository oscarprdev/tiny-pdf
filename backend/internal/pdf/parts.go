package pdf

import (
	"errors"
	"fmt"
)

// Part is one PDF of a merged document. Merge hangs each PDF's page tree
// from the page tree root, which is marked /TinyParts; every child of that
// root is a part, named by its /TinyName. A document that was never merged
// is a single part without a name.
type Part struct {
	Index int    `json:"index"` // position among the children of the root
	Name  string `json:"name"`
	Start int    `json:"start"` // index of its first page
	Pages int    `json:"pages"`
}

// partsRoot returns the page tree root when it was made by Merge.
func (d *Doc) partsRoot() (Ref, Dict, bool) {
	pages := d.dict(d.trailer["Root"])["Pages"]
	ref, isRef := pages.(Ref)
	node := d.dict(pages)
	return ref, node, isRef && node != nil && node["TinyParts"] == true
}

// Parts lists the PDFs the document is made of, in page order.
func (d *Doc) Parts() []Part {
	pages := d.pages()
	_, node, merged := d.partsRoot()
	if !merged {
		return []Part{{Pages: len(pages)}}
	}
	start, count := map[int]int{}, map[int]int{}
	for i, pg := range pages {
		if count[pg.part] == 0 {
			start[pg.part] = i
		}
		count[pg.part]++
	}
	out := []Part{}
	for i, k := range d.array(node["Kids"]) {
		if count[i] == 0 {
			continue
		}
		name := ""
		if t, ok := d.Resolve(d.dict(k)["TinyName"]).(String); ok {
			name = decodeText(t)
		}
		out = append(out, Part{Index: i, Name: name, Start: start[i], Pages: count[i]})
	}
	return out
}

// MovePart moves the part at index from so it ends up at index to. The
// result is an incremental update that only changes the order of the
// page tree root.
func (d *Doc) MovePart(from, to int) ([]byte, error) {
	ref, node, merged := d.partsRoot()
	kids := d.array(node["Kids"])
	if !merged || from < 0 || from >= len(kids) || to < 0 || to >= len(kids) {
		return nil, errors.New("pdf: there is no such PDF to move")
	}
	if from == to {
		return d.data, nil
	}
	rest := append(Array{}, kids[:from]...)
	rest = append(rest, kids[from+1:]...)
	order := append(Array{}, rest[:to]...)
	order = append(order, kids[from])
	order = append(order, rest[to:]...)
	u := d.newUpdate()
	u.edit(widget{ref, node, true})["Kids"] = order
	return u.bytes(), nil
}

// SplitPart turns one PDF of the document into one part per page, so its
// pages can be moved and removed one by one. A document that was never
// merged is a single part, and becomes a merged one. name labels the pages
// of a PDF that has no name of its own: "name · page 1", "name · page 2"...
// Pages keep what they inherited from their page tree (size, resources,
// rotation), since they no longer hang from it.
func (d *Doc) SplitPart(index int, name string) ([]byte, error) {
	rootRef, ok := d.trailer["Root"].(Ref)
	catalog := d.dict(rootRef)
	if !ok || catalog == nil {
		return nil, errors.New("pdf: the document has no pages")
	}
	var leaves []page
	for _, pg := range d.pages() {
		if pg.part == index {
			leaves = append(leaves, pg)
		}
	}
	if len(leaves) < 2 {
		return nil, errors.New("pdf: there is no PDF with several pages to split")
	}
	for _, pg := range leaves {
		if pg.ref.Num == 0 {
			return nil, errors.New("pdf: the pages of this PDF cannot be split")
		}
	}

	treeRef, tree, merged := d.partsRoot()
	kids := d.array(tree["Kids"])
	base := name
	if merged {
		if t, ok := d.Resolve(d.dict(kids[index])["TinyName"]).(String); ok && len(t) > 0 {
			base = decodeText(t)
		}
	}
	if base == "" {
		base = "PDF"
	}

	u := d.newUpdate()
	root := treeRef
	if !merged {
		root = u.add(nil)
	}
	var order Array
	if merged {
		order = append(order, kids[:index]...)
	}
	for i, pg := range leaves {
		pd := u.edit(widget{pg.ref, pg.dict, true})
		for k, v := range pg.inh {
			if _, has := pd[k]; !has {
				pd[k] = v
			}
		}
		pd["Parent"] = root
		pd["TinyName"] = encodeText(fmt.Sprintf("%s · page %d", base, i+1))
		order = append(order, pg.ref)
	}
	if merged {
		order = append(order, kids[index+1:]...)
		u.edit(widget{treeRef, tree, true})["Kids"] = order
	} else {
		u.objs[root.Num] = Dict{"Type": Name("Pages"), "Kids": order, "Count": len(leaves), "TinyParts": true}
		u.edit(widget{rootRef, catalog, true})["Pages"] = root
	}
	return u.bytes(), nil
}

// RemovePart takes one PDF out of a merged document, together with the
// form fields on its pages, and returns the document as a fresh file: what
// was removed is not carried along any more. The bookmarks and named
// destinations of the document go with it, since they may point at the
// removed pages.
func (d *Doc) RemovePart(index int) ([]byte, error) {
	ref, node, merged := d.partsRoot()
	kids := d.array(node["Kids"])
	if !merged || index < 0 || index >= len(kids) {
		return nil, errors.New("pdf: there is no such PDF to remove")
	}
	if len(d.Parts()) < 2 {
		return nil, errors.New("pdf: the last PDF of a document cannot be removed")
	}

	// Which annotations (and so which fields) live on the removed pages.
	gone, kept, removedPages := map[int]bool{}, map[int]bool{}, 0
	for _, pg := range d.pages() {
		set := kept
		if pg.part == index {
			set, removedPages = gone, removedPages+1
		}
		for _, a := range d.array(pg.dict["Annots"]) {
			if r, ok := a.(Ref); ok {
				set[r.Num] = true
			}
		}
	}

	u := d.newUpdate()
	rest := append(Array{}, kids[:index]...)
	rd := u.edit(widget{ref, node, true})
	rd["Kids"], rd["Count"] = append(rest, kids[index+1:]...), d.PageCount()-removedPages

	rootRef, _ := d.trailer["Root"].(Ref)
	cat := u.edit(widget{rootRef, d.dict(rootRef), true})
	for _, k := range []Name{"Outlines", "Names", "Dests", "OpenAction"} {
		delete(cat, k)
	}
	d.pruneForm(u, cat, gone, kept)

	out, err := Open(u.bytes())
	if err != nil {
		return nil, err
	}
	return out.Rewrite(), nil
}

// pruneForm drops from the AcroForm the fields whose widgets were all on
// removed pages. gone and kept hold the object numbers of the annotations on
// the removed and on the remaining pages; cat is the catalog being edited.
func (d *Doc) pruneForm(u *update, cat Dict, gone, kept map[int]bool) {
	fields := d.array(d.acroForm()["Fields"])
	keep := make(Array, 0, len(fields))
	for _, f := range fields {
		if r, ok := f.(Ref); ok {
			tree := map[int]bool{}
			d.subtree(r, tree, 0)
			if touches(tree, gone) && !touches(tree, kept) {
				continue // all of its widgets were on the removed pages
			}
		}
		keep = append(keep, f)
	}
	if len(keep) != len(fields) {
		switch v := cat["AcroForm"].(type) {
		case Ref:
			u.edit(widget{v, d.dict(v), true})["Fields"] = keep
		case Dict:
			form := v.clone()
			form["Fields"] = keep
			cat["AcroForm"] = form
		}
	}
}

// subtree collects the object numbers of a field and its kids.
func (d *Doc) subtree(o Object, out map[int]bool, depth int) {
	r, ok := o.(Ref)
	if !ok || depth > 32 || out[r.Num] {
		return
	}
	out[r.Num] = true
	for _, k := range d.array(d.dict(r)["Kids"]) {
		d.subtree(k, out, depth+1)
	}
}

func touches(a, b map[int]bool) bool {
	for n := range a {
		if b[n] {
			return true
		}
	}
	return false
}

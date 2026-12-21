package pdf

import (
	"errors"
	"fmt"
)

// ExtractPages makes a new PDF of some pages of the document, in the order
// given (0-based indexes, each at most once). The document is only read.
// Like RemovePart, the result is a fresh file: the pages left out are not
// carried along, and neither are the bookmarks and named destinations, which
// may point at them. Form fields keep working when a widget of theirs is on a
// page taken; a field whose widgets were all left behind goes. A link on a
// taken page that jumps to somewhere inside the document loses its target,
// since the target is gone (links to the web stay).
func (d *Doc) ExtractPages(indexes []int) ([]byte, error) {
	rootRef, ok := d.trailer["Root"].(Ref)
	catalog := d.dict(rootRef)
	if !ok || catalog == nil {
		return nil, errors.New("pdf: the document has no pages")
	}
	if len(indexes) == 0 {
		return nil, errors.New("pdf: there are no pages to take")
	}
	all := d.pages()
	taken := map[int]bool{}
	for _, i := range indexes {
		switch {
		case i < 0 || i >= len(all):
			return nil, fmt.Errorf("pdf: there is no page %d", i+1)
		case taken[i]:
			return nil, fmt.Errorf("pdf: page %d was asked for twice", i+1)
		case all[i].ref.Num == 0:
			return nil, errors.New("pdf: the pages of this PDF cannot be taken apart")
		}
		taken[i] = true
	}

	// Which annotations (and so which fields) live on the pages left out.
	gone, kept := map[int]bool{}, map[int]bool{}
	for i, pg := range all {
		set := gone
		if taken[i] {
			set = kept
		}
		for _, a := range d.array(pg.dict["Annots"]) {
			if r, ok := a.(Ref); ok {
				set[r.Num] = true
			}
		}
	}

	u := d.newUpdate()
	root := u.add(nil)
	kids := make(Array, 0, len(indexes))
	for _, i := range indexes {
		pg := all[i]
		pd := u.edit(widget{pg.ref, pg.dict, true})
		for k, v := range pg.inh { // the new tree has nothing to inherit from
			if _, has := pd[k]; !has {
				pd[k] = v
			}
		}
		pd["Parent"] = root
		delete(pd, "TinyName")
		kids = append(kids, pg.ref)
		for _, a := range d.array(pg.dict["Annots"]) {
			d.dropInnerLink(u, a)
		}
	}
	u.objs[root.Num] = Dict{"Type": Name("Pages"), "Kids": kids, "Count": len(kids)}

	cat := u.edit(widget{rootRef, catalog, true})
	cat["Pages"] = root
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

// dropInnerLink takes the target off a link annotation that does anything
// but open an address, so it cannot keep a page that was left out alive.
func (d *Doc) dropInnerLink(u *update, a Object) {
	ref, ok := a.(Ref)
	ad := d.dict(a)
	if !ok || ad == nil || d.name(ad["Subtype"]) != "Link" {
		return
	}
	_, hasDest := ad["Dest"]
	action := d.dict(ad["A"])
	if hasDest || (action != nil && d.name(action["S"]) != "URI") {
		link := u.edit(widget{ref, ad, true})
		delete(link, "Dest")
		delete(link, "A")
	}
}

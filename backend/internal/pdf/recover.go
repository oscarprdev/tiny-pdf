package pdf

import (
	"maps"
)

// recoverMissing brings back what a file saved with an incomplete table no
// longer lists. Earlier versions of the app, and signing with pdfsig, added to
// a file whose table could not be used a table of the changes alone. What was
// there before is still in the file.
//
// Only objects that no table lists are added, so everything a later save wrote
// or took out stays as it is.
func (d *Doc) recoverMissing() {
	base := d.baseBefore()
	if base == nil {
		return
	}
	found := base.unlisted(d)
	if len(found) == 0 {
		return
	}
	maps.Copy(d.xref, found)
	d.cache, d.stms, d.stmBytes = map[int]Object{}, map[int]*objStm{}, 0
	d.rebuilt = true // there is no table of all its objects to point back to
}

// baseBefore is the file as it was before the save that left its table
// incomplete, rebuilt by scanning. It is nil when the tables of d are not in
// that state.
func (d *Doc) baseBefore() *Doc {
	// A complete chain ends in a stream or in a table that starts at object 0.
	if !d.dangling {
		p := &parser{b: d.data, pos: d.lastTable}
		p.skipWS()
		if !p.hasPrefix("xref") {
			return nil
		}
		p.pos += len("xref")
		if first, err := p.int(); err != nil || first == 0 {
			return nil
		}
	}
	last := &Doc{data: d.data}
	last.reset()
	trailer, _, err := last.readXref(d.lastTable)
	if err != nil {
		return nil
	}
	// The save wrote its objects right after the file it was given.
	start := d.lastTable
	for _, e := range last.xref {
		if e.typ == 1 {
			start = min(start, e.off)
		}
	}
	if start <= 0 || start >= d.lastTable {
		return nil
	}
	base := &Doc{data: d.data[:start]}
	base.reset()
	// The mark of such a save: the file before it has a position that leads to
	// no table, and the save pointed back to that same position.
	prev, _ := trailer["Prev"].(int) // 0 when there is none, as startxref is
	if base.loadXref() == nil || base.startxref != prev {
		return nil
	}
	base.reset()
	if base.reconstruct() != nil {
		return nil
	}
	return base
}

// unlisted is what base has under numbers that no table of d lists.
func (base *Doc) unlisted(d *Doc) map[int]xrefEntry {
	listed := func(num int) bool {
		_, ok := d.xref[num]
		return ok
	}
	found := map[int]xrefEntry{}
	for num, e := range base.xref {
		if listed(num) || e.typ == 2 && listed(e.stm) {
			continue
		}
		found[num] = e
	}
	return found
}

package pdf

import (
	"cmp"
	"maps"
	"slices"
)

// recoverMissing brings back what a file saved with an incomplete table no
// longer lists. Earlier versions of the app, and signing with pdfsig, added to
// a file whose table could not be used a table of the changes alone. What was
// there before is still in the file.
//
// Only objects that no table lists are added, so everything a later save wrote
// or took out stays as it is. When it is not clear which version of an object
// is the newest, nothing is added.
func (d *Doc) recoverMissing() {
	base := d.baseBefore()
	if base == nil || !base.versionsClear(d) {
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

// versionsClear tells whether it is certain which version of every object of
// base is the newest: no object stream may come after the version the scan
// picked of an object it holds.
func (base *Doc) versionsClear(d *Doc) bool {
	// Only another program lists object 0 in such a save, and it may have
	// written it from an older version than the scan picks.
	_, others := d.xref[0]
	for stm, os := range base.stms {
		if os == nil {
			return false
		}
		for _, num := range os.nums {
			e, ok := base.xref[num]
			if !ok || e.typ == 2 && e.stm == stm {
				continue
			}
			at := e.off
			if e.typ == 2 {
				at = base.xref[e.stm].off
			}
			if others || base.xref[stm].off > at {
				return false
			}
		}
	}
	return true
}

// unlisted is what base has under numbers that no table of d lists. What is
// written inside the data of a stream, such as an attached PDF, is not part of
// this document.
func (base *Doc) unlisted(d *Doc) map[int]xrefEntry {
	var inFile []int
	for num, e := range base.xref {
		if e.typ == 1 {
			inFile = append(inFile, num)
		}
	}
	slices.SortFunc(inFile, func(a, b int) int { return cmp.Compare(base.xref[a].off, base.xref[b].off) })
	inside := map[int]bool{}
	end := 0 // of the data of the last stream
	for _, num := range inFile {
		if base.xref[num].off < end {
			inside[num] = true
			continue
		}
		if s, ok := base.object(num).(*Stream); ok {
			// Data is a piece of base.data, so their capacities say where.
			end = cap(base.data) - cap(s.Data) + len(s.Data)
		}
	}
	listed := func(num int) bool {
		_, ok := d.xref[num]
		return ok
	}
	found := map[int]xrefEntry{}
	for num, e := range base.xref {
		if listed(num) || inside[num] || e.typ == 2 && (listed(e.stm) || inside[e.stm]) {
			continue
		}
		found[num] = e
	}
	return found
}

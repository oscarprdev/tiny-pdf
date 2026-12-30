package pdf

import (
	"bytes"
	"fmt"
	"sort"
)

// Updates counts the sections a file has (1 + incremental updates).
func Updates(data []byte) int { return bytes.Count(data, []byte("%%EOF")) }

// reachable lists the objects the document can get to from its catalog
// and info dictionary. Anything else (pages that were removed, appearance
// streams that were replaced) is garbage.
func (d *Doc) reachable() map[int]bool { return d.reachableWith(nil) }

// reachableWith is reachable with the objects in changed in place of those of
// the document.
func (d *Doc) reachableWith(changed map[int]Object) map[int]bool {
	seen := map[int]bool{}
	var queue []int // found, not looked into yet: a chain of references can be any length
	var walk func(o Object)
	walk = func(o Object) {
		switch v := o.(type) {
		case Ref:
			if !seen[v.Num] {
				seen[v.Num] = true
				queue = append(queue, v.Num)
			}
		case Array:
			for _, e := range v {
				walk(e)
			}
		case Dict:
			for _, e := range v {
				walk(e)
			}
		case *Stream:
			walk(v.Dict)
		}
	}
	walk(d.trailer["Root"])
	walk(d.trailer["Info"])
	for len(queue) > 0 {
		n := queue[len(queue)-1]
		queue = queue[:len(queue)-1]
		if o, ok := changed[n]; ok {
			walk(o)
		} else {
			walk(d.object(n))
		}
	}
	return seen
}

// Rewrite returns the document as a fresh file holding only the current
// version of each object that is still in use, dropping the history
// incremental updates keep and whatever is no longer reachable.
func (d *Doc) Rewrite() []byte {
	out, _ := d.rewrite(nil, 0)
	return out
}

// rewrite is Rewrite with the objects in changed added or put in place of those
// of the document. A file that passes limit bytes, unless it is 0, is given up.
func (d *Doc) rewrite(changed map[int]Object, limit int) ([]byte, error) {
	var b bytes.Buffer
	over := func() bool { return limit > 0 && b.Len() > limit }
	b.WriteString("%PDF-1.7\n%\xe2\xe3\xcf\xd3\n")
	live := d.reachableWith(changed)
	nums := make([]int, 0, len(d.xref)+len(changed))
	for n, e := range d.xref {
		if _, ok := changed[n]; !ok && e.typ != 0 && n > 0 && live[n] {
			nums = append(nums, n)
		}
	}
	for n := range changed {
		if live[n] {
			nums = append(nums, n)
		}
	}
	sort.Ints(nums)
	type entry struct{ off, gen int }
	written := map[int]entry{}
	size := 1
	for _, n := range nums {
		o, ok := changed[n]
		if !ok {
			o = d.object(n)
		}
		if o == nil {
			continue
		}
		if s, ok := o.(*Stream); ok {
			if t := d.name(s.Dict["Type"]); t == "XRef" || t == "ObjStm" {
				continue
			}
		}
		gen := 0
		if d.xref[n].typ == 1 {
			gen = d.xref[n].gen
		}
		written[n] = entry{b.Len(), gen}
		fmt.Fprintf(&b, "%d %d obj\n", n, gen)
		writeObject(&b, o)
		b.WriteString("\nendobj\n")
		size = n + 1
		if over() {
			return nil, ErrMarkedTooLarge
		}
	}
	xref := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f\r\n", size)
	for n := 1; n < size && !over(); n++ {
		if e, ok := written[n]; ok {
			fmt.Fprintf(&b, "%010d %05d n\r\n", e.off, e.gen)
		} else {
			b.WriteString("0000000000 00001 f\r\n")
		}
	}
	trailer := Dict{"Size": size, "Root": d.trailer["Root"]}
	for _, k := range []Name{"Info", "ID"} {
		if v, ok := d.trailer[k]; ok {
			trailer[k] = v
		}
	}
	b.WriteString("trailer\n")
	writeObject(&b, trailer)
	fmt.Fprintf(&b, "\nstartxref\n%d\n%%%%EOF\n", xref)
	if over() {
		return nil, ErrMarkedTooLarge
	}
	return b.Bytes(), nil
}

package pdf

import (
	"bytes"
	"fmt"
	"sort"
)

// Updates counts the sections a file has (1 + incremental updates).
func Updates(data []byte) int { return bytes.Count(data, []byte("%%EOF")) }

// Rewrite returns the document as a fresh file holding only the current
// version of each object, dropping the history incremental updates keep.
func (d *Doc) Rewrite() []byte {
	var b bytes.Buffer
	b.WriteString("%PDF-1.7\n%\xe2\xe3\xcf\xd3\n")
	nums := make([]int, 0, len(d.xref))
	for n, e := range d.xref {
		if e.typ != 0 && n > 0 {
			nums = append(nums, n)
		}
	}
	sort.Ints(nums)
	type entry struct{ off, gen int }
	written := map[int]entry{}
	size := 1
	for _, n := range nums {
		o := d.object(n)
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
	}
	xref := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f\r\n", size)
	for n := 1; n < size; n++ {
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
	return b.Bytes()
}

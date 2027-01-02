package pdf

import (
	"encoding/binary"
	"fmt"
	"strings"
	"testing"
)

// Every entry of a cross-reference stream has to take some of its bytes.
func TestXrefStreamNeedsFieldWidths(t *testing.T) {
	d := &Doc{data: []byte("1 0 obj <</Type/XRef/W[0 0 0]/Index[0 1000]/Length 1>>\nstream\nx\nendstream\nendobj\n")}
	d.reset()
	if _, _, err := d.readXref(0); err == nil {
		t.Error("readXref accepted the stream")
	}
	if len(d.xref) != 0 {
		t.Errorf("readXref recorded %d entries, want none", len(d.xref))
	}
}

// A file says how many entries its xref table has. Neither case may be taken
// at its word. The counts stay small so a regression fails instead of hanging.
func TestXrefTableDoesNotTrustItsCount(t *testing.T) {
	for name, table := range map[string]string{
		"entry that does not advance": "xref\n0 3\n(\nstartxref\n9\n%%EOF\n",
		"count past the end":          "xref\n0 100000\n0000000000 65535 f \n0000000009 00000 n \n",
	} {
		t.Run(name, func(t *testing.T) {
			d := &Doc{data: []byte(table)}
			d.reset()
			if _, _, err := d.readXref(0); err == nil {
				t.Error("readXref accepted the table")
			}
			if len(d.xref) != 0 {
				t.Errorf("readXref recorded %d entries, want none", len(d.xref))
			}
		})
	}
}

const (
	catalogObj = "<</Type/Catalog/Pages 2 0 R>>"
	pagesObj   = "<</Type/Pages/Kids[3 0 R]/Count 1>>"
	pageObj    = "<</Type/Page/Parent 2 0 R>>"
)

// numberedObjects writes objs as objects 1, 2, ... and returns where each one starts.
func numberedObjects(objs ...string) (string, []int) {
	var b strings.Builder
	b.WriteString("%PDF-1.7\n")
	offs := make([]int, len(objs))
	for i, o := range objs {
		offs[i] = b.Len()
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	return b.String(), offs
}

func TestOpenWithUnusableTablePositions(t *testing.T) {
	for _, tt := range []struct {
		name  string
		obj   int // the object whose table entry is replaced
		pages int
	}{
		{"catalog is found by scanning", 1, 1},
		{"page tree reads as missing", 2, 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			body, offs := numberedObjects(catalogObj, pagesObj, pageObj)
			src := body + "xref\n0 4\n0000000000 65535 f \n"
			for i, off := range offs {
				if i+1 == tt.obj {
					off = -1
				}
				src += fmt.Sprintf("%010d 00000 n \n", off)
			}
			src += fmt.Sprintf("trailer\n<</Size 4/Root 1 0 R>>\nstartxref\n%d\n%%%%EOF\n", len(body))
			if got := len(openSource(t, src).pages()); got != tt.pages {
				t.Errorf("pages = %d, want %d", got, tt.pages)
			}
		})
	}
}

func TestReadObjectWithUnusablePosition(t *testing.T) {
	objStm := func(first, off string) string {
		data := "5 " + off + " null"
		return fmt.Sprintf("<</Type/ObjStm/N 1/First %s/Length %d>>\nstream\n%s\nendstream", first, len(data), data)
	}
	const huge = "9223372036854775807"
	for _, tt := range []struct {
		name     string
		fourth   string // object 4
		inStream bool   // object 5 is listed as stored in object 4
		offset   uint64 // otherwise, its offset
		want     string // the data of object 4, when it is a plain stream
	}{
		{name: "table stream entry", fourth: "null", offset: 1<<64 - 1},
		{name: "stream length", fourth: "<</Length " + huge + ">>\nstream\nabc\nendstream", want: "abc"},
		{name: "object stream start", fourth: objStm("-1", "0"), inStream: true},
		{name: "object stream entry", fourth: objStm("0", "-9"), inStream: true},
		{name: "object stream start and entry together", fourth: objStm(huge, "9"), inStream: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			body, offs := numberedObjects(catalogObj, pagesObj, pageObj, tt.fourth)
			entry := func(typ byte, v uint64) string {
				return string(append(binary.BigEndian.AppendUint64([]byte{typ}, v), 0))
			}
			rows := entry(0, 0)
			for _, off := range offs {
				rows += entry(1, uint64(off))
			}
			if tt.inStream {
				rows += entry(2, 4)
			} else {
				rows += entry(1, tt.offset)
			}
			src := fmt.Sprintf("%s6 0 obj\n<</Type/XRef/Size 6/W[1 8 1]/Root 1 0 R/Length %d>>\nstream\n%s\nendstream\nendobj\nstartxref\n%d\n%%%%EOF\n",
				body, len(rows), rows, len(body))

			d := openSource(t, src)
			if got := len(d.pages()); got != 1 {
				t.Errorf("pages = %d, want 1", got)
			}
			if o := d.object(5); o != nil {
				t.Errorf("object 5 = %v, want nil", o)
			}
			if tt.want != "" {
				s, ok := d.object(4).(*Stream)
				if !ok || string(s.Data) != tt.want {
					t.Errorf("object 4 = %v, want a stream holding %q", d.object(4), tt.want)
				}
			}
		})
	}
}

// A document rebuilt by scanning still lists what its object streams name.
func TestRebuiltDocumentListsUnreadObjects(t *testing.T) {
	for _, tt := range []struct{ name, off string }{
		{"entry before the stream", "-9"},
		{"entry after the stream", "9000"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			data := "5 " + tt.off + " null"
			stm := fmt.Sprintf("<</Type/ObjStm/N 1/First 0/Length %d>>\nstream\n%s\nendstream", len(data), data)
			body, _ := numberedObjects(catalogObj, pagesObj, pageObj, stm)
			if !openSource(t, body).unreadable(5) {
				t.Error("object 5 is not reported as unreadable")
			}
		})
	}
}

package pdf

import (
	"bytes"
	"encoding/hex"
	"slices"
)

// What the file says about its own signatures. None of it says that a signature
// is good: that takes the cryptography, which pdfsig does. This is what its
// answer is checked against.

// Signature is a signature field.
type Signature struct {
	Signed    bool // it has a signature
	SubFilter string
	// Ranges is the ByteRange: the two pieces of the file the signature is over,
	// each as where it starts and how long it is.
	Ranges [4]int
	// Sane says the ranges leave out the signature itself and nothing else, from
	// the first byte of the file. Without it they prove nothing.
	Sane  bool
	Whole bool // Sane, and nothing has been added to the file since
}

// maxFieldNodes is how many nodes of the field tree are walked.
const maxFieldNodes = 1 << 16

// signatureSearch is where the fields are collected. Readers look for them in
// the form and among the widgets of the pages, so both are.
type signatureSearch struct {
	d       *Doc
	found   []Signature
	counted map[Ref]bool // fields already in found
	walked  map[Ref]bool
	left    int // nodes that may still be walked
}

// Signatures lists the signature fields, those of the form first.
func (d *Doc) Signatures() []Signature {
	s := &signatureSearch{d: d, counted: map[Ref]bool{}, walked: map[Ref]bool{}, left: maxFieldNodes}
	for _, f := range d.array(d.acroForm()["Fields"]) {
		s.walk(f, "", nil, 0)
	}
	for _, pg := range d.pages() {
		for _, a := range d.array(pg.dict["Annots"]) {
			s.widget(a)
		}
	}
	return s.found
}

// walk goes down the field tree, handing each field the type and the value it
// inherits. Kids with a name are fields, the others are widgets of this one.
func (s *signatureSearch) walk(o Object, ft Name, v Object, depth int) {
	dict := s.d.dict(o)
	if s.left--; dict == nil || depth > 32 || s.left < 0 {
		return
	}
	if ref, ok := o.(Ref); ok {
		if s.walked[ref] {
			return
		}
		s.walked[ref] = true
	}
	if t, ok := dict["FT"]; ok {
		ft = s.d.name(t)
	}
	if value, ok := dict["V"]; ok {
		v = value
	}
	group := false
	for _, k := range s.d.array(dict["Kids"]) {
		if s.d.dict(k)["T"] != nil {
			group = true
			s.walk(k, ft, v, depth+1)
		}
	}
	if !group {
		s.add(o, ft, v)
	}
}

// widget finds the field a widget on a page belongs to, and what it inherits.
func (s *signatureSearch) widget(o Object) {
	dict := s.d.dict(o)
	if s.d.name(dict["Subtype"]) != "Widget" {
		return
	}
	// A widget without a name is one of the widgets of its parent.
	if parent := dict["Parent"]; dict["T"] == nil && s.d.dict(parent) != nil {
		o, dict = parent, s.d.dict(parent)
	}
	var ft Name
	var v Object
	for i := 0; dict != nil && i < 32; i++ {
		if ft == "" {
			ft = s.d.name(dict["FT"])
		}
		if v == nil {
			v = dict["V"]
		}
		dict = s.d.dict(dict["Parent"])
	}
	s.add(o, ft, v)
}

func (s *signatureSearch) add(o Object, ft Name, v Object) {
	if ft != "Sig" || len(s.found) >= maxFieldNodes {
		return
	}
	if ref, ok := o.(Ref); ok {
		if s.counted[ref] {
			return
		}
		s.counted[ref] = true
	}
	s.found = append(s.found, s.d.signature(v))
}

func (d *Doc) signature(v Object) Signature {
	dict := d.dict(v)
	if dict == nil {
		return Signature{}
	}
	sig := Signature{Signed: true, SubFilter: string(d.name(dict["SubFilter"]))}
	ranges := d.array(dict["ByteRange"])
	if len(ranges) != 4 {
		return sig
	}
	var r [4]int
	for i, o := range ranges {
		n, ok := d.Resolve(o).(int)
		if !ok || n < 0 || n > len(d.data) {
			return sig
		}
		r[i] = n
	}
	sig.Ranges = r
	contents, ok := d.Resolve(dict["Contents"]).(String)
	// Compared this way round, nothing can overflow.
	if !ok || r[0] != 0 || r[2] < r[1]+2 || r[3] > len(d.data)-r[2] || !isHexOf(d.data[r[1]:r[2]], contents) {
		return sig
	}
	sig.Sane, sig.Whole = true, r[2]+r[3] == len(d.data)
	return sig
}

// isHexOf tells whether gap is “<…>” with exactly the bytes of want in it.
func isHexOf(gap []byte, want []byte) bool {
	if len(gap) != 2*len(want)+2 || gap[0] != '<' || gap[len(gap)-1] != '>' {
		return false
	}
	got := make([]byte, len(want))
	_, err := hex.Decode(got, gap[1:len(gap)-1])
	return err == nil && bytes.Equal(got, want)
}

// LineBreakInNames tells whether something in the file has a name that would
// break output read line by line. pdfsig prints the names of fields, and UTF-16
// ones as their bytes, so it is the bytes that count.
func (d *Doc) LineBreakInNames() bool {
	var breaks func(o Object) bool
	breaks = func(o Object) bool {
		switch v := o.(type) {
		case Dict:
			if t, ok := d.Resolve(v["T"]).(String); ok && bytes.ContainsAny(t, "\r\n") {
				return true
			}
			for _, e := range v {
				if breaks(e) {
					return true
				}
			}
		case Array:
			return slices.ContainsFunc(v, breaks)
		case *Stream:
			return breaks(v.Dict)
		}
		return false // a reference is one of the objects looked at anyway
	}
	for n := range d.reachable() {
		if breaks(d.object(n)) {
			return true
		}
	}
	return false
}

// NoChangesAllowed tells whether the document was certified so that nothing may
// be added to it (DocMDP with P 1; without P it is 2, which allows signing).
func (d *Doc) NoChangesAllowed() bool {
	certification := d.dict(d.dict(d.dict(d.trailer["Root"])["Perms"])["DocMDP"])
	for _, r := range d.array(certification["Reference"]) {
		ref := d.dict(r)
		if p, ok := d.int(d.dict(ref["TransformParams"])["P"]); ok && p == 1 && d.name(ref["TransformMethod"]) == "DocMDP" {
			return true
		}
	}
	return false
}

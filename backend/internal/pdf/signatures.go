package pdf

import (
	"bytes"
	"slices"
	"strings"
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
	// lineFeed says the field, or one above it, has a name with a line feed.
	// pdfsig prints it, so what it says can't be read line by line.
	lineFeed bool
}

// maxFieldNodes is how many fields, widgets and parents are looked at. A file
// can list the same ones over and over, so every one of them counts.
const maxFieldNodes = 1 << 19

// SignatureFields is the signature fields of a document.
type SignatureFields struct {
	Fields []Signature // those of the form first
	// Complete says these are all of them. When it is false there may be more, so
	// nothing can be concluded from those that are not listed.
	Complete bool
}

// Signed is how many of the fields have a signature.
func (f SignatureFields) Signed() int {
	n := 0
	for _, s := range f.Fields {
		if s.Signed {
			n++
		}
	}
	return n
}

// signatureSearch is where the fields are collected. Readers look for them in
// the form and among the widgets of the pages, so both are.
type signatureSearch struct {
	d        *Doc
	found    []Signature
	signed   int
	limit    int          // of signed fields
	counted  map[Ref]bool // fields already in found
	walked   map[Ref]bool
	left     int  // what may still be looked at
	cut      bool // something was left out
	compared map[comparison]bool
	// Names already looked at.
	lineFeeds map[*byte]bool
}

// comparison is a signature held against a piece of the file.
type comparison struct {
	contents     *byte
	length, from int
}

// SignatureFields reads the signature fields. It stops once more than limit of
// them are signed.
func (d *Doc) SignatureFields(limit int) SignatureFields {
	s := &signatureSearch{d: d, limit: limit, counted: map[Ref]bool{}, walked: map[Ref]bool{}, left: maxFieldNodes, compared: map[comparison]bool{}, lineFeeds: map[*byte]bool{}}
	for _, f := range d.array(d.acroForm()["Fields"]) {
		if !s.spend() {
			break
		}
		s.walk(f, "", nil, false, 0)
	}
	lists := map[Ref]bool{} // pages may share one list of annotations
	for _, pg := range d.pages() {
		if ref, ok := pg.dict["Annots"].(Ref); ok {
			if lists[ref] {
				continue
			}
			lists[ref] = true
		}
		for _, a := range d.array(pg.dict["Annots"]) {
			if !s.spend() {
				break
			}
			s.widget(a)
		}
	}
	return SignatureFields{Fields: s.found, Complete: !s.cut}
}

func (s *signatureSearch) hasLineFeed(o Object) bool {
	t, ok := s.d.Resolve(o).(String)
	if !ok || len(t) == 0 {
		return false
	}
	found, done := s.lineFeeds[&t[0]]
	if !done {
		found = bytes.IndexByte(t, '\n') >= 0
		s.lineFeeds[&t[0]] = found
	}
	return found
}

// spend takes one from the budget, and tells whether there was one.
func (s *signatureSearch) spend() bool {
	if s.left <= 0 {
		s.cut = true
		return false
	}
	s.left--
	return true
}

// walk goes down the field tree, handing each field the type and the value it
// inherits. Kids with a name are fields, the others are widgets of this one.
func (s *signatureSearch) walk(o Object, ft Name, v Object, lineFeed bool, depth int) {
	dict := s.d.dict(o)
	if dict == nil {
		return
	}
	if ref, ok := o.(Ref); ok {
		if s.walked[ref] {
			return
		}
		s.walked[ref] = true
	}
	if depth > 32 {
		s.cut = true
		return
	}
	if t, ok := dict["FT"]; ok {
		ft = s.d.name(t)
	}
	if value, ok := dict["V"]; ok {
		v = value
	}
	lineFeed = lineFeed || s.hasLineFeed(dict["T"])
	group := false
	for _, k := range s.d.array(dict["Kids"]) {
		if !s.spend() {
			return
		}
		if s.d.dict(k)["T"] != nil {
			group = true
			s.walk(k, ft, v, lineFeed, depth+1)
		}
	}
	if !group {
		s.add(o, ft, v, lineFeed)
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
	if ref, ok := o.(Ref); ok && s.counted[ref] {
		return
	}
	var ft Name
	var v Object
	for i := 0; dict != nil; i++ {
		if i == 32 || !s.spend() {
			s.cut = true
			break
		}
		if ft == "" {
			ft = s.d.name(dict["FT"])
		}
		if v == nil {
			v = dict["V"]
		}
		dict = s.d.dict(dict["Parent"])
	}
	s.add(o, ft, v, false)
}

func (s *signatureSearch) add(o Object, ft Name, v Object, lineFeed bool) {
	if ft != "Sig" || s.signed > s.limit {
		return
	}
	if ref, ok := o.(Ref); ok {
		if s.counted[ref] {
			return
		}
		s.counted[ref] = true
	}
	sig := s.signature(v)
	// The names over it are those of its parents, however it was reached.
	for i, dict := 0, s.d.dict(o); dict != nil && !lineFeed; i, dict = i+1, s.d.dict(dict["Parent"]) {
		if i == 32 || !s.spend() {
			s.cut = true
			break
		}
		lineFeed = s.hasLineFeed(dict["T"])
	}
	sig.lineFeed = lineFeed
	s.found = append(s.found, sig)
	if sig.Signed {
		// One past the limit says it has been passed, and nothing more is read.
		if s.signed++; s.signed > s.limit {
			s.left, s.cut = 0, true
		}
	}
}

func (s *signatureSearch) signature(v Object) Signature {
	d := s.d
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
	if !ok || r[0] != 0 || r[2] < r[1]+2 || r[3] > len(d.data)-r[2] || !s.holds(r[1], r[2], contents) {
		return sig
	}
	sig.Sane, sig.Whole = true, r[2]+r[3] == len(d.data)
	return sig
}

// holds tells whether the file from from to to is “<…>” with exactly the bytes
// of contents. A large one shared by many fields is compared once.
func (s *signatureSearch) holds(from, to int, contents String) bool {
	gap := s.d.data[from:to]
	if len(gap) != 2*len(contents)+2 || gap[0] != '<' || gap[len(gap)-1] != '>' {
		return false
	}
	if len(contents) == 0 {
		return true
	}
	key := comparison{&contents[0], len(contents), from}
	same, done := s.compared[key]
	if !done {
		same = true
		for i := 0; same && i < len(contents); i++ {
			high, ok := unhex(gap[1+2*i])
			low, ok2 := unhex(gap[2+2*i])
			same = ok && ok2 && high<<4|low == contents[i]
		}
		s.compared[key] = same
	}
	return same
}

// NamesBreakLines tells whether a name in the file would get in the way of
// reading what pdfsig prints line by line. It prints the names of the signature
// fields, UTF-16 ones as their bytes, so a line feed in one of those is enough.
// A name anywhere else only matters when it looks like a line pdfsig would
// write, as anything else makes what it prints unreadable. Many characters of
// other scripts have the byte of a line feed in UTF-16. fields are those of d.
func (d *Doc) NamesBreakLines(fields SignatureFields) bool {
	if slices.ContainsFunc(fields.Fields, func(s Signature) bool { return s.lineFeed }) {
		return true
	}
	seen := map[*byte]bool{} // a long name shared by many is read once
	var breaks func(o Object) bool
	breaks = func(o Object) bool {
		switch v := o.(type) {
		case Dict:
			if t, ok := d.Resolve(v["T"]).(String); ok && len(t) > 0 && !seen[&t[0]] {
				seen[&t[0]] = true
				if forgesLine(t) {
					return true
				}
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

// forgesLine tells whether a name has what starts a line of pdfsig: a new line
// with two spaces or the start of a block.
func forgesLine(name String) bool {
	// Without that byte there is no new line, written or read.
	if bytes.IndexByte(name, '\n') < 0 {
		return false
	}
	// Both as it is written and as it reads.
	for _, s := range []string{string(name), decodeText(name)} {
		if strings.Contains(s, "\n  ") || strings.Contains(s, "\nSignature #") {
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

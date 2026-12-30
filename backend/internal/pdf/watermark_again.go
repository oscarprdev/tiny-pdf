package pdf

import (
	"bytes"
	"compress/zlib"
	"io"
	"regexp"
)

// What a page draws once it is marked: its old content, kept in a form, with
// what that left open closed, and then a block for each mark. A block restores
// all it sets, so nothing in one reaches a mark drawn after it. A page is only
// taken as marked when it draws exactly this.
const (
	number    = `-?[0-9]+(?:\.[0-9]+)?`
	markBlock = `q /(TinyWmGS[0-9]*) gs(?: ` + number + `){6} cm ` +
		`(?:/(TinyWmImage[0-9]*) Do` +
		`|` + number + ` g BT /(TinyWmFont[0-9]*) ` + number + ` Tf 0 Tc 0 Tw 100 Tz 0 Ts 0 Tr ` +
		number + ` ` + number + ` Td \((?:[^\\()\r\n]|\\[\\()rn])*\) Tj ET) Q\n`
)

var (
	markedPage = regexp.MustCompile(`\A(q /TinyWmPage Do Q\n((?:EMC\n)*))?(?:` + markBlock + `)+\z`)
	oneMark    = regexp.MustCompile(markBlock)
)

// earlier is what a page marked before draws, and the resources that takes, to
// add a mark to. It is nil for any other page, which gets wrapped.
func (m *watermarker) earlier(pg page) ([]byte, Dict, error) {
	d := m.d
	drawn := marksOf(d, pg.dict["Contents"])
	found := markedPage.FindSubmatchIndex(drawn)
	if found == nil {
		return nil, nil, nil
	}
	states, xobjects, fonts := Dict{}, Dict{}, Dict{}
	keep := func(into Dict, from Object, name []byte) {
		if o, ok := d.dict(from)[Name(name)]; ok {
			into[Name(name)] = o
		}
	}
	if found[2] >= 0 { // the page draws what it had before its first mark
		o := d.dict(pg.resources["XObject"])[markPage]
		form, ok := d.Resolve(o).(*Stream)
		if !ok || d.name(form.Dict["Subtype"]) != "Form" || d.dict(form.Dict["Resources"]) == nil {
			return nil, nil, nil
		}
		ref, _ := o.(Ref)
		open, known := m.opens[ref]
		if !known {
			data, err := d.decode(form)
			if err != nil {
				data = nil // packed some other way, as it was when it was wrapped
			}
			if m.inflated += len(data); m.inflated > maxMarkedContent {
				return nil, nil, ErrTooMuchToMark
			}
			open = openMarks(data)
			m.opens[ref] = open
		}
		if open != bytes.Count(drawn[found[4]:found[5]], []byte("EMC\n")) {
			return nil, nil, nil
		}
		xobjects[markPage] = o
	}
	for _, mark := range oneMark.FindAllSubmatch(drawn, -1) {
		keep(states, pg.resources["ExtGState"], mark[1])
		keep(fonts, pg.resources["Font"], mark[3])
		if len(mark[2]) == 0 {
			continue
		}
		// Anything but a picture could leave something behind.
		o := d.dict(pg.resources["XObject"])[Name(mark[2])]
		if d.name(d.dict(o)["Subtype"]) != "Image" {
			return nil, nil, nil
		}
		xobjects[Name(mark[2])] = o
	}
	res := Dict{"ExtGState": states}
	if len(xobjects) > 0 {
		res["XObject"] = xobjects
	}
	if len(fonts) > 0 {
		res["Font"] = fonts
	}
	return drawn, res, nil
}

// marksOf is the content of a page that could be one this tool wrote: a single
// short stream, plain or deflated. Longer ones are not inflated to find out.
func marksOf(d *Doc, contents Object) []byte {
	if a := d.array(contents); len(a) == 1 {
		contents = a[0]
	}
	s, ok := d.Resolve(contents).(*Stream)
	if !ok || s.Dict["DecodeParms"] != nil || len(s.Data) > maxMarkedTail {
		return nil
	}
	switch s.Dict["Filter"] {
	case nil:
		return s.Data
	case Name("FlateDecode"):
		r, err := zlib.NewReader(bytes.NewReader(s.Data))
		if err != nil {
			return nil
		}
		data, err := io.ReadAll(io.LimitReader(r, maxMarkedTail+1))
		if err != nil || len(data) > maxMarkedTail {
			return nil
		}
		return data
	}
	return nil
}

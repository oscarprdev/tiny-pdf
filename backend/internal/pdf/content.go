package pdf

import (
	"bytes"
	"compress/zlib"
	"errors"
	"strings"
)

// op is one content stream operation: operands followed by an operator.
// Inline images (BI ... ID ... EI) keep their raw bytes.
type op struct {
	args []Object
	name string
	raw  []byte
}

// parseContent splits a content stream into operations. Unknown bytes are
// skipped so a damaged stream still yields what can be read.
func parseContent(data []byte) []op {
	var ops []op
	var args []Object
	p := &parser{b: data}
	for {
		p.skipWS()
		if p.pos >= len(p.b) {
			return ops
		}
		start := p.pos
		o, err := p.parse()
		if err != nil {
			if !errors.Is(err, errTooDeep) && !errors.Is(err, errUnterminated) {
				p.pos = start + 1
			}
			continue
		}
		kw, isOp := o.(keyword)
		if !isOp {
			args = append(args, o)
			continue
		}
		if kw == "BI" {
			ops = append(ops, op{name: "BI", raw: inlineImage(p, start)})
			args = nil
			continue
		}
		ops = append(ops, op{args: args, name: string(kw)})
		args = nil
	}
}

// inlineImage advances past "ID <data> EI" and returns the raw bytes. Data in
// ASCII85 or ASCIIHex may hold what looks like "EI", so its own end marker is
// found first.
func inlineImage(p *parser, start int) []byte {
	i := bytes.Index(p.b[p.pos:], []byte("ID"))
	if i < 0 {
		p.pos = len(p.b)
		return p.b[start:]
	}
	endsAt := func(at int) bool {
		return at+2 <= len(p.b) && p.b[at] == 'E' && p.b[at+1] == 'I' &&
			(at+2 == len(p.b) || isWhite(p.b[at+2]) || isDelim(p.b[at+2]))
	}
	entries := p.b[p.pos : p.pos+i]
	p.pos += i + 2
	if end := p.encodedEnd(inlineFilter(entries)); end < 0 {
		p.pos++ // the white-space after ID
	} else {
		p.pos = end
		at := end
		for at < len(p.b) && isWhite(p.b[at]) {
			at++
		}
		if endsAt(at) {
			p.pos = at + 2
			return p.b[start:p.pos]
		}
	}
	for p.pos+2 <= len(p.b) {
		if endsAt(p.pos) && isWhite(p.b[p.pos-1]) {
			p.pos += 2
			return p.b[start:p.pos]
		}
		p.pos++
	}
	return p.b[start:]
}

// encodedEnd is the position past the end marker of the ASCII85 or ASCIIHex
// data that starts at p.pos. It is -1 with another filter or without a marker,
// when "EI" is searched for as in any other image.
func (p *parser) encodedEnd(filter Name) int {
	switch filter {
	case "ASCII85Decode", "A85":
		// Once there is none ahead it is not searched for again, or every such
		// image would read the rest of the content.
		if !p.no85End {
			if i := bytes.Index(p.b[p.pos:], []byte("~>")); i >= 0 {
				return p.pos + i + 2
			}
			p.no85End = true
		}
	case "ASCIIHexDecode", "AHx":
		for i := p.pos; i < len(p.b); i++ {
			if p.b[i] == '>' {
				return i + 1
			}
			if _, digit := unhex(p.b[i]); !digit && !isWhite(p.b[i]) {
				break
			}
		}
	}
	return -1
}

// inlineFilter is the first filter the entries of an inline image name.
func inlineFilter(entries []byte) Name {
	p := &parser{b: entries}
	for {
		key, err := p.parse()
		if err != nil {
			return ""
		}
		value, err := p.parse()
		if err != nil {
			return ""
		}
		if key == Name("F") || key == Name("Filter") {
			if a, ok := value.(Array); ok && len(a) > 0 {
				value = a[0]
			}
			name, _ := value.(Name)
			return name
		}
	}
}

func writeContent(ops []op) []byte {
	var b bytes.Buffer
	for _, o := range ops {
		if o.raw != nil {
			b.Write(o.raw)
			b.WriteByte('\n')
			continue
		}
		for _, a := range o.args {
			writeObject(&b, a)
			b.WriteByte(' ')
		}
		b.WriteString(o.name)
		b.WriteByte('\n')
	}
	return b.Bytes()
}

// maxPageNodes is how many nodes of a page tree are walked. Documents stay far
// below it.
const maxPageNodes = 1 << 17

// page is a leaf of the page tree with its inherited attributes resolved.
type page struct {
	ref       Ref
	dict      Dict
	resources Dict
	box       [4]float64 // crop box: x0 y0 x1 y1
	rotate    int
	part      int  // which child of a merged document's root it belongs to
	inh       Dict // what it inherits from its page tree: Resources, MediaBox, CropBox, Rotate
}

func (d *Doc) pages() []page {
	var out []page
	visits := 0 // nodes walked, at most maxPageNodes
	part := 0
	seen := map[Ref]bool{} // branches walked: one listed twice could double at every level
	var walk func(o Object, inherited Dict, depth int)
	walk = func(o Object, inherited Dict, depth int) {
		if visits++; visits > maxPageNodes {
			return
		}
		node := d.dict(o)
		if node == nil || depth > 64 {
			return
		}
		in := inherited.clone()
		for _, k := range []Name{"Resources", "MediaBox", "CropBox", "Rotate"} {
			if v, ok := node[k]; ok {
				in[k] = v
			}
		}
		if kids := d.array(node["Kids"]); kids != nil || node["Type"] == Name("Pages") {
			if r, ok := o.(Ref); ok {
				if seen[r] {
					return
				}
				seen[r] = true
			}
			tiny := depth == 0 && node["TinyParts"] == true
			if r, ok := node["Kids"].(Ref); ok { // nodes can share a list too
				if seen[r] {
					return
				}
				seen[r] = true
			}
			for i, k := range kids {
				if tiny {
					part = i
				}
				walk(k, in, depth+1)
			}
			return
		}
		ref, _ := o.(Ref)
		pg := page{ref: ref, dict: node, resources: d.dict(in["Resources"]), part: part, inh: in}
		pg.box = [4]float64{0, 0, 612, 792}
		box := d.array(in["CropBox"])
		if len(box) != 4 {
			box = d.array(in["MediaBox"])
		}
		if len(box) == 4 {
			x0, y0, x1, y1 := d.num(box[0]), d.num(box[1]), d.num(box[2]), d.num(box[3])
			pg.box = [4]float64{min(x0, x1), min(y0, y1), max(x0, x1), max(y0, y1)}
		}
		r, _ := d.int(in["Rotate"])
		pg.rotate = ((r % 360) + 360) % 360
		out = append(out, pg)
	}
	walk(d.dict(d.trailer["Root"])["Pages"], Dict{}, 0)
	return out
}

// content returns the page's decoded content streams joined together.
func (d *Doc) content(pg page) []byte {
	var parts [][]byte
	size := 0
	add := func(o Object) {
		if s, ok := d.Resolve(o).(*Stream); ok && size <= maxContent {
			data, cost, err := d.decodeCost(s)
			switch {
			case err != nil:
				size += cost // skipped, but reading it was work all the same
			case size+cost <= maxContent:
				parts = append(parts, data)
				size += cost
			default:
				size = maxContent + 1 // stop: the same stream may be listed endlessly
			}
		}
	}
	if arr := d.array(pg.dict["Contents"]); arr != nil {
		for _, o := range arr {
			add(o)
		}
	} else {
		add(pg.dict["Contents"])
	}
	return bytes.Join(parts, []byte("\n"))
}

// flateStream builds a compressed stream object.
func flateStream(data []byte) *Stream {
	var b bytes.Buffer
	w := zlib.NewWriter(&b)
	w.Write(data)
	w.Close()
	return &Stream{Dict: Dict{"Filter": Name("FlateDecode")}, Data: b.Bytes()}
}

// baseFontName strips the subset prefix ("ABCDEF+Arial" -> "Arial").
func baseFontName(n Name) string {
	s := string(n)
	if i := strings.IndexByte(s, '+'); i == 6 {
		s = s[7:]
	}
	return s
}

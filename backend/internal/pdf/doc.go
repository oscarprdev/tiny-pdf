package pdf

import (
	"bytes"
	"compress/zlib"
	"errors"
	"fmt"
	"io"
	"regexp"
	"sort"
	"strconv"
)

// ErrEncrypted is returned for password-protected/encrypted files. Its text is
// shown to people as it is.
var ErrEncrypted = errors.New("This PDF is protected, so its pages can’t be read here.")

type xrefEntry struct {
	typ      int // 0 free, 1 in file, 2 inside an object stream
	off, gen int
	stm, idx int
}

type objStm struct {
	data []byte
	nums []int
	offs []int
}

// Doc is a parsed PDF file.
type Doc struct {
	data []byte
	// rebuilt is set when Open found the objects by scanning the file, because
	// its cross-reference table is broken.
	rebuilt      bool
	xref         map[int]xrefEntry
	trailer      Dict
	startxref    int
	lastTable    int  // where the oldest table that could be read starts
	dangling     bool // and it points back to one that could not
	xrefIsStream bool
	cache        map[int]Object
	stms         map[int]*objStm
	stmBytes     int            // decoded object streams held, see maxObjStms
	loading      int            // objects being read one inside another, see maxLoading
	widgetIdx    map[Ref]*field // widget annotation to its field, built on first use
}

// Open parses a PDF. Broken cross-reference tables are rebuilt by scanning,
// and so is what a file saved with an incomplete table no longer lists.
func Open(data []byte) (*Doc, error) {
	d, err := open(data)
	if err == nil && !d.rebuilt {
		d.recoverMissing()
	}
	return d, err
}

// open reads a PDF by its tables, or by scanning when they can't be used.
func open(data []byte) (*Doc, error) {
	if !bytes.Contains(data[:min(len(data), 1024)], []byte("%PDF-")) {
		return nil, errors.New("pdf: not a PDF file")
	}
	d := &Doc{data: data}
	d.reset()
	err := d.loadXref()
	// The catalog of an encrypted file may be in an object stream, which can't
	// be read without the key, so this is asked before looking for it.
	if err == nil && d.trailer["Encrypt"] != nil {
		return nil, ErrEncrypted
	}
	if err != nil || d.dict(d.trailer["Root"]) == nil {
		d.reset()
		d.rebuilt = true
		if err := d.reconstruct(); err != nil {
			return nil, err
		}
	}
	return d, nil
}

func (d *Doc) reset() {
	d.xref = map[int]xrefEntry{}
	d.cache = map[int]Object{}
	d.stms = map[int]*objStm{}
	d.stmBytes = 0
	d.trailer = nil
}

func (d *Doc) setEntry(num int, e xrefEntry) {
	// Newer sections are read first, so they win. Free entries never block.
	if num < 0 || num > maxObjectNum {
		return
	}
	if old, ok := d.xref[num]; !ok || old.typ == 0 {
		d.xref[num] = e
	}
}

func (d *Doc) loadXref() error {
	i := bytes.LastIndex(d.data, []byte("startxref"))
	if i < 0 {
		return errors.New("pdf: startxref not found")
	}
	p := &parser{b: d.data, pos: i + len("startxref")}
	off, err := p.int()
	if err != nil {
		return err
	}
	d.startxref = off
	seen := map[int]bool{}
	for first := true; !seen[off]; first = false {
		seen[off] = true
		trailer, isStream, err := d.readXref(off)
		if err != nil {
			if first {
				return err
			}
			break // keep what the newer sections gave us
		}
		if first {
			d.trailer, d.xrefIsStream = trailer, isStream
		}
		d.lastTable = off
		if xs, ok := trailer["XRefStm"].(int); ok && !seen[xs] {
			seen[xs] = true
			d.readXref(xs) // hybrid file, best effort
		}
		prev, ok := trailer["Prev"].(int)
		d.dangling = ok
		if !ok {
			break
		}
		off = prev
	}
	return nil
}

func (d *Doc) readXref(off int) (Dict, bool, error) {
	if off < 0 || off >= len(d.data) {
		return nil, false, errors.New("pdf: xref offset out of range")
	}
	p := &parser{b: d.data, pos: off}
	p.skipWS()
	if p.hasPrefix("xref") {
		p.pos += 4
		for {
			p.skipWS()
			if p.hasPrefix("trailer") {
				p.pos += len("trailer")
				o, err := p.parse()
				t, ok := o.(Dict)
				if err != nil || !ok {
					return nil, false, errors.New("pdf: bad trailer")
				}
				return t, false, nil
			}
			start, err := p.int()
			if err != nil {
				return nil, false, err
			}
			count, err := p.int()
			if err != nil {
				return nil, false, err
			}
			// Every entry takes bytes of the file, so a larger count is a lie.
			if count < 0 || count > len(p.b)-p.pos {
				return nil, false, errBadXref
			}
			for i := 0; i < count; i++ {
				p.skipWS()
				offset := p.token()
				p.skipWS()
				generation := p.token()
				p.skipWS()
				kind := p.token()
				// No word where one belongs: the parser would not move on.
				if offset == "" || generation == "" || kind == "" {
					return nil, false, errBadXref
				}
				o, _ := strconv.Atoi(offset)
				g, _ := strconv.Atoi(generation)
				if kind == "n" {
					d.setEntry(start+i, xrefEntry{typ: 1, off: o, gen: g})
				} else {
					d.setEntry(start+i, xrefEntry{})
				}
			}
		}
	}

	// Cross-reference stream (PDF 1.5+).
	_, _, obj, err := d.parseIndirect(off)
	if err != nil {
		return nil, false, err
	}
	s, ok := obj.(*Stream)
	if !ok || s.Dict["Type"] != Name("XRef") {
		return nil, false, errors.New("pdf: xref stream expected")
	}
	data, err := d.decode(s)
	if err != nil {
		return nil, false, err
	}
	var w []int
	for _, v := range d.array(s.Dict["W"]) {
		n, _ := d.int(v)
		w = append(w, n)
	}
	if len(w) < 3 || min(w[0], w[1], w[2]) < 0 || max(w[0], w[1], w[2]) > 8 || w[0]+w[1]+w[2] == 0 {
		return nil, false, errors.New("pdf: bad xref stream /W")
	}
	index := d.array(s.Dict["Index"])
	if index == nil {
		size, _ := d.int(s.Dict["Size"])
		index = Array{0, size}
	}
	pos := 0
	field := func(n int) int {
		v := 0
		for i := 0; i < n && pos < len(data); i++ {
			v = v<<8 | int(data[pos])
			pos++
		}
		return v
	}
	for i := 0; i+1 < len(index); i += 2 {
		start, _ := d.int(index[i])
		count, _ := d.int(index[i+1])
		for j := 0; j < count && pos < len(data); j++ {
			typ := 1
			if w[0] > 0 {
				typ = field(w[0])
			}
			a, b := field(w[1]), field(w[2])
			switch typ {
			case 1:
				d.setEntry(start+j, xrefEntry{typ: 1, off: a, gen: b})
			case 2:
				d.setEntry(start+j, xrefEntry{typ: 2, stm: a, idx: b})
			default:
				d.setEntry(start+j, xrefEntry{})
			}
		}
	}
	return s.Dict, true, nil
}

// parseIndirect reads "num gen obj ... endobj" at off.
func (d *Doc) parseIndirect(off int) (num, gen int, obj Object, err error) {
	if off < 0 || off >= len(d.data) {
		return 0, 0, nil, errBadXref
	}
	p := &parser{b: d.data, pos: off}
	if num, err = p.int(); err != nil {
		return
	}
	if gen, err = p.int(); err != nil {
		return
	}
	if kw, _ := p.parse(); kw != keyword("obj") {
		return 0, 0, nil, fmt.Errorf("pdf: obj expected at offset %d", off)
	}
	if obj, err = p.parse(); err != nil {
		return
	}
	dict, ok := obj.(Dict)
	if !ok {
		return
	}
	p.skipWS()
	if !p.hasPrefix("stream") {
		return
	}
	p.pos += len("stream")
	if p.pos < len(p.b) && p.b[p.pos] == '\r' {
		p.pos++
	}
	if p.pos < len(p.b) && p.b[p.pos] == '\n' {
		p.pos++
	}
	start, end := p.pos, -1
	if n, ok := d.int(dict["Length"]); ok && n >= 0 && n <= len(d.data)-start {
		q := &parser{b: d.data, pos: start + n}
		q.skipWS()
		if q.hasPrefix("endstream") {
			end = start + n
		}
	}
	if end < 0 { // wrong /Length: search for the keyword instead
		i := bytes.Index(d.data[start:], []byte("endstream"))
		if i < 0 {
			return 0, 0, nil, errors.New("pdf: endstream not found")
		}
		end = start + i
		for end > start && (d.data[end-1] == '\n' || d.data[end-1] == '\r') {
			end--
		}
	}
	return num, gen, &Stream{Dict: dict, Data: d.data[start:end]}, nil
}

// Resolve follows references.
func (d *Doc) Resolve(o Object) Object {
	for i := 0; i < 32; i++ {
		r, ok := o.(Ref)
		if !ok {
			return o
		}
		o = d.object(r.Num)
	}
	return nil
}

func (d *Doc) object(num int) Object {
	if o, ok := d.cache[num]; ok {
		return o
	}
	if d.loading >= maxLoading {
		return nil // not cached: it can be read from a shorter chain
	}
	d.loading++
	defer func() { d.loading-- }()
	d.cache[num] = nil // guards against reference loops
	var o Object
	switch e := d.xref[num]; e.typ {
	case 1:
		if n, _, obj, err := d.parseIndirect(e.off); err == nil && n == num {
			o = obj
		}
	case 2:
		o = d.fromObjStm(e.stm, num)
	}
	d.cache[num] = o
	return o
}

func (d *Doc) loadObjStm(num int) *objStm {
	if s, ok := d.stms[num]; ok {
		return s
	}
	d.stms[num] = nil
	s, ok := d.object(num).(*Stream)
	if !ok {
		return nil
	}
	data, err := d.decode(s)
	if err != nil || d.stmBytes+len(data) > maxObjStms {
		return nil
	}
	d.stmBytes += len(data)
	n, _ := d.int(s.Dict["N"])
	first, _ := d.int(s.Dict["First"])
	os := &objStm{data: data}
	p := &parser{b: data}
	for i := 0; i < n; i++ {
		on, err1 := p.int()
		off, err2 := p.int()
		if err1 != nil || err2 != nil {
			break
		}
		at := first + off
		if at < 0 {
			at = len(data) // listed all the same, with nothing to read
		}
		os.nums = append(os.nums, on)
		os.offs = append(os.offs, at)
	}
	d.stms[num] = os
	return os
}

func (d *Doc) fromObjStm(stm, num int) Object {
	os := d.loadObjStm(stm)
	if os == nil {
		return nil
	}
	for i, n := range os.nums {
		if n == num {
			p := &parser{b: os.data, pos: os.offs[i]}
			o, _ := p.parse()
			return o
		}
	}
	return nil
}

// reconstruct rebuilds the xref table by scanning for "N G obj".
func (d *Doc) reconstruct() error {
	re := regexp.MustCompile(`(\d+)[ \t\r\n\f\x00]+(\d+)[ \t\r\n\f\x00]+obj\b`)
	for _, m := range re.FindAllSubmatchIndex(d.data, -1) {
		num, _ := strconv.Atoi(string(d.data[m[2]:m[3]]))
		gen, _ := strconv.Atoi(string(d.data[m[4]:m[5]]))
		if num <= maxObjectNum {
			d.xref[num] = xrefEntry{typ: 1, off: m[0], gen: gen}
		}
	}
	nums := make([]int, 0, len(d.xref))
	for n := range d.xref {
		nums = append(nums, n)
	}
	sort.Ints(nums)
	encrypted := false
	for _, n := range nums { // objects living inside object streams
		s, ok := d.object(n).(*Stream)
		if ok && s.Dict["Type"] == Name("XRef") && s.Dict["Encrypt"] != nil {
			encrypted = true // the dictionary of this stream is the trailer
		}
		if ok && s.Dict["Type"] == Name("ObjStm") {
			if os := d.loadObjStm(n); os != nil {
				for i, on := range os.nums {
					if _, exists := d.xref[on]; !exists && on >= 0 && on <= maxObjectNum {
						d.xref[on] = xrefEntry{typ: 2, stm: n, idx: i}
					}
				}
			}
		}
	}
	if i := bytes.LastIndex(d.data, []byte("trailer")); i >= 0 {
		p := &parser{b: d.data, pos: i + len("trailer")}
		if t, err := p.parse(); err == nil {
			d.trailer, _ = t.(Dict)
		}
	}
	if encrypted || d.trailer["Encrypt"] != nil {
		return ErrEncrypted // before a new trailer is made up, which wouldn't say so
	}
	if d.dict(d.trailer["Root"]) == nil {
		for _, n := range nums {
			if c := d.dict(Ref{n, d.xref[n].gen}); c != nil && c["Type"] == Name("Catalog") {
				d.trailer = Dict{"Root": Ref{n, d.xref[n].gen}}
			}
		}
	}
	if d.dict(d.trailer["Root"]) == nil {
		return errors.New("pdf: document catalog not found")
	}
	return nil
}

// decode applies the stream's filters: Flate, ASCII85 and ASCIIHex.
func (d *Doc) decode(s *Stream) ([]byte, error) {
	data, _, err := d.decodeCost(s)
	return data, err
}

// decodeCost is decode that also says how much work it was: for every filter
// the larger of what it read and what it gave, or the length of a stream with
// no filter. Some filters read a lot and give little, so limits on content add
// up this and not what comes out. It is given on errors too.
func (d *Doc) decodeCost(s *Stream) (data []byte, cost int, err error) {
	var filters Array
	switch f := d.Resolve(s.Dict["Filter"]).(type) {
	case Name:
		filters = Array{f}
	case Array:
		filters = f
	}
	parms := d.Resolve(s.Dict["DecodeParms"])
	data = s.Data
	if len(filters) == 0 {
		return data, len(data), nil
	}
	for i, f := range filters {
		in := len(data)
		switch d.Resolve(f) {
		case Name("FlateDecode"), Name("Fl"):
			r, err := zlib.NewReader(bytes.NewReader(data))
			if err != nil {
				return nil, cost + in, err
			}
			out, err := io.ReadAll(io.LimitReader(r, maxInflated+1))
			if err != nil && len(out) == 0 {
				return nil, cost + in, err
			}
			if len(out) > maxInflated {
				return nil, cost + maxInflated, errTooBig
			}
			var parm Dict
			if a, ok := parms.(Array); ok && i < len(a) {
				parm = d.dict(a[i])
			} else {
				parm = d.dict(parms)
			}
			data = d.unpredict(out, parm)
		case Name("ASCII85Decode"), Name("A85"):
			out, err := ascii85Data(data)
			if errors.Is(err, errTooBig) {
				return nil, cost + maxInflated, err
			}
			if err != nil {
				return nil, cost + in, err
			}
			data = out
		case Name("ASCIIHexDecode"), Name("AHx"):
			out, err := asciiHexData(data)
			if err != nil {
				return nil, cost + in, err
			}
			data = out
		default:
			return nil, cost, fmt.Errorf("pdf: unsupported filter %v", f)
		}
		cost += max(in, len(data))
	}
	return data, cost, nil
}

// unpredict reverses PNG predictors (used by most xref streams).
func (d *Doc) unpredict(data []byte, parm Dict) []byte {
	pred, _ := d.int(parm["Predictor"])
	if pred < 10 {
		return data
	}
	get := func(k Name, def int) int {
		if v, ok := d.int(parm[k]); ok {
			return v
		}
		return def
	}
	colors, bpc, cols := get("Colors", 1), get("BitsPerComponent", 8), get("Columns", 1)
	if colors < 1 || colors > 32 || bpc < 1 || bpc > 16 || cols < 1 || cols > len(data) {
		return data // not a row layout this data can have
	}
	bpp := max(1, colors*bpc/8)
	rowLen := (cols*colors*bpc + 7) / 8
	if rowLen > len(data) {
		return data
	}
	out := make([]byte, 0, len(data))
	prev := make([]byte, rowLen)
	for i := 0; i+1+rowLen <= len(data); i += rowLen + 1 {
		ft := data[i]
		row := append([]byte(nil), data[i+1:i+1+rowLen]...)
		for j := range row {
			var a, b, c byte
			if j >= bpp {
				a, c = row[j-bpp], prev[j-bpp]
			}
			b = prev[j]
			switch ft {
			case 1:
				row[j] += a
			case 2:
				row[j] += b
			case 3:
				row[j] += byte((int(a) + int(b)) / 2)
			case 4:
				row[j] += paeth(a, b, c)
			}
		}
		out = append(out, row...)
		prev = row
	}
	return out
}

func paeth(a, b, c byte) byte {
	p := int(a) + int(b) - int(c)
	pa, pb, pc := abs(p-int(a)), abs(p-int(b)), abs(p-int(c))
	switch {
	case pa <= pb && pa <= pc:
		return a
	case pb <= pc:
		return b
	}
	return c
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// Typed accessors that resolve references first.

func (d *Doc) dict(o Object) Dict {
	switch v := d.Resolve(o).(type) {
	case Dict:
		return v
	case *Stream:
		return v.Dict
	}
	return nil
}

func (d *Doc) array(o Object) Array {
	a, _ := d.Resolve(o).(Array)
	return a
}

func (d *Doc) name(o Object) Name {
	n, _ := d.Resolve(o).(Name)
	return n
}

func (d *Doc) int(o Object) (int, bool) {
	switch v := d.Resolve(o).(type) {
	case int:
		return v, true
	case float64:
		return int(v), true
	}
	return 0, false
}

func (d *Doc) num(o Object) float64 {
	switch v := d.Resolve(o).(type) {
	case int:
		return float64(v)
	case float64:
		return v
	}
	return 0
}

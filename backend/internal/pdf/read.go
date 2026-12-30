package pdf

import (
	"bytes"
	"encoding/ascii85"
	"encoding/hex"
	"io"
)

// What decides whether a page writes text, or leaves some of it out, has to know
// that it read all the page draws: what was skipped could be text, and a page
// written anew from a part of itself would lose the rest. So it reads pages here,
// which says when it couldn't, and takes apart more filters than the viewer
// does: those some programs spell their content in ASCII with.

// reader reads what pages draw.
type reader struct {
	d *Doc
}

// stream is the data of s, unpacked.
func (r *reader) stream(s *Stream) ([]byte, error) { return r.d.unpack(s, true) }

// page is what a page draws itself, its streams joined, and whether that is all
// of it.
func (r *reader) page(pg page) (content []byte, whole bool) {
	d := r.d
	items := d.array(pg.dict["Contents"])
	if items == nil {
		items = Array{pg.dict["Contents"]}
	}
	if len(items) > maxPageStreams {
		return nil, false
	}
	whole = true
	var parts [][]byte
	size := 0
	for _, o := range items {
		switch s := d.Resolve(o).(type) {
		case *Stream:
			data, err := r.stream(s)
			if err != nil {
				whole = false
				continue
			}
			if size += len(data); size > maxContent {
				return bytes.Join(parts, []byte("\n")), false
			}
			parts = append(parts, data)
		case nil: // undefined or null, which draws nothing
			whole = whole && !d.lost(o)
		case keyword:
			whole = whole && s == "endobj" // an empty object draws nothing either
		default:
			whole = false
		}
	}
	return bytes.Join(parts, []byte("\n")), whole
}

// lost tells whether o refers to an object the file lists and can't give.
func (d *Doc) lost(o Object) bool {
	r, ok := o.(Ref)
	return ok && d.unreadable(r.Num)
}

// unascii85 reverses ASCII85Decode, and unasciiHex ASCIIHexDecode.
func unascii85(data []byte) ([]byte, error) {
	data = bytes.TrimPrefix(bytes.TrimLeft(data, " \t\r\n\f\x00"), []byte("<~"))
	if end := bytes.IndexByte(data, '~'); end >= 0 {
		data = data[:end]
	}
	out, err := io.ReadAll(io.LimitReader(ascii85.NewDecoder(bytes.NewReader(data)), maxInflated+1))
	if err == nil && len(out) > maxInflated {
		err = errTooBig
	}
	return out, err
}

func unasciiHex(data []byte) ([]byte, error) {
	if end := bytes.IndexByte(data, '>'); end >= 0 {
		data = data[:end]
	}
	digits := make([]byte, 0, len(data)+1)
	for _, c := range data {
		if !isWhite(c) {
			digits = append(digits, c)
		}
	}
	if len(digits)%2 != 0 {
		digits = append(digits, '0') // a last digit on its own stands for its high half
	}
	n, err := hex.Decode(digits, digits)
	return digits[:n], err
}

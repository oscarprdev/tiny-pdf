// Package pdf is a deliberately small PDF reader/writer: enough to read
// AcroForm fields and write new values back as an incremental update.
package pdf

import (
	"bytes"
	"fmt"
	"sort"
	"strconv"
	"unicode/utf16"
)

// Object is any PDF value: nil, bool, int, float64, Name, String, Ref,
// Array, Dict or *Stream.
type Object any

type (
	Name   string
	String []byte
	Array  []Object
	Dict   map[Name]Object
	Ref    struct{ Num, Gen int }
	Stream struct {
		Dict Dict
		Data []byte // raw (still encoded) bytes
	}
	keyword string // bare token such as obj, R, stream
)

func (d Dict) clone() Dict {
	c := make(Dict, len(d))
	for k, v := range d {
		c[k] = v
	}
	return c
}

// writeObject serializes o in PDF syntax.
func writeObject(b *bytes.Buffer, o Object) {
	switch v := o.(type) {
	case nil:
		b.WriteString("null")
	case bool:
		b.WriteString(strconv.FormatBool(v))
	case int:
		b.WriteString(strconv.Itoa(v))
	case float64:
		b.WriteString(strconv.FormatFloat(v, 'f', -1, 64))
	case Name:
		writeName(b, v)
	case String:
		writeString(b, v)
	case Ref:
		fmt.Fprintf(b, "%d %d R", v.Num, v.Gen)
	case Array:
		b.WriteByte('[')
		for i, e := range v {
			if i > 0 {
				b.WriteByte(' ')
			}
			writeObject(b, e)
		}
		b.WriteByte(']')
	case Dict:
		keys := make([]string, 0, len(v))
		for k := range v {
			keys = append(keys, string(k))
		}
		sort.Strings(keys)
		b.WriteString("<<")
		for _, k := range keys {
			writeName(b, Name(k))
			b.WriteByte(' ')
			writeObject(b, v[Name(k)])
		}
		b.WriteString(">>")
	case *Stream:
		d := v.Dict.clone()
		d["Length"] = len(v.Data)
		writeObject(b, d)
		b.WriteString("\nstream\n")
		b.Write(v.Data)
		b.WriteString("\nendstream")
	default:
		b.WriteString("null")
	}
}

func writeName(b *bytes.Buffer, n Name) {
	b.WriteByte('/')
	for i := 0; i < len(n); i++ {
		c := n[i]
		if c < 0x21 || c > 0x7e || c == '#' || isDelim(c) {
			fmt.Fprintf(b, "#%02X", c)
		} else {
			b.WriteByte(c)
		}
	}
}

func writeString(b *bytes.Buffer, s []byte) {
	b.WriteByte('(')
	for _, c := range s {
		switch c {
		case '(', ')', '\\':
			b.WriteByte('\\')
			b.WriteByte(c)
		case '\r':
			b.WriteString(`\r`)
		case '\n':
			b.WriteString(`\n`)
		default:
			b.WriteByte(c)
		}
	}
	b.WriteByte(')')
}

// decodeText turns a PDF text string (UTF-16BE with BOM, UTF-8 with BOM or
// PDFDocEncoding, approximated as Latin-1) into Go text.
func decodeText(s String) string {
	switch {
	case len(s) >= 2 && s[0] == 0xfe && s[1] == 0xff:
		u := make([]uint16, 0, len(s)/2)
		for i := 2; i+1 < len(s); i += 2 {
			u = append(u, uint16(s[i])<<8|uint16(s[i+1]))
		}
		return string(utf16.Decode(u))
	case len(s) >= 3 && s[0] == 0xef && s[1] == 0xbb && s[2] == 0xbf:
		return string(s[3:])
	}
	r := make([]rune, len(s))
	for i, c := range s {
		r[i] = rune(c)
	}
	return string(r)
}

// encodeText picks Latin-1 when possible, UTF-16BE otherwise.
func encodeText(s string) String {
	latin := true
	for _, r := range s {
		if r > 0xff || (r >= 0x7f && r < 0xa1) {
			latin = false
			break
		}
	}
	if latin {
		out := make(String, 0, len(s))
		for _, r := range s {
			out = append(out, byte(r))
		}
		return out
	}
	out := String{0xfe, 0xff}
	for _, u := range utf16.Encode([]rune(s)) {
		out = append(out, byte(u>>8), byte(u))
	}
	return out
}

package pdf

import (
	"bytes"
	"fmt"
	"io"
	"strconv"
)

// parser reads PDF objects from a byte slice.
type parser struct {
	b       []byte
	pos     int
	depth   int  // arrays and dictionaries being read
	no85End bool // no "~>" is left ahead
}

func isWhite(c byte) bool {
	return c == 0 || c == '\t' || c == '\n' || c == '\f' || c == '\r' || c == ' '
}

func isDelim(c byte) bool {
	switch c {
	case '(', ')', '<', '>', '[', ']', '{', '}', '/', '%':
		return true
	}
	return false
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

func (p *parser) skipWS() {
	for p.pos < len(p.b) {
		c := p.b[p.pos]
		if isWhite(c) {
			p.pos++
		} else if c == '%' {
			for p.pos < len(p.b) && p.b[p.pos] != '\n' && p.b[p.pos] != '\r' {
				p.pos++
			}
		} else {
			return
		}
	}
}

func (p *parser) hasPrefix(s string) bool { return bytes.HasPrefix(p.b[p.pos:], []byte(s)) }

func (p *parser) token() string {
	start := p.pos
	for p.pos < len(p.b) && !isWhite(p.b[p.pos]) && !isDelim(p.b[p.pos]) {
		p.pos++
	}
	return string(p.b[start:p.pos])
}

// parse reads the next object. Bare words come back as keyword.
func (p *parser) parse() (Object, error) {
	p.skipWS()
	if p.pos >= len(p.b) {
		return nil, io.ErrUnexpectedEOF
	}
	switch c := p.b[p.pos]; {
	case c == '/':
		return p.name(), nil
	case c == '(':
		return p.literal()
	case c == '<' && p.pos+1 < len(p.b) && p.b[p.pos+1] == '<':
		return p.nested(func() (Object, error) { return p.dict() })
	case c == '<':
		return p.hex()
	case c == '[':
		return p.nested(func() (Object, error) { return p.array() })
	case c == '+' || c == '-' || c == '.' || isDigit(c):
		return p.numberOrRef(), nil
	}
	switch tok := p.token(); tok {
	case "true":
		return true, nil
	case "false":
		return false, nil
	case "null":
		return nil, nil
	case "":
		return nil, fmt.Errorf("pdf: unexpected %q at offset %d", p.b[p.pos], p.pos)
	default:
		return keyword(tok), nil
	}
}

// nested reads an array or dictionary, unless too many are already open. On
// errTooDeep the position stays past what was read, so callers that skip over
// bad input still move forward.
func (p *parser) nested(read func() (Object, error)) (Object, error) {
	if p.depth >= maxNesting {
		p.pos++
		return nil, errTooDeep
	}
	p.depth++
	defer func() { p.depth-- }()
	return read()
}

func (p *parser) int() (int, error) {
	o, err := p.parse()
	if err != nil {
		return 0, err
	}
	n, ok := o.(int)
	if !ok {
		return 0, fmt.Errorf("pdf: expected integer at offset %d", p.pos)
	}
	return n, nil
}

func (p *parser) name() Name {
	p.pos++ // '/'
	raw := p.token()
	if !bytes.ContainsRune([]byte(raw), '#') {
		return Name(raw)
	}
	var out []byte
	for i := 0; i < len(raw); i++ {
		if raw[i] == '#' && i+2 < len(raw) {
			if v, err := strconv.ParseUint(raw[i+1:i+3], 16, 8); err == nil {
				out = append(out, byte(v))
				i += 2
				continue
			}
		}
		out = append(out, raw[i])
	}
	return Name(out)
}

func (p *parser) literal() (String, error) {
	p.pos++ // '('
	var out []byte
	depth := 1
	for p.pos < len(p.b) {
		c := p.b[p.pos]
		p.pos++
		switch c {
		case '(':
			depth++
		case ')':
			if depth--; depth == 0 {
				return out, nil
			}
		case '\r': // EOL in a string means \n
			if p.pos < len(p.b) && p.b[p.pos] == '\n' {
				p.pos++
			}
			c = '\n'
		case '\\':
			if p.pos >= len(p.b) {
				return nil, errUnterminated
			}
			e := p.b[p.pos]
			p.pos++
			switch e {
			case 'n':
				c = '\n'
			case 'r':
				c = '\r'
			case 't':
				c = '\t'
			case 'b':
				c = '\b'
			case 'f':
				c = '\f'
			case '\r':
				if p.pos < len(p.b) && p.b[p.pos] == '\n' {
					p.pos++
				}
				continue
			case '\n':
				continue
			default:
				if e >= '0' && e <= '7' {
					v := int(e - '0')
					for i := 0; i < 2 && p.pos < len(p.b) && p.b[p.pos] >= '0' && p.b[p.pos] <= '7'; i++ {
						v = v*8 + int(p.b[p.pos]-'0')
						p.pos++
					}
					c = byte(v)
				} else {
					c = e // \( \) \\ and unknown escapes
				}
			}
		}
		out = append(out, c)
	}
	return nil, errUnterminated
}

func unhex(c byte) (byte, bool) {
	switch {
	case c >= '0' && c <= '9':
		return c - '0', true
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10, true
	case c >= 'A' && c <= 'F':
		return c - 'A' + 10, true
	}
	return 0, false
}

func (p *parser) hex() (String, error) {
	p.pos++ // '<'
	var out []byte
	var cur byte
	half, closed := false, false
	for p.pos < len(p.b) {
		c := p.b[p.pos]
		p.pos++
		if c == '>' {
			closed = true
			break
		}
		v, ok := unhex(c)
		if !ok {
			continue
		}
		if half {
			out = append(out, cur<<4|v)
		} else {
			cur = v
		}
		half = !half
	}
	if !closed {
		return nil, errUnterminated
	}
	if half {
		out = append(out, cur<<4)
	}
	return out, nil
}

func (p *parser) array() (Array, error) {
	p.pos++ // '['
	arr := Array{}
	for {
		p.skipWS()
		if p.pos >= len(p.b) {
			return arr, io.ErrUnexpectedEOF
		}
		if p.b[p.pos] == ']' {
			p.pos++
			return arr, nil
		}
		o, err := p.parse()
		if err != nil {
			return arr, err
		}
		arr = append(arr, o)
	}
}

func (p *parser) dict() (Dict, error) {
	p.pos += 2 // '<<'
	d := Dict{}
	for {
		p.skipWS()
		if p.pos >= len(p.b) {
			return d, io.ErrUnexpectedEOF
		}
		if p.hasPrefix(">>") {
			p.pos += 2
			return d, nil
		}
		k, err := p.parse()
		if err != nil {
			return d, err
		}
		key, ok := k.(Name)
		if !ok {
			continue // tolerate junk keys
		}
		v, err := p.parse()
		if err != nil {
			return d, err
		}
		if _, isKw := v.(keyword); !isKw {
			d[key] = v
		}
	}
}

// numberOrRef reads an int/real, or "num gen R".
func (p *parser) numberOrRef() Object {
	start := p.pos
	for p.pos < len(p.b) && (isDigit(p.b[p.pos]) || p.b[p.pos] == '.' || p.b[p.pos] == '-' || p.b[p.pos] == '+') {
		p.pos++
	}
	tok := string(p.b[start:p.pos])
	if bytes.ContainsRune([]byte(tok), '.') {
		f, _ := strconv.ParseFloat(tok, 64)
		return f
	}
	n, err := strconv.Atoi(tok)
	if err != nil {
		f, _ := strconv.ParseFloat(tok, 64)
		return int(f)
	}
	if n < 0 {
		return n
	}
	// Try "gen R".
	save := p.pos
	p.skipWS()
	gs := p.pos
	for p.pos < len(p.b) && isDigit(p.b[p.pos]) {
		p.pos++
	}
	if p.pos > gs {
		gen, _ := strconv.Atoi(string(p.b[gs:p.pos]))
		p.skipWS()
		if p.pos < len(p.b) && p.b[p.pos] == 'R' && (p.pos+1 == len(p.b) || isWhite(p.b[p.pos+1]) || isDelim(p.b[p.pos+1])) {
			p.pos++
			return Ref{n, gen}
		}
	}
	p.pos = save
	return n
}

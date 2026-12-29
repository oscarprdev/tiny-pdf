package pdf

import (
	"errors"
	"strconv"
	"strings"
	"unicode/utf16"
)

// font knows how to turn the bytes of a text-showing operator into glyphs
// (unicode text plus advance width) and, for editing, text back into bytes.
type font struct {
	twoByte  bool
	toUni    map[uint32]string // code -> text
	fromCMap map[uint32]bool   // codes listed in /ToUnicode
	diffs    map[uint32]bool   // codes listed in /Differences
	widths   map[uint32]float64
	defWidth float64
	scale    float64 // glyph space -> text space (0.001, or FontMatrix for Type3)
	std      string  // built-in metrics for the standard 14 fonts: helv, times, cour
	embedded bool
	family   string // CSS font-family
	bold     bool
	italic   bool
	seen     map[uint32]bool // codes used on the page, so present in a subset font
	rev      map[string]uint32
}

type glyph struct {
	code  uint32
	bytes []byte
	text  string
	w     float64 // advance in text space units per unit font size
	space bool    // single-byte code 32, affected by word spacing
}

// helvFont is the standard font used when new text cannot be encoded in
// the original font.
var helvFont = func() *font {
	f := &font{toUni: map[uint32]string{}, widths: map[uint32]float64{}, scale: 0.001, std: "helv", family: cssFamily("Helvetica", false, false)}
	for c := 0; c < 256; c++ {
		if r := winAnsiRune(byte(c)); r != 0 {
			f.toUni[uint32(c)] = string(r)
		}
	}
	return f
}()

func (d *Doc) loadFont(o Object) *font {
	fd := d.dict(o)
	f := &font{toUni: map[uint32]string{}, fromCMap: map[uint32]bool{}, diffs: map[uint32]bool{},
		widths: map[uint32]float64{}, scale: 0.001, seen: map[uint32]bool{}}
	if fd == nil {
		f.std = "helv"
		f.family = cssFamily("Helvetica", false, false)
		return f
	}
	subtype := d.name(fd["Subtype"])
	base := baseFontName(d.name(fd["BaseFont"]))
	desc := d.dict(fd["FontDescriptor"])

	if subtype == "Type0" {
		f.twoByte = true
		if s, ok := d.Resolve(fd["Encoding"]).(*Stream); ok {
			if data, err := d.decode(s); err == nil {
				if _, n := parseCMap(data); n == 1 {
					f.twoByte = false
				}
			}
		}
		var cid Dict
		if kids := d.array(fd["DescendantFonts"]); len(kids) > 0 {
			cid = d.dict(kids[0])
		}
		desc = d.dict(cid["FontDescriptor"])
		f.defWidth = 1000
		if v, ok := d.int(cid["DW"]); ok {
			f.defWidth = float64(v)
		}
		w := d.array(cid["W"])
		left := maxFontEntries
		for i := 0; i+1 < len(w) && left > 0; {
			first, _ := d.int(w[i])
			if arr := d.array(w[i+1]); arr != nil {
				arr = arr[:min(len(arr), left)]
				left -= len(arr)
				for j, v := range arr {
					f.widths[uint32(first+j)] = d.num(v)
				}
				i += 2
				continue
			}
			if i+2 >= len(w) {
				break
			}
			last, _ := d.int(w[i+1])
			for c := first; c <= last && left > 0; c, left = c+1, left-1 {
				f.widths[uint32(c)] = d.num(w[i+2])
			}
			i += 3
		}
	} else {
		first, _ := d.int(fd["FirstChar"])
		for i, v := range d.array(fd["Widths"]) {
			f.widths[uint32(first+i)] = d.num(v)
		}
		if v, ok := d.int(desc["MissingWidth"]); ok {
			f.defWidth = float64(v)
		}
		if subtype == "Type3" {
			if m := d.array(fd["FontMatrix"]); len(m) == 6 {
				f.scale = d.num(m[0])
			}
		}
		// Simple font: base encoding plus /Differences.
		enc := [256]string{}
		for c := 0; c < 256; c++ {
			if r := winAnsiRune(byte(c)); r != 0 {
				enc[c] = string(r)
			}
		}
		baseEnc := d.name(fd["Encoding"])
		ed := d.dict(fd["Encoding"])
		if ed != nil {
			baseEnc = d.name(ed["BaseEncoding"])
		}
		if baseEnc == "MacRomanEncoding" {
			for i, r := range []rune(macRomanHigh) {
				enc[128+i] = string(r)
			}
		}
		if ed != nil {
			code := 0
			for _, v := range d.array(ed["Differences"]) {
				switch x := d.Resolve(v).(type) {
				case int:
					code = x
				case Name:
					if code >= 0 && code < 256 {
						if s := glyphText(string(x)); s != "" {
							enc[code] = s
						}
						f.diffs[uint32(code)] = true
					}
					code++
				}
			}
		}
		for c, s := range enc {
			if s != "" {
				f.toUni[uint32(c)] = s
			}
		}
		if len(f.widths) == 0 {
			lb := strings.ToLower(base)
			switch {
			case strings.Contains(lb, "courier"):
				f.std = "cour"
			case strings.Contains(lb, "times"):
				f.std = "times"
			default:
				f.std = "helv"
			}
		}
	}

	if s, ok := d.Resolve(fd["ToUnicode"]).(*Stream); ok {
		if data, err := d.decode(s); err == nil {
			m, _ := parseCMap(data)
			for c, t := range m {
				f.toUni[c] = t
				f.fromCMap[c] = true
			}
		}
	}

	for _, k := range []Name{"FontFile", "FontFile2", "FontFile3"} {
		if _, ok := desc[k]; ok {
			f.embedded = true
		}
	}
	flags, _ := d.int(desc["Flags"])
	weight, _ := d.int(desc["FontWeight"])
	lb := strings.ToLower(base)
	f.bold = weight >= 600 || flags&(1<<18) != 0 || strings.Contains(lb, "bold") || strings.Contains(lb, "black") || strings.Contains(lb, "heavy")
	f.italic = flags&(1<<6) != 0 || strings.Contains(lb, "italic") || strings.Contains(lb, "oblique")
	mono := flags&1 != 0 || f.std == "cour" || strings.Contains(lb, "mono") || strings.Contains(lb, "courier")
	serif := !mono && (flags&2 != 0 || f.std == "times" || strings.Contains(lb, "times") || strings.Contains(lb, "serif") && !strings.Contains(lb, "sans"))
	f.family = cssFamily(base, serif, mono)
	return f
}

// cssFamily turns "ABCDEF+TimesNewRomanPS-BoldMT" into a font-family list
// that tries the real font first and falls back to a generic family.
func cssFamily(base string, serif, mono bool) string {
	name := base
	if i := strings.IndexAny(name, "-,"); i > 0 {
		name = name[:i]
	}
	for _, suf := range []string{"PSMT", "MT", "PS"} {
		name = strings.TrimSuffix(name, suf)
	}
	var b strings.Builder
	for i, r := range name {
		if !(r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || r >= '0' && r <= '9') {
			continue
		}
		if i > 0 && r >= 'A' && r <= 'Z' && name[i-1] >= 'a' && name[i-1] <= 'z' {
			b.WriteByte(' ')
		}
		b.WriteRune(r)
	}
	generic := "Helvetica, Arial, sans-serif"
	if mono {
		generic = "Courier New, monospace"
	} else if serif {
		generic = "Times New Roman, Times, serif"
	}
	if b.Len() == 0 {
		return generic
	}
	return "'" + b.String() + "', " + generic
}

// glyphs splits a string operand into glyphs.
func (f *font) glyphs(s []byte) []glyph {
	step := 1
	if f.twoByte {
		step = 2
	}
	out := make([]glyph, 0, len(s)/step)
	for i := 0; i+step <= len(s); i += step {
		code := uint32(s[i])
		if step == 2 {
			code = code<<8 | uint32(s[i+1])
		}
		text, ok := f.toUni[code]
		if !ok {
			text = "�"
		}
		out = append(out, glyph{code: code, bytes: s[i : i+step], text: cleanText(text), w: f.width(code, text) * f.scale, space: step == 1 && code == 32})
	}
	return out
}

func (f *font) width(code uint32, text string) float64 {
	if w, ok := f.widths[code]; ok {
		return w
	}
	if f.std != "" {
		return stdWidth(f.std, text)
	}
	return f.defWidth
}

// encode turns text into a TJ array in this font. Spaces the font has no
// glyph for become position adjustments. ok is false when some character
// is not available.
func (f *font) encode(s string) (Array, bool) {
	if f.rev == nil {
		f.rev = map[string]uint32{}
		for code, text := range f.toUni {
			usable := !f.embedded || f.fromCMap[code] || f.diffs[code] || f.seen[code]
			if old, dup := f.rev[text]; usable && (!dup || code < old) {
				f.rev[text] = code
			}
		}
	}
	var out Array
	var cur []byte
	for _, r := range s {
		code, ok := f.rev[string(r)]
		if !ok && r == ' ' {
			if len(cur) > 0 {
				out = append(out, String(cur))
				cur = nil
			}
			out = append(out, -250)
			continue
		}
		if !ok {
			return nil, false
		}
		if f.twoByte {
			cur = append(cur, byte(code>>8), byte(code))
		} else {
			cur = append(cur, byte(code))
		}
	}
	if len(cur) > 0 || len(out) == 0 {
		out = append(out, String(cur))
	}
	return out, true
}

// encodeHelv encodes text for helvFont, replacing what WinAnsi lacks.
func encodeHelv(s string) Array {
	return Array{String(toWinAnsi(s))}
}

func cleanText(s string) string {
	if strings.IndexFunc(s, func(r rune) bool { return r < 0x20 || r == 0xfffe || r == 0xffff }) < 0 {
		return s
	}
	return strings.Map(func(r rune) rune {
		if r < 0x20 {
			return ' '
		}
		if r == 0xfffe || r == 0xffff {
			return 0xfffd
		}
		return r
	}, s)
}

// parseCMap reads bfchar/bfrange mappings and the code length from a CMap.
func parseCMap(data []byte) (map[uint32]string, int) {
	m := map[uint32]string{}
	codeLen := 0
	left := maxFontEntries // codes the ranges may still set
	p := &parser{b: data}
	var stack []Object
	for {
		p.skipWS()
		if p.pos >= len(p.b) {
			return m, codeLen
		}
		start := p.pos
		o, err := p.parse()
		if err != nil {
			if !errors.Is(err, errTooDeep) && !errors.Is(err, errUnterminated) {
				p.pos = start + 1
			}
			continue
		}
		kw, isKw := o.(keyword)
		if !isKw {
			if len(stack) < 1<<16 {
				stack = append(stack, o)
			}
			continue
		}
		switch kw {
		case "endcodespacerange":
			if len(stack) > 0 {
				if s, ok := stack[0].(String); ok {
					codeLen = len(s)
				}
			}
		case "endbfchar":
			for i := 0; i+1 < len(stack); i += 2 {
				if src, ok := stack[i].(String); ok {
					if dst, ok := stack[i+1].(String); ok {
						m[codeOf(src)] = utf16Text(dst)
					}
				}
			}
		case "endbfrange":
			for i := 0; i+2 < len(stack); i += 3 {
				lo, ok1 := stack[i].(String)
				hi, ok2 := stack[i+1].(String)
				if !ok1 || !ok2 {
					continue
				}
				a, b := codeOf(lo), codeOf(hi)
				for c := a; c <= b && c-a < 65536 && left > 0; c++ {
					left--
					switch dst := stack[i+2].(type) {
					case String:
						if len(dst) == 0 || len(dst) > maxMappedText {
							continue
						}
						v := append(String(nil), dst...)
						n := len(v)
						last := uint32(v[n-1]) + c - a
						if n >= 2 {
							last = (uint32(v[n-2])<<8 | uint32(v[n-1])) + c - a
							v[n-2] = byte(last >> 8)
						}
						v[n-1] = byte(last)
						m[c] = utf16Text(v)
					case Array:
						if int(c-a) < len(dst) {
							if s, ok := dst[c-a].(String); ok && len(s) <= maxMappedText {
								m[c] = utf16Text(s)
							}
						}
					}
				}
			}
		}
		stack = stack[:0]
	}
}

func codeOf(s String) uint32 {
	var c uint32
	for _, b := range s {
		c = c<<8 | uint32(b)
	}
	return c
}

func utf16Text(s String) string {
	if len(s)%2 != 0 {
		return string(s)
	}
	u := make([]uint16, len(s)/2)
	for i := range u {
		u[i] = uint16(s[2*i])<<8 | uint16(s[2*i+1])
	}
	return string(utf16.Decode(u))
}

// MacRomanEncoding, codes 0x80-0xFF.
const macRomanHigh = "ÄÅÇÉÑÖÜáàâäãåçéèêëíìîïñóòôöõúùûü†°¢£§•¶ß®©™´¨≠ÆØ∞±≤≥¥µ∂∑∏π∫ªºΩæø¿¡¬√ƒ≈∆«»… ÀÃÕŒœ–—“”‘’÷◊ÿŸ⁄€‹›ﬁﬂ‡·‚„‰ÂÊÁËÈÍÎÏÌÓÔÒÚÛÙıˆ˜¯˘˙˚¸˝˛ˇ"

// WinAnsiEncoding: ASCII, Latin-1, and these characters in 0x80-0x9F.
var winAnsiHigh = [32]rune{'€', 0, '‚', 'ƒ', '„', '…', '†', '‡', 'ˆ', '‰', 'Š', '‹', 'Œ', 0, 'Ž', 0,
	0, '‘', '’', '“', '”', '•', '–', '—', '˜', '™', 'š', '›', 'œ', 0, 'ž', 'Ÿ'}

var winAnsi = func() map[rune]byte {
	m := map[rune]byte{}
	for i, r := range winAnsiHigh {
		if r != 0 {
			m[r] = byte(0x80 + i)
		}
	}
	return m
}()

func winAnsiRune(c byte) rune {
	switch {
	case c >= 0x20 && c < 0x7f, c >= 0xa0:
		return rune(c)
	case c >= 0x80 && c < 0xa0:
		return winAnsiHigh[c-0x80]
	}
	return 0
}

// Glyph names for WinAnsi codes 32-126, 128-159 and 160-255.
var (
	asciiNames = strings.Fields(`space exclam quotedbl numbersign dollar percent ampersand quotesingle parenleft parenright asterisk plus comma hyphen period slash zero one two three four five six seven eight nine colon semicolon less equal greater question at A B C D E F G H I J K L M N O P Q R S T U V W X Y Z bracketleft backslash bracketright asciicircum underscore grave a b c d e f g h i j k l m n o p q r s t u v w x y z braceleft bar braceright asciitilde`)
	highNames  = strings.Fields(`Euro - quotesinglbase florin quotedblbase ellipsis dagger daggerdbl circumflex perthousand Scaron guilsinglleft OE - Zcaron - - quoteleft quoteright quotedblleft quotedblright bullet endash emdash tilde trademark scaron guilsinglright oe - zcaron Ydieresis`)
	latinNames = strings.Fields(`nbspace exclamdown cent sterling currency yen brokenbar section dieresis copyright ordfeminine guillemotleft logicalnot sfthyphen registered macron degree plusminus twosuperior threesuperior acute mu paragraph periodcentered cedilla onesuperior ordmasculine guillemotright onequarter onehalf threequarters questiondown Agrave Aacute Acircumflex Atilde Adieresis Aring AE Ccedilla Egrave Eacute Ecircumflex Edieresis Igrave Iacute Icircumflex Idieresis Eth Ntilde Ograve Oacute Ocircumflex Otilde Odieresis multiply Oslash Ugrave Uacute Ucircumflex Udieresis Yacute Thorn germandbls agrave aacute acircumflex atilde adieresis aring ae ccedilla egrave eacute ecircumflex edieresis igrave iacute icircumflex idieresis eth ntilde ograve oacute ocircumflex otilde odieresis divide oslash ugrave uacute ucircumflex udieresis yacute thorn ydieresis`)
	glyphNames = func() map[string]string {
		m := map[string]string{"fi": "fi", "fl": "fl", "ff": "ff", "ffi": "ffi", "ffl": "ffl", "dotlessi": "ı", "minus": "−", "hyphen": "-", "space": " ", "nbspace": " ", "sfthyphen": "-", "mu": "µ", "Delta": "∆", "Omega": "Ω", "lozenge": "◊"}
		for i, n := range asciiNames {
			m[n] = string(rune(32 + i))
		}
		for i, n := range highNames {
			if n != "-" {
				m[n] = string(winAnsiHigh[i])
			}
		}
		for i, n := range latinNames {
			if _, ok := m[n]; !ok {
				m[n] = string(rune(160 + i))
			}
		}
		return m
	}()
)

func glyphText(name string) string {
	if s, ok := glyphNames[name]; ok {
		return s
	}
	base, _, _ := strings.Cut(name, ".")
	if s, ok := glyphNames[base]; ok {
		return s
	}
	for _, pre := range []string{"uni", "u"} {
		if strings.HasPrefix(base, pre) && len(base) >= len(pre)+4 {
			if v, err := strconv.ParseUint(base[len(pre):len(pre)+4], 16, 32); err == nil {
				return string(rune(v))
			}
		}
	}
	return ""
}

// Helvetica advance widths for ASCII 32-126 (from the Adobe AFM).
var helvWidths = [95]float64{278, 278, 355, 556, 556, 889, 667, 191, 333, 333, 389, 584, 278, 333, 278, 278,
	556, 556, 556, 556, 556, 556, 556, 556, 556, 556, 278, 278, 584, 584, 584, 556, 1015,
	667, 667, 722, 722, 667, 611, 778, 722, 278, 500, 667, 556, 833, 722, 778, 667, 778, 722, 667, 611, 722, 667, 944, 667, 667, 611,
	278, 278, 278, 469, 556, 333,
	556, 556, 500, 556, 556, 278, 556, 556, 222, 222, 500, 222, 833, 556, 556, 556, 556, 333, 500, 278, 556, 500, 722, 500, 500, 500,
	334, 260, 334, 584}

// Latin-1 letters 0xC0-0xFF mapped to the unaccented letter with similar width.
const latinBase = "AAAAAAACEEEEIIIIDNOOOOOxOUUUUYPsaaaaaaaceeeeiiiidnooooo/ouuuuypy"

func stdWidth(std, text string) float64 {
	if std == "cour" {
		return 600
	}
	r := []rune(text + " ")[0]
	if r >= 0xc0 && r <= 0xff {
		r = rune(latinBase[r-0xc0])
	}
	w := 556.0
	if r >= 32 && r <= 126 {
		w = helvWidths[r-32]
	}
	if std == "times" {
		w *= 0.9
	}
	return w
}

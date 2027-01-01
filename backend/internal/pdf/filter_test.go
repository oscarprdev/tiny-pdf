package pdf

import (
	"bytes"
	"encoding/ascii85"
	"encoding/hex"
	"errors"
	"slices"
	"strings"
	"testing"
)

// encode85 writes data in ASCII85, end marker included.
func encode85(data string) string {
	out := make([]byte, ascii85.MaxEncodedLen(len(data)))
	n := ascii85.Encode(out, []byte(data))
	return string(out[:n]) + "~>"
}

// encodeHex writes data in ASCIIHex, end marker included.
func encodeHex(data string) string { return hex.EncodeToString([]byte(data)) + ">" }

func encodeFlate(data string) string { return string(deflate([]byte(data))) }

// encodings are the ways a test stream is packed. The filters are listed in the
// order they are undone, so encode applies them from last to first.
var encodings = []struct {
	name, filter string
	encode       func(string) string
}{
	{"ASCII85", "/Filter /ASCII85Decode", encode85},
	{"ASCIIHex", "/Filter /ASCIIHexDecode", encodeHex},
	{"ASCII85 over Flate", "/Filter [/ASCII85Decode /FlateDecode]", func(s string) string { return encode85(encodeFlate(s)) }},
	{"ASCIIHex over Flate", "/Filter [/ASCIIHexDecode /FlateDecode]", func(s string) string { return encodeHex(encodeFlate(s)) }},
}

func decodeWith(t *testing.T, data string, parms Object, filters ...Name) ([]byte, error) {
	t.Helper()
	d := &Doc{}
	d.reset()
	list := Array{}
	for _, f := range filters {
		list = append(list, f)
	}
	dict := Dict{"Filter": list}
	if parms != nil {
		dict["DecodeParms"] = parms
	}
	return d.decode(&Stream{Dict: dict, Data: []byte(data)})
}

func TestDecodeASCII85(t *testing.T) {
	zeros := "\x00\x00\x00\x00"
	tests := []struct {
		name, in, want string
		fails          bool
	}{
		{name: "plain", in: "9jqo^~>", want: "Man "},
		{name: "no end marker", in: "9jqo^", want: "Man "},
		{name: "opening marker", in: " \r\n<~9jqo^~>", want: "Man "},
		{name: "z for four zeros", in: "z9jqo^z~>", want: zeros + "Man " + zeros},
		{name: "white-space in a group", in: "9 j\nq\to\r^\f\x00~\n>", want: "Man "},
		{name: "partial last group", in: "9jqo~>", want: "Man"},
		{name: "empty", in: "~>"},
		{name: "nothing at all", in: ""},
		{name: "bytes after the marker", in: "9jqo^~>{}~>", want: "Man "},
		{name: "z inside a group", in: "9jz~>", fails: true},
		{name: "a single digit left over", in: "9jqo^9~>", fails: true},
		{name: "a marker cut short", in: "9jqo^~", want: "Man "},
		{name: "a tilde inside the data", in: "9jqo^~9jqo^~>", fails: true},
		{name: "a byte outside the alphabet", in: "9jqo^{~>", fails: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := decodeWith(t, tt.in, nil, "ASCII85Decode")
			if tt.fails {
				if err == nil || got != nil {
					t.Fatalf("decode = %q, %v, want an error and no data", got, err)
				}
				return
			}
			if err != nil || string(got) != tt.want {
				t.Fatalf("decode = %q, %v, want %q", got, err, tt.want)
			}
		})
	}
}

func TestDecodeASCIIHex(t *testing.T) {
	tests := []struct {
		name, in, want string
		fails          bool
	}{
		{name: "plain", in: "48656c6c6f>", want: "Hello"},
		{name: "white-space", in: " 48 65\r\n6c\t6c\f6\x00f >", want: "Hello"},
		{name: "both letter cases", in: "4a4A6b6B>", want: "JJkk"},
		{name: "bytes after the marker", in: "4865>zz>", want: "He"},
		{name: "odd final digit", in: "486>", want: "H\x60"},
		{name: "one digit", in: "7>", want: "\x70"},
		{name: "no end marker", in: "4865", want: "He"},
		{name: "empty", in: ">"},
		{name: "nothing at all", in: ""},
		{name: "a byte that is no digit", in: "48g5>", fails: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := decodeWith(t, tt.in, nil, "ASCIIHexDecode")
			if tt.fails {
				if err == nil || got != nil {
					t.Fatalf("decode = %q, %v, want an error and no data", got, err)
				}
				return
			}
			if err != nil || string(got) != tt.want {
				t.Fatalf("decode = %q, %v, want %q", got, err, tt.want)
			}
		})
	}
}

func TestDecodeFilterChains(t *testing.T) {
	const text = "abcdefgh"
	// Two rows of four columns, each after its PNG filter type (none).
	rows := "\x00abcd\x00efgh"
	predictor := Dict{"Predictor": 12, "Columns": 4}
	tests := []struct {
		name    string
		in      string
		parms   Object
		filters []Name
	}{
		{"abbreviated ASCII85", encode85(text), nil, []Name{"A85"}},
		{"abbreviated ASCIIHex", encodeHex(text), nil, []Name{"AHx"}},
		{"ASCII85 then Flate", encode85(encodeFlate(text)), nil, []Name{"ASCII85Decode", "FlateDecode"}},
		{"ASCIIHex then Flate", encodeHex(encodeFlate(text)), nil, []Name{"ASCIIHexDecode", "FlateDecode"}},
		{"Flate then ASCII85", encodeFlate(encode85(text)), nil, []Name{"FlateDecode", "ASCII85Decode"}},
		{"Flate then ASCIIHex", encodeFlate(encodeHex(text)), nil, []Name{"FlateDecode", "ASCIIHexDecode"}},
		{"ASCII85 then ASCIIHex", encode85(encodeHex(text)), nil, []Name{"ASCII85Decode", "ASCIIHexDecode"}},
		{"ASCIIHex then ASCII85", encodeHex(encode85(text)), nil, []Name{"ASCIIHexDecode", "ASCII85Decode"}},
		{"one predictor dictionary", encode85(encodeFlate(rows)), predictor, []Name{"ASCII85Decode", "FlateDecode"}},
		{"predictor by position", encodeHex(encodeFlate(rows)), Array{nil, predictor}, []Name{"ASCIIHexDecode", "FlateDecode"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := decodeWith(t, tt.in, tt.parms, tt.filters...)
			if err != nil || string(got) != text {
				t.Fatalf("decode = %q, %v, want %q", got, err, text)
			}
		})
	}
	if _, err := decodeWith(t, encode85("xx"), nil, "ASCII85Decode", "LZWDecode"); err == nil {
		t.Error("a chain with LZW should not decode")
	}
}

// removalPDF is two pages that share one resource list. The first draws in two
// content streams and through a drawing that borrows the list; the second draws
// what the first does not use. Every stream is packed.
func removalPDF(filter string, encode func(string) string) []byte {
	stream := func(dict, content string) string { return streamObj(dict+" "+filter, encode(content)) }
	form := "/Type /XObject /Subtype /Form /BBox [0 0 1 1]"
	return buildPDF("",
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R 4 0 R] /Count 2 /Resources << /XObject << /Outer 7 0 R /Inner 8 0 R /Other 9 0 R >> >> >>",
		"<< /Type /Page /Parent 2 0 R /Contents [5 0 R 6 0 R] >>",
		"<< /Type /Page /Parent 2 0 R /Contents 10 0 R >>",
		stream("", "(KEPT-FIRST) Tj"),
		stream("", "/Outer Do (KEPT-SECOND) Tj"),
		stream(form, "/Inner Do (KEPT-OUTER) Tj"),
		stream(form, "(KEPT-INNER) Tj"),
		stream(form, "(LEFT-DRAWING) Tj"),
		stream("", "/Other Do (LEFT-PAGE) Tj"),
	)
}

func TestTakingPagesOfEncodedStreams(t *testing.T) {
	kept := []string{"KEPT-FIRST", "KEPT-SECOND", "KEPT-OUTER", "KEPT-INNER"}
	left := []string{"LEFT-DRAWING", "LEFT-PAGE"}
	ways := map[string]func(*testing.T, []byte) ([]byte, error){
		"organize": func(t *testing.T, src []byte) ([]byte, error) {
			return mustOpen(t, src).Organize(pick(0))
		},
		"extract": func(t *testing.T, src []byte) ([]byte, error) {
			return mustOpen(t, src).ExtractPages([]int{0})
		},
		"remove a part": func(t *testing.T, src []byte) ([]byte, error) {
			split, err := mustOpen(t, src).SplitPart(0, "a.pdf")
			if err != nil {
				return nil, err
			}
			return mustOpen(t, split).RemovePart(1)
		},
	}
	for _, e := range encodings {
		for way, take := range ways {
			t.Run(e.name+"/"+way, func(t *testing.T) {
				src := removalPDF(e.filter, e.encode)
				all := slices.Concat(kept, left)
				if got := mentioned(t, src, all...); len(got) != len(all) {
					t.Fatalf("the source holds %q, want all of %q", got, all)
				}
				out, err := take(t, src)
				if err != nil {
					t.Fatal(err)
				}
				if got := mentioned(t, out, left...); got != nil {
					t.Errorf("should not be in the file: %q", got)
				}
				if got := mentioned(t, out, kept...); len(got) != len(kept) {
					t.Errorf("in the file: %q, want all of %q", got, kept)
				}
				d := mustOpen(t, out)
				if n := d.PageCount(); n != 1 {
					t.Fatalf("%d pages", n)
				}
				if c := pageContent(t, d, 0); !strings.Contains(c, "KEPT-FIRST") || !strings.Contains(c, "KEPT-SECOND") {
					t.Errorf("the page holds %q", c)
				}
			})
		}
	}
}

// Picture data may hold what looks like the end of an inline image, and the
// marker of its encoding may touch the operator that closes it.
func TestInlineImagesInASCII(t *testing.T) {
	tests := map[string]string{
		"EI in ASCII85 data":     "BI /W 1 /F /A85 ID 9jqo^\nEI( 9jqo~> EI",
		"EI after the marker":    "BI /W 1 /F /A85 ID 9jqo^~>EI",
		"full ASCII85 name":      "BI /Filter /ASCII85Decode ID 9jqo^\nEI( ~>\nEI",
		"first of a list":        "BI /F [/A85 /Fl] ID 9jqo^\nEI( ~> EI",
		"EI after the hex end":   "BI /W 1 /F /AHx ID 4142>EI",
		"full ASCIIHex name":     "BI /Filter [/ASCIIHexDecode] ID 41 42> EI",
		"something after marker": "BI /F /AHx ID 41>00 EI",
	}
	for name, picture := range tests {
		t.Run(name, func(t *testing.T) {
			ops := parseContent([]byte(picture + "\n/X Do"))
			if len(ops) != 2 || ops[0].name != "BI" || ops[1].name != "Do" {
				t.Fatalf("ops = %+v", ops)
			}
			if string(ops[0].raw) != picture {
				t.Errorf("raw = %q", ops[0].raw)
			}
			if n := openMarks([]byte("/T BMC " + picture + " EMC")); n != 0 {
				t.Errorf("%d marks left open", n)
			}
		})
	}
	t.Run("no end marker", func(t *testing.T) {
		ops := parseContent([]byte("BI /F /AHx ID 4142 EI /X Do"))
		if len(ops) != 1 {
			t.Fatalf("ops = %+v", ops)
		}
	})
}

func TestTakingAPageWithAnInlineImageInASCII(t *testing.T) {
	src := buildPDF("",
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R 4 0 R] /Count 2 /Resources << /XObject << /Kept 6 0 R >> >> >>",
		"<< /Type /Page /Parent 2 0 R /Contents 5 0 R >>",
		"<< /Type /Page /Parent 2 0 R >>",
		streamObj("", "BI /W 1 /H 1 /F /A85 ID 9jqo^\nEI( 9jqo~> EI\n/Kept Do"),
		streamObj("/Type /XObject /Subtype /Form /BBox [0 0 1 1]", "(KEPT-DRAWING) Tj"),
	)
	out := organize(t, src, pick(0)...)
	if got := mentioned(t, out, "KEPT-DRAWING"); got == nil {
		t.Error("the drawing of the kept page is gone")
	}
}

func TestImageReturnsAJPEGBehindOtherFilters(t *testing.T) {
	const jpeg = "\xff\xd8 not really a picture \xff\xd9"
	image := func(filter, data string) ([]byte, string, error) {
		d := mustOpen(t, buildPDF("",
			"<< /Type /Catalog /Pages 2 0 R >>",
			"<< /Type /Pages /Kids [] /Count 0 >>",
			streamObj("/Type /XObject /Subtype /Image /Filter "+filter, data),
		))
		return d.Image(3)
	}
	for name, tt := range map[string]struct{ filter, data string }{
		"alone":    {"/DCTDecode", jpeg},
		"ASCII85":  {"[/ASCII85Decode /DCTDecode]", encode85(jpeg)},
		"ASCIIHex": {"[/AHx /DCT]", encodeHex(jpeg)},
		"Flate":    {"[/FlateDecode /DCTDecode]", encodeFlate(jpeg)},
	} {
		t.Run(name, func(t *testing.T) {
			got, kind, err := image(tt.filter, tt.data)
			if err != nil || kind != "image/jpeg" || !bytes.Equal(got, []byte(jpeg)) {
				t.Fatalf("image = %q, %q, %v", got, kind, err)
			}
		})
	}
	if _, _, err := image("[/ASCII85Decode /DCTDecode]", "{~>"); !errors.Is(err, ErrUnsupportedImage) {
		t.Errorf("malformed data: %v", err)
	}
}

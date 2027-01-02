package pdf

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
)

func TestParserRefusesDeepNesting(t *testing.T) {
	for name, src := range map[string]string{
		"arrays":       strings.Repeat("[", 1<<20),
		"dictionaries": strings.Repeat("<</a ", 1<<20),
	} {
		t.Run(name, func(t *testing.T) {
			p := &parser{b: []byte(src)}
			if _, err := p.parse(); !errors.Is(err, errTooDeep) {
				t.Errorf("parse = %v, want errTooDeep", err)
			}
		})
	}
}

func TestDecodeRefusesAStreamThatInflatesTooFar(t *testing.T) {
	bomb := deflate(make([]byte, maxInflated+1))
	d := &Doc{}
	d.reset()
	_, err := d.decode(&Stream{Dict: Dict{"Filter": Name("FlateDecode")}, Data: bomb})
	if !errors.Is(err, errTooBig) {
		t.Fatalf("decode = %v, want errTooBig", err)
	}
	out, err := d.decode(&Stream{Dict: Dict{"Filter": Name("FlateDecode")}, Data: deflate([]byte("small"))})
	if err != nil || !bytes.Equal(out, []byte("small")) {
		t.Fatalf("decode = %q, %v", out, err)
	}
}

func TestDecodeRefusesAnASCIIStreamThatExpandsTooFar(t *testing.T) {
	d := &Doc{}
	d.reset()
	// Each z stands for four bytes.
	data := bytes.Repeat([]byte{'z'}, maxInflated/4+1)
	out, err := d.decode(&Stream{Dict: Dict{"Filter": Name("ASCII85Decode")}, Data: data})
	if !errors.Is(err, errTooBig) || out != nil {
		t.Fatalf("decode = %d bytes, %v, want errTooBig", len(out), err)
	}
}

// Streams that read a lot and give little count for what they read, as one may
// be listed endlessly.
func TestPageLimitCountsTheWorkOfDecoding(t *testing.T) {
	blank := strings.Repeat(" ", 1<<20)
	times := maxContent/len(blank) + 1
	for name, stream := range map[string]string{
		"nothing comes out": streamObj("/Filter /ASCIIHexDecode", blank+">"),
		"a step in between": streamObj("/Filter [/FlateDecode /ASCIIHexDecode]", string(deflate([]byte(blank)))),
		"the stream fails":  streamObj("/Filter /ASCIIHexDecode", blank+"x"),
	} {
		t.Run(name, func(t *testing.T) {
			src := buildPDF("",
				"<< /Type /Catalog /Pages 2 0 R >>",
				"<< /Type /Pages /Kids [3 0 R 4 0 R] /Count 2 >>",
				"<< /Type /Page /Parent 2 0 R /Contents ["+strings.Repeat("5 0 R ", times)+"6 0 R] >>",
				"<< /Type /Page /Parent 2 0 R >>",
				stream,
				streamObj("", "(LAST) Tj"),
			)
			d := mustOpen(t, src)
			if bytes.Contains(d.content(d.pages()[0]), []byte("LAST")) {
				t.Error("content went on past the limit")
			}
			if _, err := d.Organize(pick(0)); !errors.Is(err, ErrInseparable) {
				t.Errorf("organize = %v, want ErrInseparable", err)
			}
		})
	}
}

func TestWatermarkCountsTheWorkOfDecoding(t *testing.T) {
	blank := strings.Repeat(" ", 1<<20)
	src := buildPDF("",
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /Contents ["+strings.Repeat("4 0 R ", maxContent/len(blank)+1)+"] >>",
		streamObj("/Filter /ASCIIHexDecode", blank+">"),
	)
	_, err := mustOpen(t, src).Watermark(context.Background(), textStamp(t, "x"), middle, 50<<20)
	if !errors.Is(err, ErrTooMuchToMark) {
		t.Errorf("err = %v", err)
	}
}

func TestFormValueThatContainsItself(t *testing.T) {
	d := openSource(t, `%PDF-1.7
1 0 obj <</Type/Catalog/Pages 2 0 R/AcroForm<</Fields[3 0 R]>>>> endobj
2 0 obj <</Type/Pages/Kids[]>> endobj
3 0 obj <</FT/Tx/T(a)/V 4 0 R>> endobj
4 0 obj [4 0 R] endobj
trailer <</Root 1 0 R>>
%%EOF`)
	if fields := d.Fields(); len(fields) != 1 || fields[0].Value != "" {
		t.Fatalf("fields = %+v", fields)
	}
}

func openSource(t *testing.T, src string) *Doc {
	t.Helper()
	d, err := Open([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestParserRefusesAStringThatNeverCloses(t *testing.T) {
	for _, src := range []string{"(abc", "(abc\\", "<616263", "[1 (abc"} {
		p := &parser{b: []byte(src)}
		if o, err := p.parse(); !errors.Is(err, errUnterminated) {
			t.Errorf("parse(%q) = %v, %v, want errUnterminated", src, o, err)
		}
	}
	// Content keeps what came before and stops there instead of retrying.
	ops := parseContent([]byte("q " + strings.Repeat("(", 1<<20)))
	if len(ops) != 1 || ops[0].name != "q" {
		t.Fatalf("ops = %d", len(ops))
	}
}

// A table that says it has more entries than the file could hold, starting
// with a character the tokenizer can't step over.
func TestXrefCountIsNotTrusted(t *testing.T) {
	for name, table := range map[string]string{
		"more entries than bytes":  "0 100000\n(\n",
		"an entry that is no word": "0 5\n(\n" + strings.Repeat(" ", 64),
	} {
		t.Run(name, func(t *testing.T) {
			d := &Doc{data: []byte("%PDF-1.4\nxref\n" + table + "startxref\n9\n%%EOF\n")}
			d.reset()
			if _, _, err := d.readXref(9); err == nil {
				t.Error("readXref took the table")
			}
			if len(d.xref) > 0 {
				t.Errorf("%d entries made out of a %d byte file", len(d.xref), len(d.data))
			}
		})
	}
}

// The same range over and over costs time without filling the map any further.
func TestRepeatedFontRangesStopAtALimit(t *testing.T) {
	t.Run("widths", func(t *testing.T) {
		d := &Doc{}
		d.reset()
		w := Array{0, 65535, 100, 0, 65535, 200, 0, 65535, 300}
		f := d.loadFont(Dict{"Subtype": Name("Type0"), "DescendantFonts": Array{Dict{"W": w}}})
		if f.widths[0] == 300 {
			t.Error("every repeated range was applied")
		}
	})
	t.Run("bfrange", func(t *testing.T) {
		m, _ := parseCMap([]byte("3 beginbfrange <0000> <FFFF> <0041> <0000> <FFFF> <0061> <0000> <FFFF> <0391> endbfrange"))
		if m[0] == "\u0391" {
			t.Error("every repeated range was applied")
		}
	})
	t.Run("long destination", func(t *testing.T) {
		m, _ := parseCMap([]byte("1 beginbfrange <0000> <00FF> <" + strings.Repeat("0041", 4096) + "> endbfrange"))
		if len(m[0]) > 512 {
			t.Errorf("each code keeps %d bytes of text", len(m[0]))
		}
	})
}

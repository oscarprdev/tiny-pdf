package pdf

import (
	"bytes"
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

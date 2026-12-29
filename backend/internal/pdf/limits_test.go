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

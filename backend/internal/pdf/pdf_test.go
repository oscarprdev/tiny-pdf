package pdf

import (
	"bytes"
	"reflect"
	"testing"
)

func fieldMap(t *testing.T, data []byte) map[string]Field {
	t.Helper()
	d, err := Open(data)
	if err != nil {
		t.Fatal(err)
	}
	m := map[string]Field{}
	for _, f := range d.Fields() {
		m[f.Name] = f
	}
	return m
}

func TestParseValues(t *testing.T) {
	cases := map[string]Object{
		`(a\(b\)c\\ \101\n)`:   String("a(b)c\\ A\n"),
		`(nested (parens) ok)`: String("nested (parens) ok"),
		`<48 656C6C6F7>`:       String("Hellop"),
		`/A#20B`:               Name("A B"),
		`[1 -2 3.5 4 0 R /N]`:  Array{1, -2, 3.5, Ref{4, 0}, Name("N")},
		`<</K [true null] /S (x)>>`: Dict{
			"K": Array{true, nil},
			"S": String("x"),
		},
	}
	for src, want := range cases {
		p := &parser{b: []byte(src)}
		got, err := p.parse()
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%s: got %#v (%v), want %#v", src, got, err, want)
		}
	}
}

func TestTextRoundTrip(t *testing.T) {
	for _, s := range []string{"plain", "Café", "✓ done — 日本"} {
		if got := decodeText(encodeText(s)); got != s {
			t.Errorf("round trip %q = %q", s, got)
		}
	}
}

func TestReadAndFill(t *testing.T) {
	for _, compressed := range []bool{false, true} {
		src := Sample(compressed)
		fields := fieldMap(t, src)
		want := map[string]Field{
			"name":       {Name: "name", Type: "text", Value: "Ada Lovelace"},
			"email":      {Name: "email", Type: "text"},
			"notes":      {Name: "notes", Type: "text", Value: "Edit me on the right (and watch the PDF)", Multiline: true},
			"newsletter": {Name: "newsletter", Type: "checkbox", Value: "Off", Options: []string{"Yes"}},
			"plan":       {Name: "plan", Type: "radio", Value: "basic", Options: []string{"basic", "pro"}},
			"country":    {Name: "country", Type: "choice", Value: "Spain", Options: []string{"Spain", "France", "Portugal", "Italy"}},
		}
		if !reflect.DeepEqual(fields, want) {
			t.Fatalf("compressed=%v fields:\n got %+v\nwant %+v", compressed, fields, want)
		}

		d, _ := Open(src)
		out, err := d.Fill(map[string]string{
			"name": "Grace Hopper", "notes": "Line one\nCafé ✓", "newsletter": "true",
			"plan": "pro", "country": "France", "unknown": "x",
		})
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.HasPrefix(out, src) {
			t.Fatal("update must append to the original bytes")
		}
		got := fieldMap(t, out)
		for name, v := range map[string]string{"name": "Grace Hopper", "notes": "Line one\nCafé ✓", "newsletter": "Yes", "plan": "pro", "country": "France", "email": ""} {
			if got[name].Value != v {
				t.Errorf("compressed=%v %s = %q, want %q", compressed, name, got[name].Value, v)
			}
		}

		// A second update chains onto the first through /Prev.
		d2, _ := Open(out)
		out2, err := d2.Fill(map[string]string{"email": "grace@navy.mil", "newsletter": "Off"})
		if err != nil {
			t.Fatal(err)
		}
		got = fieldMap(t, out2)
		if got["email"].Value != "grace@navy.mil" || got["newsletter"].Value != "Off" || got["name"].Value != "Grace Hopper" {
			t.Errorf("compressed=%v second update: %+v", compressed, got)
		}

		// No changes means no new bytes.
		d3, _ := Open(out2)
		same, _ := d3.Fill(map[string]string{"email": "grace@navy.mil"})
		if !bytes.Equal(same, out2) {
			t.Error("unchanged values should not grow the file")
		}
	}
}

func TestReconstructBrokenXref(t *testing.T) {
	src := Sample(false)
	broken := bytes.Replace(src, []byte("startxref\n"), []byte("startxref\n9"), 1)
	if f := fieldMap(t, broken); f["name"].Value != "Ada Lovelace" {
		t.Fatalf("reconstruct failed: %+v", f)
	}
}

func TestRejectsEncryptedAndJunk(t *testing.T) {
	if _, err := Open([]byte("hello")); err == nil {
		t.Error("junk should fail")
	}
	enc := bytes.Replace(Sample(false), []byte("/Root 1 0 R"), []byte("/Root 1 0 R /Encrypt << >>"), 1)
	if _, err := Open(enc); err != ErrEncrypted {
		t.Errorf("want ErrEncrypted, got %v", err)
	}
	// Rebuilt by scanning, and still known to be encrypted.
	stream := []byte("%PDF-1.7\n1 0 obj <</Type/Catalog/Pages 2 0 R>>\nendobj\n2 0 obj <</Type/Pages/Kids[]/Count 0>>\nendobj\n" +
		"3 0 obj <</Type/XRef/Root 1 0 R/Encrypt 4 0 R/W[1 1 1]/Size 4/Length 1>>\nstream\nx\nendstream\nendobj\n")
	for name, data := range map[string][]byte{
		"a table, no startxref":                  bytes.Replace(enc, []byte("startxref"), []byte("startxxxx"), 1),
		"a table, no startxref, no catalog":      bytes.Replace(bytes.Replace(enc, []byte("startxref"), []byte("startxxxx"), 1), []byte("/Root 1 0 R"), []byte("/Root 999 0 R"), 1),
		"a stream, no startxref":                 stream,
		"a stream, startxref in the wrong place": append(bytes.Clone(stream), "startxref\n5\n%%EOF\n"...),
	} {
		if _, err := Open(data); err != ErrEncrypted {
			t.Errorf("%s: want ErrEncrypted, got %v", name, err)
		}
	}
	if _, err := Open(bytes.Replace(stream, []byte("/Encrypt 4 0 R"), nil, 1)); err != nil {
		t.Errorf("the same stream, not encrypted: %v", err)
	}
	// The catalog can't be resolved, as when it is in an encrypted object stream.
	hidden := bytes.Replace(Sample(false), []byte("/Root 1 0 R"), []byte("/Root 999 0 R /Encrypt << >>"), 1)
	for name, data := range map[string][]byte{
		"a catalog to be found by scanning": hidden,
		"no catalog to be found":            bytes.Replace(hidden, []byte("/Catalog"), []byte("/Cat4log"), 1),
	} {
		if _, err := Open(data); err != ErrEncrypted {
			t.Errorf("%s: want ErrEncrypted, got %v", name, err)
		}
	}
}

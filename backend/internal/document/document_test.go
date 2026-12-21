package document

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"strings"
	"testing"
)

func TestValidate(t *testing.T) {
	text := []Run{{Text: "hi"}}
	tests := []struct {
		name string
		doc  Document
		ok   bool
	}{
		{"paragraph", Document{Blocks: []Block{{Kind: Paragraph, Runs: text}}}, true},
		{"headings", Document{Blocks: []Block{{Kind: Heading1}, {Kind: Heading2}, {Kind: Heading3}}}, true},
		{"image", Document{Blocks: []Block{{Kind: Image, Image: "12.png", Width: 10, Height: 5}}}, true},
		{"unknown kind", Document{Blocks: []Block{{Kind: "script"}}}, false},
		{"image with a path", Document{Blocks: []Block{{Kind: Image, Image: "../x.png", Width: 1, Height: 1}}}, false},
		{"image without size", Document{Blocks: []Block{{Kind: Image, Image: "1.jpg"}}}, false},
		{"text naming an image", Document{Blocks: []Block{{Kind: Paragraph, Image: "1.png"}}}, false},
		{"too many blocks", Document{Blocks: make([]Block, MaxBlocks+1)}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for i := range tt.doc.Blocks {
				if tt.doc.Blocks[i].Kind == "" {
					tt.doc.Blocks[i].Kind = Paragraph
				}
			}
			if err := tt.doc.Validate(); (err == nil) != tt.ok {
				t.Fatalf("Validate() = %v, want ok=%v", err, tt.ok)
			}
		})
	}
}

// unzip returns the parts of a docx by name.
func unzip(t *testing.T, data []byte) map[string]string {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, f := range zr.File {
		rc, _ := f.Open()
		b, _ := io.ReadAll(rc)
		rc.Close()
		out[f.Name] = string(b)
	}
	return out
}

func wellFormed(t *testing.T, name, content string) {
	t.Helper()
	dec := xml.NewDecoder(strings.NewReader(content))
	for {
		if _, err := dec.Token(); err == io.EOF {
			return
		} else if err != nil {
			t.Fatalf("%s is not well-formed XML: %v", name, err)
		}
	}
}

func TestDocxExport(t *testing.T) {
	d := &Document{Blocks: []Block{
		{Kind: Heading1, Runs: []Run{{Text: "Annual report"}}},
		{Kind: Paragraph, Runs: []Run{
			{Text: "Plain, "}, {Text: "bold", Bold: true}, {Text: " and "}, {Text: "both", Italic: true, Underline: true},
			{Text: " <&> name\tcol\nnext\x01end"},
		}},
		{Kind: Image, Image: "7.png", Width: 900, Height: 450}, // wider than the page
		{Kind: Image, Image: "8.png", Width: 10, Height: 10},   // cannot be read
	}}
	png := []byte("\x89PNG not really")
	data, err := Docx{}.Export(d, func(name string) ([]byte, error) {
		if name == "7.png" {
			return png, nil
		}
		return nil, errors.New("gone")
	})
	if err != nil {
		t.Fatal(err)
	}
	parts := unzip(t, data)
	for _, name := range []string{"[Content_Types].xml", "_rels/.rels", "word/document.xml", "word/styles.xml", "word/_rels/document.xml.rels"} {
		if parts[name] == "" {
			t.Fatalf("%s is missing; parts = %v", name, keys(parts))
		}
		wellFormed(t, name, parts[name])
	}
	doc := parts["word/document.xml"]
	for _, want := range []string{
		`<w:pStyle w:val="Heading1"/>`, "Annual report",
		"<w:b/>", "<w:i/>", `<w:u w:val="single"/>`,
		"&lt;&amp;&gt; name", "<w:tab/>", "<w:br/>",
	} {
		if !strings.Contains(doc, want) {
			t.Errorf("document.xml lacks %q", want)
		}
	}
	if strings.Contains(doc, "\x01") {
		t.Error("a control character reached the XML")
	}
	// The wide image is scaled to the page width, the unreadable one is left out.
	if !strings.Contains(doc, `cx="5727700"`) || !strings.Contains(doc, `cy="2863850"`) {
		t.Errorf("image size not fitted to the page: %s", doc)
	}
	if strings.Count(doc, "<w:drawing>") != 1 {
		t.Errorf("drawings = %d, want 1", strings.Count(doc, "<w:drawing>"))
	}
	if parts["word/media/7.png"] != string(png) {
		t.Error("the image is not in word/media")
	}
	if !strings.Contains(parts["word/_rels/document.xml.rels"], `Id="rId2"`) {
		t.Error("the image has no relationship")
	}
}

func TestDocxOfNothingStillHasAParagraph(t *testing.T) {
	data, err := Docx{}.Export(&Document{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	doc := unzip(t, data)["word/document.xml"]
	wellFormed(t, "document.xml", doc)
	if !strings.Contains(doc, "<w:p/>") {
		t.Fatalf("document.xml = %s", doc)
	}
}

func TestDocxSameImageTwice(t *testing.T) {
	d := &Document{Blocks: []Block{
		{Kind: Image, Image: "3.jpg", Width: 50, Height: 50},
		{Kind: Image, Image: "3.jpg", Width: 50, Height: 50},
	}}
	data, err := Docx{}.Export(d, func(string) ([]byte, error) { return []byte("jpeg"), nil })
	if err != nil {
		t.Fatal(err)
	}
	parts := unzip(t, data)
	if n := strings.Count(parts["word/_rels/document.xml.rels"], "media/3.jpg"); n != 1 {
		t.Fatalf("the image is related %d times, want once", n)
	}
	wellFormed(t, "document.xml", parts["word/document.xml"])
}

func keys(m map[string]string) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	return out
}

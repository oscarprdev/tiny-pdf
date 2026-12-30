package document

import (
	"errors"
	"strings"
	"testing"
)

func TestHTMLIsOnePageWithEverythingInIt(t *testing.T) {
	d := &Document{Blocks: []Block{
		{Kind: Heading1, Runs: []Run{{Text: "Año & más"}}},
		{Kind: Paragraph, Runs: []Run{{Text: "one\ttwo "}, {Text: "both", Bold: true, Italic: true}, {Text: " line", Underline: true}}},
		{Kind: Image, Image: "7.jpg", Width: 72, Height: 72},
		{Kind: Image, Image: "8.png", Width: 72, Height: 72},
		{Kind: Paragraph, Runs: []Run{{Text: `<script>alert(1)</script><img src="http://x/">`}}},
	}}
	got := string(HTML(d, `a</title><script>`, func(name string) ([]byte, error) {
		if name == "8.png" {
			return nil, errors.New("gone")
		}
		return []byte("jpg"), nil
	}))
	for _, want := range []string{
		"<!doctype html>\n", `<meta charset="utf-8">`, "<h1>Año &amp; más</h1>",
		"<p>one\ttwo <b><i>both</i></b><u> line</u></p>",
		`<img alt="" width="96" src="data:image/jpeg;base64,anBn">`,
		"<p>&lt;script&gt;alert(1)&lt;/script&gt;&lt;img src=&#34;http://x/&#34;&gt;</p>",
		"<title>a&lt;/title&gt;&lt;script&gt;</title>",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in\n%s", want, got)
		}
	}
	if n := strings.Count(got, "<img"); n != 1 {
		t.Errorf("%d pictures", n)
	}
	if strings.Contains(got, "<script") {
		t.Error("a script got in")
	}
}

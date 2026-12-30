package document

import (
	"errors"
	"slices"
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
	page, err := HTML(d, `a</title><script>`, func(name string) ([]byte, error) {
		if name == "8.png" {
			return nil, errors.New("gone")
		}
		return []byte("jpg"), nil
	}, 10_000)
	if err != nil {
		t.Fatal(err)
	}
	got := string(page)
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

// The same picture on every page is in the file each time, up to a point.
func TestHTMLStopsWhenItIsTooLarge(t *testing.T) {
	logo := Block{Kind: Image, Image: "7.jpg", Width: 72, Height: 72}
	long := Block{Kind: Paragraph, Runs: []Run{{Text: strings.Repeat("&", 30_000)}}}
	for name, blocks := range map[string][]Block{"pictures": slices.Repeat([]Block{logo}, 1000), "text": {long}, "text and more": {long, logo}} {
		asked := 0
		_, err := HTML(&Document{Blocks: blocks}, "a", func(string) ([]byte, error) {
			asked++
			return make([]byte, 3000), nil
		}, 100_000)
		if err != ErrTooLarge || asked > 25 {
			t.Errorf("%s: %v after %d pictures", name, err, asked)
		}
	}
}

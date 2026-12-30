package api

import (
	"strings"
	"testing"
)

// inner is what cleanHTML makes of a piece of a page.
func inner(page string) string {
	out := string(cleanHTML(page))
	_, out, _ = strings.Cut(out, "</style></head>")
	return strings.TrimSuffix(out, "</body></html>")
}

func TestAPageKeepsItsTextAndLooks(t *testing.T) {
	const dot = "data:image/png;base64,iVBORw0KGgo="
	for page, want := range map[string]string{
		`<html><head><title>T</title></head><body bgcolor="#eee"><p>año &amp; m&aacute;s</p></body></html>`: `<body bgcolor="#eee"><p>año &amp; más</p>`,
		`<TABLE Border=1><tr><td colspan='2'>a</td></tr></TABLE>`:                                           `<body><table border="1"><tr><td colspan="2">a</td></tr></table>`,
		`<section><strong>a</strong> <em>b</em></section>`:                                                  `<body><div><b>a</b> <i>b</i></div>`,
		`<p style="color: red; margin: 1em">a</p>`:                                                          `<body><p style="color: red; margin: 1em">a</p>`,
		`<a href="https://x.org/?a=1&amp;b=2">a</a>`:                                                        `<body><a href="https://x.org/?a=1&amp;b=2">a</a>`,
		`<img width=9 src="` + dot + `" alt="a dot">`:                                                       `<body><img width="9" src="` + dot + `">`,
		`<p>1 < 2 &lt;b&gt; & 3</p>`:                                                                        `<body><p>1 &lt; 2 &lt;b&gt; &amp; 3</p>`,
		`a<br/>b<hr>`:                                                                                       `<body>a<br>b<hr>`,
		`<unknown>text</unknown><noscript>shown</noscript>`:                                                 `<body>textshown`,
		`a<script>alert("<p>")</script>b<!-- <p>no</p> -->c<!-- never closed`:                               `<body>abc`,
	} {
		if got := inner(page); got != want {
			t.Errorf("%s\n = %s\nwant %s", page, got, want)
		}
	}
	if got := string(cleanHTML("<style>p { color: rgb(1, 2, 3) }</style>")); !strings.Contains(got, "<style>p { color: rgb(1, 2, 3) }") {
		t.Errorf("styles: %s", got)
	}
}

// However it is written, nothing that is left names another file.
func TestAPageNamesNoOtherFile(t *testing.T) {
	const there = "file:///usr/share/secret"
	for _, page := range []string{
		`<img src="FILE">`, `<img src=FILE>`, `<IMG SRC = 'FILE'>`, `<img/src="FILE"/>`, `<img src="&#102;ile:///usr/share/secret">`,
		`<img src="data:image/svg+xml;base64,AAAA" x="FILE">`, `<img src="data:image/png;base64,AA" srcset="FILE">`, `<img src="data:image/png,FILE">`,
		"<img\nsrc\n=\n\"FILE\">", `<img alt=">" src="FILE">`, `<img lowsrc="FILE" dynsrc="FILE" longdesc="FILE">`, `<img src="x" src="FILE">`,
		`<body background="FILE">`, `<table background="FILE"><tr><td background="FILE">x</td></tr></table>`,
		`<link rel="stylesheet" href="FILE">`, `<base href="FILE">`, `<meta http-equiv="refresh" content="0;url=FILE">`,
		`<iframe src="FILE"></iframe>`, `<frameset><frame src="FILE"></frameset>`, `<object data="FILE"></object>`, `<embed src="FILE">`, `<applet code="FILE"></applet>`,
		`<video src="FILE" poster="FILE"><source src="FILE"></video>`, `<input type="image" src="FILE">`, `<svg><image href="FILE"/></svg>`,
		`<p style="background: url(FILE)">x</p>`, `<p style="background: URL ( 'FILE' )">x</p>`, `<p style="background: u\72l(FILE)">x</p>`, `<p style="background: u/**/rl(FILE)">x</p>`,
		`<p style="background: &#117;rl(FILE)">x</p>`, `<p style="list-style-image: image-set('FILE' 1x)">x</p>`,
		`<style>@import "FILE"; @im\port "FILE"; p { background: url("FILE") } @font-face { src: url(FILE) }</style>`,
		`<style><!-- p { background: url(FILE) } --></style>`, `<a href="FILE">x</a>`, `<a href=" FILE">x</a>`, `<p id="x" onclick="FILE">x</p>`,
		`<section style="background: url(FILE)" background="FILE">x</section>`,
	} {
		got := string(cleanHTML(strings.ReplaceAll(page, "FILE", there)))
		for _, bad := range []string{"src=", "url(", "background=", "@import", "<link", "<base", "<iframe", "<object", "<embed", "http-equiv", "onclick", "href="} {
			if strings.Contains(strings.ToLower(got), bad) && !(bad == "src=" && strings.Contains(got, `src="data:image/png;base64,AA"`)) {
				t.Errorf("%s\n leaves %s in %s", page, bad, got)
			}
		}
		if strings.Contains(got, `="`+there) {
			t.Errorf("%s\n = %s", page, got)
		}
	}
	// What looks like a tag in the text or in an attribute doesn't become one.
	if got := inner(`<p id="&quot;&gt;&lt;img src=x&gt;">&lt;img src="x"&gt;</p>`); strings.Contains(got, "<img") {
		t.Errorf("a tag came out: %s", got)
	}
}

func TestTheLettersOfAPage(t *testing.T) {
	for page, want := range map[string]string{
		"<p>año</p>": "<p>año</p>", "\ufeff<p>año</p>": "<p>año</p>", `<meta charset="iso-8859-1"><p>año</p>`: `<meta charset="iso-8859-1"><p>año</p>`,
		"<p>a\xf1o \x80 \x93</p>": "<p>año € “</p>", "<meta charset=windows-1252><p>a\xf1o</p>": "<meta charset=windows-1252><p>año</p>",
		`<META content="text/html; CHARSET=Shift_JIS"><p>` + "\x93\xfa</p>": "", "<p>\x00</p>": "", "words, 1 < 2": "",
	} {
		if got, err := readHTML([]byte(page)); got != want || (err != nil) != (want == "") {
			t.Errorf("%q = %q, %v", page, got, err)
		}
	}
}

// A page made to be slow is not.
func TestALongPageIsReadOnce(t *testing.T) {
	for _, piece := range []string{"<", "<p ", "<!--", "<a b='", "<style>", "<script", "</p", "&", "<p a", "/*"} {
		cleanHTML(strings.Repeat(piece, 2_000_000/len(piece)))
	}
}

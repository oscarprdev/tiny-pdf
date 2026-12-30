package api

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	"image/gif"
	"strings"
	"testing"
	"time"
)

func cleaned(page string) string {
	out, err := cleanHTML(context.Background(), page)
	if err != nil {
		return err.Error()
	}
	return string(out)
}

// inner is what cleanHTML makes of a piece of a page.
func inner(page string) string {
	_, out, _ := strings.Cut(cleaned(page), "</style></head>")
	return strings.TrimSuffix(out, "</body></html>")
}

func TestAPageKeepsItsTextAndLooks(t *testing.T) {
	picture := base64.StdEncoding.EncodeToString(magentaPicture())
	dot := "data:image/png;base64," + picture
	var small bytes.Buffer
	gif.Encode(&small, image.NewGray(image.Rect(0, 0, 2, 2)), nil)
	moving := base64.StdEncoding.EncodeToString(small.Bytes())
	for page, want := range map[string]string{
		`<html><head><title>T</title></head><body bgcolor="#eee"><p>año &amp; m&aacute;s</p></body></html>`:     `<body bgcolor="#eee"><p>año &amp; más</p>`,
		`<TABLE Border=1><tr><td colspan='2'>a</td></tr></TABLE>`:                                               `<body><table border="1"><tr><td colspan="2">a</td></tr></table>`,
		`<section><strong>a</strong> <em>b</em></section>`:                                                      `<body><div><b>a</b> <i>b</i></div>`,
		`<p style="color: red; margin: 1em">a</p>`:                                                              `<body><p style="color: red; margin: 1em">a</p>`,
		`<a href="https://x.org/?a=1&amp;b=2">a</a>`:                                                            `<body><a href="https://x.org/?a=1&amp;b=2">a</a>`,
		`<img width=9 src="` + dot + `" alt="a dot">`:                                                           `<body><img width="9" src="` + dot + `">`,
		`<p>1 < 2 &lt;b&gt; & 3</p>`:                                                                            `<body><p>1 &lt; 2 &lt;b&gt; &amp; 3</p>`,
		`<img src="data:image/jpg;BASE64,` + picture[:40] + "\n " + strings.TrimRight(picture[40:], "=") + `">`: `<body><img src="` + dot + `">`,
		`<img src="data:image/gif;base64,` + moving + `">`:                                                      `<body><img src="data:image/gif;base64,` + moving + `">`,
		`<p>a</p><svg/><p>b</p><svg width="9" /><p>c</p><svg><path/>d</svg>`:                                    `<body><p>a</p><p>b</p><p>c</p>`,
		`a<br/>b<hr>`: `<body>a<br>b<hr>`,
		`<unknown>text</unknown><noscript>shown</noscript>`:                   `<body>textshown`,
		`a<script>alert("<p>")</script>b<!-- <p>no</p> -->c<!-- never closed`: `<body>abc`,
	} {
		if got := inner(page); got != want {
			t.Errorf("%s\n = %s\nwant %s", page, got, want)
		}
	}
	for style, want := range map[string]string{
		"p { color: rgb(1, 2, 3) }":                    "<style>p { color: rgb(1, 2, 3) }\n",
		"<!-- p > b { color: red } h1 { top: 0 } -->":  "<style>  p > b { color: red } h1 { top: 0 }  \n",
		"p { background-image: url(x.png); top: 1px }": "<style>p { background-image: _(x.png); top: 1px }\n",
	} {
		if got := cleaned("<style>" + style + "</style>"); !strings.Contains(got, want) {
			t.Errorf("styles: %s\nwant %s", got, want)
		}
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
		`<style><!-- p { background: url(FILE) } --></style>`, `<style>p { background: u<!--rl(FILE) } q { background: -webkit-image-set(url(FILE) 1x) }</style>`,
		`<p style="background-image: \75rl(FILE); behavior: u\r\l (FILE)">x</p>`, `<style>p { background: u/\**/rl(FILE); src: local(x), URL(FILE) }</style>`,
		`<img src="data:image/png;base64,` + drawingOf("FILE") + `">`, `<img src="data:image/gif;base64,` + drawingOf("FILE") + `">`, `<a href="FILE">x</a>`, `<a href=" FILE">x</a>`, `<p id="x" onclick="FILE">x</p>`,
		`<section style="background: url(FILE)" background="FILE">x</section>`,
	} {
		got := cleaned(strings.ReplaceAll(page, "FILE", there))
		for _, bad := range []string{"src=", "url(", "background=", "@import", "<link", "<base", "<iframe", "<object", "<embed", "http-equiv", "onclick", "href="} {
			if strings.Contains(strings.ToLower(got), bad) {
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

// drawingOf is an SVG that shows the picture at link, as the letters of a data
// address.
func drawingOf(link string) string {
	return base64.StdEncoding.EncodeToString([]byte(`<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink" width="90" height="90"><image width="90" height="90" xlink:href="` + link + `"/></svg>`))
}

// A page takes as long as it is, whatever is in it. Each of these takes well
// under a second; what goes back again and again would take many minutes.
func TestALongPageIsReadOnce(t *testing.T) {
	const size = 1_000_000
	pages := map[string]string{}
	for _, piece := range []string{
		"<", "<p ", "<!--", "<!", "<a b='", "<style>", "<script", "<svg>", "<svg/>", "</p", "&", "&amp", "&#1", "<p a", "/*", "<table>", "<p style=a>",
		"<style>a</style>", "<body style='url('>", "<img src=data:image/png;base64,AAAA>",
	} {
		pages[piece] = strings.Repeat(piece, size/len(piece))
	}
	for _, piece := range []string{"abehavior", "behavior", "-", "url", "url ", "url(", "@import", "/*", "/**/", "\\", "<!--", "u\\rl("} {
		style := strings.Repeat(piece, size/len(piece))
		pages["style "+piece] = "<style>" + style
		pages["style= "+piece] = `<p style="` + style + `">`
	}
	var names strings.Builder
	for i := range size / 8 {
		fmt.Fprintf(&names, " a%d", i)
	}
	pages["many names"] = "<p" + names.String() + ">"
	for name, page := range pages {
		start := time.Now()
		cleaned(page)
		if took := time.Since(start); took > 15*time.Second {
			t.Errorf("%s took %s", name, took)
		}
	}
}

func TestAPageThatIsTooMuchIsGivenUp(t *testing.T) {
	if _, err := cleanHTML(t.Context(), strings.Repeat("<p>&", maxCleanPage/8)+strings.Repeat("&", maxCleanPage/8)+"<p>"); !errors.Is(err, errLongPage) {
		t.Errorf("a long page: %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := cleanHTML(ctx, "<p>a</p>"); !errors.Is(err, context.Canceled) {
		t.Errorf("out of time: %v", err)
	}
}

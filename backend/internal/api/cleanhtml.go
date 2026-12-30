package api

import (
	"bytes"
	"html"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

// LibreOffice reads the pictures and styles a web page links to, also from the
// folders of the system, which it needs to run. So it never gets the page that
// was sent: it gets one written anew with the tags, attributes and pictures
// known here, which can't name another file. What isn't known is left out, and
// its text stays.

// pageTags are the tags that are kept, and what they are written as. The newer
// ones are unknown to LibreOffice.
var pageTags = map[string]string{
	"article": "div", "section": "div", "main": "div", "header": "div", "footer": "div", "nav": "div", "aside": "div",
	"figure": "div", "figcaption": "div", "details": "div", "summary": "div", "form": "div", "fieldset": "div", "legend": "div",
	"strong": "b", "em": "i", "mark": "span", "label": "span", "time": "span", "abbr": "span",
}

func init() {
	for _, tag := range strings.Fields(`p div span br hr h1 h2 h3 h4 h5 h6 ul ol li dl dt dd table caption colgroup col
		thead tbody tfoot tr td th b i u s strike del ins small big sub sup code pre kbd samp tt var cite q
		blockquote address center font a img`) {
		pageTags[tag] = tag
	}
}

// hiddenTags are those whose content is not text of the page.
var hiddenTags = []string{"script", "style", "title", "iframe", "noframes", "template", "svg", "object", "audio", "video", "canvas"}

var pageAttributes = strings.Fields(`style class id align valign width height colspan rowspan span border cellpadding cellspacing
	bgcolor color face size start type dir lang nowrap`)

var (
	pagePicture = regexp.MustCompile(`^data:image/(png|jpeg|jpg|gif);base64,[A-Za-z0-9+/=\s]+$`)
	pageLink    = regexp.MustCompile(`(?i)^(https?://|mailto:|#)`)
	cssComment  = regexp.MustCompile(`(?s)/\*.*?(\*/|$)`)
	cssOutside  = regexp.MustCompile(`(?i)[a-z-]*(url|image|image-set|src|element|expression)\s*\(|@import|@namespace|-moz-binding|behavior`)
)

// cleanCSS takes out of a style whatever can name another file.
func cleanCSS(css string) string {
	css = cssComment.ReplaceAllString(css, " ")
	// A backslash can spell any word in another way, and no style needs one.
	css = strings.NewReplacer(`\`, "", "<", "").Replace(css)
	return cssOutside.ReplaceAllStringFunc(css, func(found string) string {
		if strings.HasSuffix(found, "(") {
			return "x("
		}
		return "x"
	})
}

type attribute struct{ name, value string }

// cleanHTML writes a page anew.
func cleanHTML(page string) []byte {
	var styles, body strings.Builder
	bodyTag := "<body>"
	low := lowerASCII(page)
	for i := 0; i < len(page); {
		if page[i] != '<' {
			end := len(page)
			if n := strings.IndexByte(page[i:], '<'); n >= 0 {
				end = i + n
			}
			writeText(&body, page[i:end])
			i = end
			continue
		}
		rest := low[i:]
		switch {
		case strings.HasPrefix(rest, "<!--"):
			i = after(page, i+4, "-->")
			continue
		case strings.HasPrefix(rest, "<!"), strings.HasPrefix(rest, "<?"):
			i = after(page, i, ">")
			continue
		}
		closing := strings.HasPrefix(rest, "</")
		start := i + 1
		if closing {
			start++
		}
		name := tagName(low[start:])
		if name == "" {
			writeText(&body, "<")
			i++
			continue
		}
		attributes, next := readAttributes(page, start+len(name))
		i = next
		if !closing && slices.Contains(hiddenTags, name) {
			end := strings.Index(low[i:], "</"+name)
			if end < 0 {
				end = len(page) - i
			}
			if name == "style" {
				styles.WriteString(cleanCSS(page[i:i+end]) + "\n")
			}
			i += end
			continue
		}
		switch tag := pageTags[name]; {
		case name == "body" && !closing:
			bodyTag = openTag("body", attributes)
		case tag == "":
		case closing:
			body.WriteString("</" + tag + ">")
		case tag == "img":
			writePicture(&body, attributes)
		default:
			body.WriteString(openTag(tag, attributes))
		}
	}
	return []byte(`<!DOCTYPE html><html><head><meta charset="utf-8"><style>` + styles.String() + "</style></head>" +
		bodyTag + body.String() + "</body></html>")
}

func openTag(tag string, attributes []attribute) string {
	var b strings.Builder
	b.WriteString("<" + tag)
	for _, a := range attributes {
		switch {
		case a.name == "style":
			a.value = cleanCSS(a.value)
		case a.name == "href" && tag == "a" && pageLink.MatchString(a.value):
		case !slices.Contains(pageAttributes, a.name):
			continue
		}
		b.WriteString(" " + a.name + `="` + html.EscapeString(a.value) + `"`)
	}
	return b.String() + ">"
}

// writePicture keeps a picture that is inside the page. Of any other, what it
// says it shows.
func writePicture(b *strings.Builder, attributes []attribute) {
	source, alt := "", ""
	for _, a := range attributes {
		switch a.name {
		case "src":
			source = strings.TrimSpace(a.value)
		case "alt":
			alt = a.value
		}
	}
	if !pagePicture.MatchString(source) {
		writeText(b, html.EscapeString(alt))
		return
	}
	tag := openTag("img", attributes)
	b.WriteString(strings.TrimSuffix(tag, ">") + ` src="` + html.EscapeString(source) + `">`)
}

// writeText writes text with its entities read, so what looks like a tag in it
// stays text.
func writeText(b *strings.Builder, text string) {
	b.WriteString(html.EscapeString(html.UnescapeString(text)))
}

// tagName is the name s starts with, or "".
func tagName(s string) string {
	n := 0
	for n < len(s) && (s[n] >= 'a' && s[n] <= 'z' || n > 0 && (s[n] >= '0' && s[n] <= '9' || s[n] == '-' || s[n] == ':')) {
		n++
	}
	return s[:n]
}

const htmlSpace = " \t\r\n\f"

// readAttributes reads from the end of the name of a tag, and gives where the
// tag is over.
func readAttributes(page string, i int) ([]attribute, int) {
	var out []attribute
	for i < len(page) {
		switch c := page[i]; {
		case c == '>':
			return out, i + 1
		case c == '/' || strings.IndexByte(htmlSpace, c) >= 0:
			i++
			continue
		}
		end := i + 1
		for end < len(page) && !strings.ContainsRune("=>/"+htmlSpace, rune(page[end])) {
			end++
		}
		a := attribute{name: lowerASCII(page[i:end])}
		for i = end; i < len(page) && strings.IndexByte(htmlSpace, page[i]) >= 0; i++ {
		}
		if i < len(page) && page[i] == '=' {
			for i++; i < len(page) && strings.IndexByte(htmlSpace, page[i]) >= 0; i++ {
			}
			if i < len(page) && (page[i] == '"' || page[i] == '\'') {
				quote := page[i : i+1]
				end = after(page, i+1, quote)
				a.value = strings.TrimSuffix(page[i+1:end], quote)
			} else {
				for end = i; end < len(page) && !strings.ContainsRune(">"+htmlSpace, rune(page[end])); end++ {
				}
				a.value = page[i:end]
			}
			a.value = html.UnescapeString(a.value)
			i = end
		}
		if !slices.ContainsFunc(out, func(b attribute) bool { return b.name == a.name }) { // the first one counts
			out = append(out, a)
		}
	}
	return out, i
}

// after is the place right after the next end, or the end of the page.
func after(page string, from int, end string) int {
	if n := strings.Index(page[from:], end); n >= 0 {
		return from + n + len(end)
	}
	return len(page)
}

// lowerASCII leaves every other letter alone, so places in s stay the same.
func lowerASCII(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + 'a' - 'A'
		}
	}
	return string(b)
}

var (
	htmlTag     = regexp.MustCompile(`(?i)<(!doctype\s+html|html|head|body|title|meta|div|p|h[1-6]|table|ul|ol|span|article|section|main)[\s>/]`)
	htmlCharset = regexp.MustCompile(`(?i)<(?:meta|\?xml)[^>]*(?:charset|encoding)\s*=\s*["']?\s*([a-z0-9_:-]+)`)
	latinNames  = []string{"iso-8859-1", "latin1", "windows-1252", "cp1252", "us-ascii", "ascii"}
)

// The letters of Windows-1252 from 0x80 to 0x9f. The rest are those of Unicode.
var windowsLetters = []rune("€\u0081‚ƒ„…†‡ˆ‰Š‹Œ\u008dŽ\u008f\u0090‘’“”•–—˜™š›œ\u009džŸ")

// readHTML is the text of a web page. Bytes that are UTF-8 are read as that,
// whatever the page says, and others as Windows-1252, as browsers do.
func readHTML(data []byte) (string, error) {
	if bytes.IndexByte(data, 0) >= 0 || !htmlTag.Match(data) {
		return "", Refuse("This isn’t an HTML file, or it isn’t saved as UTF-8.")
	}
	if utf8.Valid(data) {
		return strings.TrimPrefix(string(data), "\ufeff"), nil
	}
	if m := htmlCharset.FindSubmatch(data); m != nil && !slices.Contains(latinNames, strings.ToLower(string(m[1]))) {
		return "", Refuse("The letters of this page can’t be read. Save it as UTF-8 and try again.")
	}
	var b strings.Builder
	for _, c := range data {
		if c >= 0x80 && c < 0xa0 {
			b.WriteRune(windowsLetters[c-0x80])
		} else {
			b.WriteRune(rune(c))
		}
	}
	return b.String(), nil
}

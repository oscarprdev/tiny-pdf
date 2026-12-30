package document

import (
	"encoding/base64"
	"fmt"
	"html"
	"strings"
)

// The page may show the pictures inside it and its own style, and nothing else:
// it runs no script and asks nobody for anything.
const htmlHead = `<!doctype html>
<html>
<head>
<meta charset="utf-8">
<meta http-equiv="Content-Security-Policy" content="default-src 'none'; img-src data:; style-src 'unsafe-inline'">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>%s</title>
<style>
body { max-width: 42em; margin: 2em auto; padding: 0 1em; font-family: sans-serif; line-height: 1.5; }
p, h1, h2, h3 { white-space: pre-wrap; overflow-wrap: break-word; }
img { max-width: 100%%; height: auto; }
</style>
</head>
<body>
`

// HTML writes a document as one web page that needs no other file: the pictures
// are inside it. One that can't be read is left out, as in a Word file. A page of
// more than limit bytes is ErrTooLarge: a picture is in it as often as it shows.
func HTML(d *Document, title string, images ImageSource, limit int) ([]byte, error) {
	var b strings.Builder
	fmt.Fprintf(&b, htmlHead, html.EscapeString(title))
	for _, blk := range d.Blocks {
		if b.Len() > limit {
			return nil, ErrTooLarge
		}
		switch blk.Kind {
		case Image:
			data, err := images(blk.Image)
			if err != nil || len(data) == 0 {
				continue
			}
			if b.Len()+base64.StdEncoding.EncodedLen(len(data)) > limit {
				return nil, ErrTooLarge
			}
			kind := "png"
			if strings.HasSuffix(blk.Image, ".jpg") {
				kind = "jpeg"
			}
			fmt.Fprintf(&b, `<p><img alt="" width="%.0f" src="data:image/%s;base64,%s"></p>`+"\n",
				max(blk.Width*96/72, 1), kind, base64.StdEncoding.EncodeToString(data))
		case Heading1, Heading2, Heading3, Paragraph:
			fmt.Fprintf(&b, "<%s>", blk.Kind) // the kinds are named after the tags
			for _, r := range blk.Runs {
				writeHTMLRun(&b, r)
			}
			fmt.Fprintf(&b, "</%s>\n", blk.Kind)
		}
	}
	b.WriteString("</body>\n</html>\n")
	if b.Len() > limit {
		return nil, ErrTooLarge
	}
	return []byte(b.String()), nil
}

func writeHTMLRun(b *strings.Builder, r Run) {
	var end string
	for _, style := range []struct {
		on  bool
		tag string
	}{{r.Bold, "b"}, {r.Italic, "i"}, {r.Underline, "u"}} {
		if style.on {
			b.WriteString("<" + style.tag + ">")
			end = "</" + style.tag + ">" + end
		}
	}
	b.WriteString(html.EscapeString(strings.ToValidUTF8(r.Text, "\uFFFD")) + end)
}

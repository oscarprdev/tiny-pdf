package document

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"strings"
)

// Docx writes a document as a Word file (Office Open XML): a zip of small
// XML parts, made with the standard library alone.
type Docx struct{}

func (Docx) Extension() string { return "docx" }

func (Docx) ContentType() string {
	return "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
}

const (
	nsW   = "http://schemas.openxmlformats.org/wordprocessingml/2006/main"
	nsR   = "http://schemas.openxmlformats.org/officeDocument/2006/relationships"
	nsRel = "http://schemas.openxmlformats.org/package/2006/relationships"

	emuPerPoint = 12700
	// An A4 page with 2.54 cm margins leaves 451 points for the text.
	textWidth = 451.0
)

const xmlHeader = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n"

func (Docx) Export(d *Document, images ImageSource) ([]byte, error) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	part := func(name, content string) error {
		w, err := zw.Create(name)
		if err != nil {
			return err
		}
		_, err = w.Write([]byte(content))
		return err
	}

	body, media, err := docxBody(d, images)
	if err != nil {
		return nil, err
	}
	rels := new(strings.Builder)
	rels.WriteString(xmlHeader + `<Relationships xmlns="` + nsRel + `">`)
	rels.WriteString(`<Relationship Id="rId1" Type="` + nsR + `/styles" Target="styles.xml"/>`)
	for i, m := range media {
		fmt.Fprintf(rels, `<Relationship Id="rId%d" Type="%s/image" Target="media/%s"/>`, i+2, nsR, m.name)
	}
	rels.WriteString(`</Relationships>`)

	parts := []struct{ name, content string }{
		{"[Content_Types].xml", xmlHeader + `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">` +
			`<Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>` +
			`<Default Extension="xml" ContentType="application/xml"/>` +
			`<Default Extension="png" ContentType="image/png"/>` +
			`<Default Extension="jpg" ContentType="image/jpeg"/>` +
			`<Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/>` +
			`<Override PartName="/word/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.styles+xml"/>` +
			`</Types>`},
		{"_rels/.rels", xmlHeader + `<Relationships xmlns="` + nsRel + `">` +
			`<Relationship Id="rId1" Type="` + nsR + `/officeDocument" Target="word/document.xml"/></Relationships>`},
		{"word/document.xml", body},
		{"word/styles.xml", docxStyles},
		{"word/_rels/document.xml.rels", rels.String()},
	}
	for _, p := range parts {
		if err := part(p.name, p.content); err != nil {
			return nil, err
		}
	}
	for _, m := range media {
		w, err := zw.Create("word/media/" + m.name)
		if err != nil {
			return nil, err
		}
		if _, err := w.Write(m.data); err != nil {
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

type mediaFile struct {
	name string
	data []byte
}

// docxBody writes word/document.xml and returns the images it uses, in the
// order of their relationship ids (rId2, rId3, ...). An image that cannot be
// read is left out instead of failing the whole file.
func docxBody(d *Document, images ImageSource) (string, []mediaFile, error) {
	var b strings.Builder
	b.WriteString(xmlHeader)
	fmt.Fprintf(&b, `<w:document xmlns:w="%s" xmlns:r="%s" xmlns:wp="http://schemas.openxmlformats.org/drawingml/2006/wordprocessingDrawing" xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" xmlns:pic="http://schemas.openxmlformats.org/drawingml/2006/picture"><w:body>`, nsW, nsR)

	var media []mediaFile
	rel := map[string]int{} // image name -> number in media
	drawings, written := 0, 0
	for _, blk := range d.Blocks {
		switch blk.Kind {
		case Image:
			if images == nil {
				continue
			}
			n, ok := rel[blk.Image]
			if !ok {
				data, err := images(blk.Image)
				if err != nil || len(data) == 0 {
					continue
				}
				media = append(media, mediaFile{blk.Image, data})
				n = len(media) - 1
				rel[blk.Image] = n
			}
			w, h := blk.Width, blk.Height
			if w > textWidth {
				w, h = textWidth, h*textWidth/w
			}
			drawings++
			written++
			cx, cy := int64(max(w, 1)*emuPerPoint), int64(max(h, 1)*emuPerPoint)
			fmt.Fprintf(&b, `<w:p><w:r><w:drawing><wp:inline distT="0" distB="0" distL="0" distR="0"><wp:extent cx="%d" cy="%d"/><wp:docPr id="%d" name="Picture %d"/><a:graphic><a:graphicData uri="http://schemas.openxmlformats.org/drawingml/2006/picture"><pic:pic><pic:nvPicPr><pic:cNvPr id="%d" name="%s"/><pic:cNvPicPr/></pic:nvPicPr><pic:blipFill><a:blip r:embed="rId%d"/><a:stretch><a:fillRect/></a:stretch></pic:blipFill><pic:spPr><a:xfrm><a:off x="0" y="0"/><a:ext cx="%d" cy="%d"/></a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom></pic:spPr></pic:pic></a:graphicData></a:graphic></wp:inline></w:drawing></w:r></w:p>`,
				cx, cy, drawings, drawings, drawings, blk.Image, n+2, cx, cy)
		default:
			written++
			b.WriteString("<w:p>")
			switch blk.Kind {
			case Heading1:
				b.WriteString(`<w:pPr><w:pStyle w:val="Heading1"/></w:pPr>`)
			case Heading2:
				b.WriteString(`<w:pPr><w:pStyle w:val="Heading2"/></w:pPr>`)
			case Heading3:
				b.WriteString(`<w:pPr><w:pStyle w:val="Heading3"/></w:pPr>`)
			}
			for _, r := range blk.Runs {
				writeRun(&b, r)
			}
			b.WriteString("</w:p>")
		}
	}
	if written == 0 {
		b.WriteString("<w:p/>") // Word wants a paragraph in a body
	}
	b.WriteString(`<w:sectPr><w:pgSz w:w="11906" w:h="16838"/><w:pgMar w:top="1440" w:right="1440" w:bottom="1440" w:left="1440" w:header="708" w:footer="708" w:gutter="0"/></w:sectPr></w:body></w:document>`)
	return b.String(), media, nil
}

// writeRun writes a run; tabs and line breaks in its text become the
// elements Word uses for them.
func writeRun(b *strings.Builder, r Run) {
	if r.Text == "" {
		return
	}
	b.WriteString("<w:r>")
	if r.Bold || r.Italic || r.Underline {
		b.WriteString("<w:rPr>")
		if r.Bold {
			b.WriteString("<w:b/>")
		}
		if r.Italic {
			b.WriteString("<w:i/>")
		}
		if r.Underline {
			b.WriteString(`<w:u w:val="single"/>`)
		}
		b.WriteString("</w:rPr>")
	}
	var text strings.Builder
	flush := func() {
		if text.Len() == 0 {
			return
		}
		b.WriteString(`<w:t xml:space="preserve">`)
		xml.EscapeText(b, []byte(text.String())) // also replaces characters XML cannot hold
		b.WriteString("</w:t>")
		text.Reset()
	}
	for _, c := range r.Text {
		switch c {
		case '\t':
			flush()
			b.WriteString("<w:tab/>")
		case '\n':
			flush()
			b.WriteString("<w:br/>")
		case '\r':
		default:
			text.WriteRune(c)
		}
	}
	flush()
	b.WriteString("</w:r>")
}

var docxStyles = xmlHeader + `<w:styles xmlns:w="` + nsW + `">` +
	`<w:docDefaults><w:rPrDefault><w:rPr><w:rFonts w:ascii="Calibri" w:hAnsi="Calibri" w:eastAsia="Calibri" w:cs="Calibri"/><w:sz w:val="22"/><w:szCs w:val="22"/></w:rPr></w:rPrDefault>` +
	`<w:pPrDefault><w:pPr><w:spacing w:after="120" w:line="276" w:lineRule="auto"/></w:pPr></w:pPrDefault></w:docDefaults>` +
	`<w:style w:type="paragraph" w:default="1" w:styleId="Normal"><w:name w:val="Normal"/><w:qFormat/></w:style>` +
	heading(1, 40, 360) + heading(2, 32, 280) + heading(3, 26, 200) +
	`</w:styles>`

func heading(level, halfPoints, before int) string {
	return fmt.Sprintf(`<w:style w:type="paragraph" w:styleId="Heading%[1]d"><w:name w:val="heading %[1]d"/><w:basedOn w:val="Normal"/><w:next w:val="Normal"/><w:qFormat/>`+
		`<w:pPr><w:keepNext/><w:spacing w:before="%[3]d" w:after="120"/><w:outlineLvl w:val="%[4]d"/></w:pPr>`+
		`<w:rPr><w:b/><w:sz w:val="%[2]d"/><w:szCs w:val="%[2]d"/></w:rPr></w:style>`, level, halfPoints, before, level-1)
}

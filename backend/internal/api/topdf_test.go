package api

import (
	"archive/zip"
	"bytes"
	"compress/flate"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"net/http"
	"net/http/httptest"
	url2 "net/url"
	"slices"
	"strings"
	"testing"

	"tinypdf/internal/native"
	"tinypdf/internal/pdf"
)

// Office files, made here. Each says "Señal", and has a magenta picture.

const (
	relOffice = "http://schemas.openxmlformats.org/officeDocument/2006/relationships"
	officeNS  = `xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" xmlns:r="` + relOffice + `" xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main" xmlns:s="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main" xmlns:wp="http://schemas.openxmlformats.org/drawingml/2006/wordprocessingDrawing" xmlns:pic="http://schemas.openxmlformats.org/drawingml/2006/picture" xmlns:xdr="http://schemas.openxmlformats.org/drawingml/2006/spreadsheetDrawing"`
	partTypes = "application/vnd.openxmlformats-officedocument."
)

var magenta = color.RGBA{255, 0, 255, 255}

func magentaPicture() []byte {
	img := image.NewRGBA(image.Rect(0, 0, 60, 60))
	draw.Draw(img, img.Rect, image.NewUniform(magenta), image.Point{}, draw.Src)
	var b bytes.Buffer
	png.Encode(&b, img)
	return b.Bytes()
}

// rel is a relationship: its id, its kind and where it goes. A target with a
// scheme is outside the file.
type rel struct{ id, kind, target string }

func relsXML(rels ...rel) string {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">`)
	for _, r := range rels {
		mode := ""
		if strings.Contains(r.target, "://") {
			mode = ` TargetMode="External"`
		}
		fmt.Fprintf(&b, `<Relationship Id="%s" Type="%s/%s" Target="%s"%s/>`, r.id, relOffice, r.kind, r.target, mode)
	}
	return b.String() + `</Relationships>`
}

// pack zips the parts of an Office file. types is the type of each XML part
// that has one.
func pack(parts, types map[string]string) []byte {
	var b, list bytes.Buffer
	for name, kind := range types {
		fmt.Fprintf(&list, `<Override PartName="/%s" ContentType="%s"/>`, name, kind)
	}
	zw := zip.NewWriter(&b)
	add := func(name, body string) {
		w, _ := zw.Create(name)
		w.Write([]byte(body))
	}
	add("[Content_Types].xml", `<?xml version="1.0" encoding="UTF-8"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Default Extension="png" ContentType="image/png"/>`+list.String()+`</Types>`)
	for name, body := range parts {
		add(name, body)
	}
	zw.Close()
	return b.Bytes()
}

// blip draws the picture with the relationship id "pic", from the file or from
// the place it links to.
func blip(outside bool) string {
	how := "embed"
	if outside {
		how = "link"
	}
	return `<a:blip r:` + how + `="pic"/><a:stretch><a:fillRect/></a:stretch>`
}

const shape = `<a:xfrm><a:off x="1000000" y="2000000"/><a:ext cx="1500000" cy="1500000"/></a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom>`

// officeDocs is a document of each kind. With base, "http://host" or
// "file:///folder", they ask for what is there, in each way we know: base/pic.png,
// base/text.txt, base/style.css and base/book.xlsx. Without it, the picture is
// inside them.
func officeDocs(base string) map[string][]byte {
	outside, picture := base != "", "media/pic.png"
	inWord, media := "media/pic.png", string(magentaPicture())
	if outside {
		picture, inWord, media = base+"/pic.png", base+"/pic.png", ""
	} else {
		picture = "../" + picture
	}
	docs := map[string][]byte{}

	field := func(code string) string {
		return `<w:p><w:r><w:fldChar w:fldCharType="begin" w:dirty="true"/></w:r><w:r><w:instrText xml:space="preserve"> ` + code + ` </w:instrText></w:r><w:r><w:fldChar w:fldCharType="separate"/></w:r><w:r><w:t>old</w:t></w:r><w:r><w:fldChar w:fldCharType="end"/></w:r></w:p>`
	}
	word := `<w:p><w:r><w:t>Señal</w:t></w:r></w:p><w:p><w:r><w:drawing><wp:inline><wp:extent cx="1500000" cy="1500000"/><wp:docPr id="1" name="p"/><a:graphic><a:graphicData uri="http://schemas.openxmlformats.org/drawingml/2006/picture"><pic:pic><pic:nvPicPr><pic:cNvPr id="1" name="p"/><pic:cNvPicPr/></pic:nvPicPr><pic:blipFill>` + blip(outside) + `</pic:blipFill><pic:spPr>` + shape + `</pic:spPr></pic:pic></a:graphicData></a:graphic></wp:inline></w:drawing></w:r></w:p>`
	wordRels := []rel{{"pic", "image", inWord}, {"settings", "settings", "settings.xml"}}
	settings := `<w:settings ` + officeNS + `/>`
	settingsRels := relsXML()
	if outside {
		word += field(`INCLUDEPICTURE "`+base+`/pic.png" \d`) + field(`INCLUDETEXT "`+base+`/text.txt"`) + field(`DDEAUTO soffice "`+base+`/book.xlsx" A1`)
		word += `<w:subDoc r:id="sub"/><w:altChunk r:id="chunk"/>`
		wordRels = append(wordRels, rel{"sub", "subDocument", base + "/text.txt"}, rel{"chunk", "aFChunk", base + "/text.txt"})
		settings = `<w:settings ` + officeNS + `><w:attachedTemplate r:id="tpl"/><w:linkStyles/><w:updateFields w:val="true"/></w:settings>`
		settingsRels = relsXML(rel{"tpl", "attachedTemplate", base + "/template.dotx"})
	}
	docs["docx"] = pack(map[string]string{
		"_rels/.rels":                  relsXML(rel{"r1", "officeDocument", "word/document.xml"}),
		"word/document.xml":            `<w:document ` + officeNS + `><w:body>` + word + `</w:body></w:document>`,
		"word/_rels/document.xml.rels": relsXML(wordRels...),
		"word/settings.xml":            settings,
		"word/_rels/settings.xml.rels": settingsRels,
		"word/media/pic.png":           media,
	}, map[string]string{"word/document.xml": partTypes + "wordprocessingml.document.main+xml", "word/settings.xml": partTypes + "wordprocessingml.settings+xml"})

	cells := `<row r="1"><c r="A1" t="inlineStr"><is><t>Señal</t></is></c></row>`
	bookRels, extra := []rel{{"s1", "worksheet", "worksheets/sheet1.xml"}}, ""
	excel := map[string]string{
		"_rels/.rels":                         relsXML(rel{"r1", "officeDocument", "xl/workbook.xml"}),
		"xl/worksheets/_rels/sheet1.xml.rels": relsXML(rel{"d", "drawing", "../drawings/drawing1.xml"}),
		"xl/drawings/drawing1.xml":            `<xdr:wsDr ` + officeNS + `><xdr:twoCellAnchor><xdr:from><xdr:col>1</xdr:col><xdr:colOff>0</xdr:colOff><xdr:row>3</xdr:row><xdr:rowOff>0</xdr:rowOff></xdr:from><xdr:to><xdr:col>4</xdr:col><xdr:colOff>0</xdr:colOff><xdr:row>12</xdr:row><xdr:rowOff>0</xdr:rowOff></xdr:to><xdr:pic><xdr:nvPicPr><xdr:cNvPr id="1" name="p"/><xdr:cNvPicPr/></xdr:nvPicPr><xdr:blipFill>` + blip(outside) + `</xdr:blipFill><xdr:spPr>` + shape + `</xdr:spPr></xdr:pic><xdr:clientData/></xdr:twoCellAnchor></xdr:wsDr>`,
		"xl/drawings/_rels/drawing1.xml.rels": relsXML(rel{"pic", "image", picture}),
		"xl/media/pic.png":                    media,
	}
	excelTypes := map[string]string{
		"xl/workbook.xml": partTypes + "spreadsheetml.sheet.main+xml", "xl/worksheets/sheet1.xml": partTypes + "spreadsheetml.worksheet+xml",
		"xl/drawings/drawing1.xml": partTypes + "drawing+xml",
	}
	if outside {
		cells += `<row r="2"><c r="A2"><f>[1]Page!A1</f></c><c r="B2"><f>_xlfn.WEBSERVICE("` + base + `/text.txt")</f></c><c r="C2"><f>'` + base + `/[book.xlsx]Page'!A1</f></c></row>`
		bookRels = append(bookRels, rel{"x1", "externalLink", "externalLinks/externalLink1.xml"})
		extra = `<s:externalReferences><s:externalReference r:id="x1"/></s:externalReferences><s:calcPr fullCalcOnLoad="1"/>`
		excel["xl/externalLinks/externalLink1.xml"] = `<s:externalLink ` + officeNS + `><s:externalBook r:id="book"><s:sheetNames><s:sheetName val="Page"/></s:sheetNames></s:externalBook></s:externalLink>`
		excel["xl/externalLinks/_rels/externalLink1.xml.rels"] = relsXML(rel{"book", "externalLinkPath", base + "/book.xlsx"})
		excelTypes["xl/externalLinks/externalLink1.xml"] = partTypes + "spreadsheetml.externalLink+xml"
	}
	excel["xl/workbook.xml"] = `<s:workbook ` + officeNS + `><s:sheets><s:sheet name="One" sheetId="1" r:id="s1"/></s:sheets>` + extra + `</s:workbook>`
	excel["xl/_rels/workbook.xml.rels"] = relsXML(bookRels...)
	excel["xl/worksheets/sheet1.xml"] = `<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="` + relOffice + `"><sheetData>` + cells + `</sheetData><drawing r:id="d"/></worksheet>`
	docs["xlsx"] = pack(excel, excelTypes)

	const group = `<p:nvGrpSpPr><p:cNvPr id="1" name=""/><p:cNvGrpSpPr/><p:nvPr/></p:nvGrpSpPr><p:grpSpPr/>`
	const colors = `bg1="lt1" tx1="dk1" bg2="lt2" tx2="dk2" accent1="accent1" accent2="accent2" accent3="accent3" accent4="accent4" accent5="accent5" accent6="accent6" hlink="hlink" folHlink="folHlink"`
	var scheme strings.Builder
	for _, name := range []string{"dk1", "lt1", "dk2", "lt2", "accent1", "accent2", "accent3", "accent4", "accent5", "accent6", "hlink", "folHlink"} {
		rgb := "000000"
		if strings.HasPrefix(name, "lt") {
			rgb = "FFFFFF"
		}
		fmt.Fprintf(&scheme, `<a:%s><a:srgbClr val="%s"/></a:%s>`, name, rgb, name)
	}
	fill := strings.Repeat(`<a:solidFill><a:schemeClr val="phClr"/></a:solidFill>`, 3)
	slideRels, background := []rel{{"l", "slideLayout", "../slideLayouts/slideLayout1.xml"}, {"pic", "image", picture}}, ""
	if outside {
		background = `<p:bg><p:bgPr><a:blipFill>` + blip(true) + `</a:blipFill><a:effectLst/></p:bgPr></p:bg>`
	}
	docs["pptx"] = pack(map[string]string{
		"_rels/.rels":                                  relsXML(rel{"r1", "officeDocument", "ppt/presentation.xml"}),
		"ppt/presentation.xml":                         `<p:presentation ` + officeNS + `><p:sldMasterIdLst><p:sldMasterId id="2147483648" r:id="m"/></p:sldMasterIdLst><p:sldIdLst><p:sldId id="256" r:id="s"/></p:sldIdLst><p:sldSz cx="9144000" cy="6858000"/><p:notesSz cx="6858000" cy="9144000"/></p:presentation>`,
		"ppt/_rels/presentation.xml.rels":              relsXML(rel{"m", "slideMaster", "slideMasters/slideMaster1.xml"}, rel{"s", "slide", "slides/slide1.xml"}),
		"ppt/slideMasters/slideMaster1.xml":            `<p:sldMaster ` + officeNS + `><p:cSld><p:spTree>` + group + `</p:spTree></p:cSld><p:clrMap ` + colors + `/><p:sldLayoutIdLst><p:sldLayoutId id="2147483649" r:id="l"/></p:sldLayoutIdLst></p:sldMaster>`,
		"ppt/slideMasters/_rels/slideMaster1.xml.rels": relsXML(rel{"l", "slideLayout", "../slideLayouts/slideLayout1.xml"}, rel{"t", "theme", "../theme/theme1.xml"}),
		"ppt/slideLayouts/slideLayout1.xml":            `<p:sldLayout ` + officeNS + ` type="blank"><p:cSld><p:spTree>` + group + `</p:spTree></p:cSld></p:sldLayout>`,
		"ppt/slideLayouts/_rels/slideLayout1.xml.rels": relsXML(rel{"m", "slideMaster", "../slideMasters/slideMaster1.xml"}),
		"ppt/theme/theme1.xml":                         `<a:theme ` + officeNS + ` name="t"><a:themeElements><a:clrScheme name="t">` + scheme.String() + `</a:clrScheme><a:fontScheme name="t"><a:majorFont><a:latin typeface="Arial"/></a:majorFont><a:minorFont><a:latin typeface="Arial"/></a:minorFont></a:fontScheme><a:fmtScheme name="t"><a:fillStyleLst>` + fill + `</a:fillStyleLst><a:lnStyleLst>` + strings.Repeat(`<a:ln/>`, 3) + `</a:lnStyleLst><a:effectStyleLst>` + strings.Repeat(`<a:effectStyle><a:effectLst/></a:effectStyle>`, 3) + `</a:effectStyleLst><a:bgFillStyleLst>` + fill + `</a:bgFillStyleLst></a:fmtScheme></a:themeElements></a:theme>`,
		"ppt/slides/slide1.xml":                        `<p:sld ` + officeNS + `><p:cSld>` + background + `<p:spTree>` + group + `<p:sp><p:nvSpPr><p:cNvPr id="2" name="t"/><p:cNvSpPr txBox="1"/><p:nvPr/></p:nvSpPr><p:spPr><a:xfrm><a:off x="500000" y="500000"/><a:ext cx="6000000" cy="800000"/></a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom></p:spPr><p:txBody><a:bodyPr/><a:p><a:r><a:rPr lang="es" sz="2400"/><a:t>Señal</a:t></a:r></a:p></p:txBody></p:sp><p:pic><p:nvPicPr><p:cNvPr id="3" name="p"/><p:cNvPicPr/><p:nvPr/></p:nvPicPr><p:blipFill>` + blip(outside) + `</p:blipFill><p:spPr>` + shape + `</p:spPr></p:pic></p:spTree></p:cSld></p:sld>`,
		"ppt/slides/_rels/slide1.xml.rels":             relsXML(slideRels...),
		"ppt/media/pic.png":                            media,
	}, map[string]string{
		"ppt/presentation.xml": partTypes + "presentationml.presentation.main+xml", "ppt/slides/slide1.xml": partTypes + "presentationml.slide+xml",
		"ppt/slideMasters/slideMaster1.xml": partTypes + "presentationml.slideMaster+xml", "ppt/slideLayouts/slideLayout1.xml": partTypes + "presentationml.slideLayout+xml",
		"ppt/theme/theme1.xml": partTypes + "theme+xml",
	})

	// No charset is declared.
	if outside {
		docs["html"] = []byte(strings.ReplaceAll(`<!DOCTYPE html><html><head><title>t</title><link rel="stylesheet" href="BASE/style.css"><style>@import url("BASE/style.css"); div { background: url(BASE/pic.png) } @font-face { font-family: f; src: url(BASE/font.ttf) }</style><script src="BASE/script.js"></script></head>
<body background="BASE/pic.png"><p>Señal</p><img src="BASE/pic.png" width="60" height="60"><div style="width:90px;height:90px">x</div><table background="BASE/pic.png"><tr><td background="BASE/pic.png">cell</td></tr></table>
<iframe src="BASE/text.txt" width="200" height="90"></iframe><object data="BASE/pic.png" width="60" height="60"></object><embed src="BASE/text.txt" width="60" height="60"><video src="BASE/clip.mp4" poster="BASE/pic.png"></video><input type="image" src="BASE/pic.png">
<img src="data:image/png;base64,`+drawingOf(base+"/pic.png")+`" width="90" height="90"></body></html>`, "BASE", base))
	} else {
		docs["html"] = []byte(`<!DOCTYPE html><html><body><p>Señal</p><img src="data:image/png;base64,` + base64.StdEncoding.EncodeToString(magentaPicture()) + `" width="90" height="90"></body></html>`)
	}
	return docs
}

// sent asks for an Upload tool on a file.
func (c client) sent(tool, name string, data []byte, want int) []byte {
	c.t.Helper()
	return c.call("POST", "/api/tools/"+tool+"?name="+url2.QueryEscape(name), append([]byte("{}\n"), data...), want)
}

// office stands in for LibreOffice: it leaves out behind, and keeps the job.
type office struct {
	out  map[string][]byte
	job  *native.Job
	runs *int
}

func (office) Available(native.Tool) error { return nil }

func (o office) Run(_ context.Context, _ native.Tool, job native.Job) (native.Result, error) {
	*o.job = job
	*o.runs++
	return native.Result{Files: o.out}, nil
}

func officeServer(t *testing.T, token string, out map[string][]byte) (client, *native.Job, *int) {
	t.Helper()
	s, job, runs := New(testStore(t), "", signIn(t)), &native.Job{}, new(int)
	s.WithTools(office{out, job, runs}, s.pdfWorker, s.guestTools)
	return as(t, s, token), job, runs
}

func TestAnOfficeFileBecomesAPDF(t *testing.T) {
	c, job, _ := officeServer(t, "omar-topdf", map[string][]byte{"a.pdf": pdf.Sample(false)})
	for ext, want := range map[string][]string{
		"docx": {"--infilter=MS Word 2007 XML", "pdf:writer_pdf_Export"},
		"xlsx": {"--infilter=Calc MS Excel 2007 XML", "pdf:calc_pdf_Export"},
		"pptx": {"--infilter=Impress MS PowerPoint 2007 XML", "pdf:impress_pdf_Export"},
		"html": {"--infilter=HTML (StarWriter)", "pdf:writer_pdf_Export"},
	} {
		doc := officeDocs("")[ext]
		var out toolAnswer
		json.Unmarshal(c.sent("office-to-pdf", "My plan."+strings.ToUpper(ext), doc, http.StatusCreated), &out)
		if len(out.Files) != 1 || out.Files[0].Name != "My-plan.pdf" || kinds(c.history(out.Files[0].ID)) != "upload" {
			t.Errorf("%s: %+v", ext, out.Files)
		}
		if !slices.Equal(job.Args, []string{want[0], "--convert-to", want[1], "--outdir", "out", "in/a." + ext}) {
			t.Errorf("%s: args = %q", ext, job.Args)
		}
		if got := job.Files["a."+ext]; len(job.Files) != 1 || ext != "html" && !bytes.Equal(got, doc) {
			t.Errorf("%s: LibreOffice was not given the file alone", ext)
		}
	}
	c.sent("office-to-pdf", "page.htm", officeDocs("")["html"], http.StatusCreated)
}

// withTypes is an Office file with that list of what its parts are.
func withTypes(list string) []byte {
	var b bytes.Buffer
	zw := zip.NewWriter(&b)
	w, _ := zw.Create("[Content_Types].xml")
	w.Write([]byte(list))
	zw.Close()
	return b.Bytes()
}

func TestOnlyWhatItsNameSaysIsHandedToLibreOffice(t *testing.T) {
	c, _, runs := officeServer(t, "pia-topdf", map[string][]byte{"a.pdf": pdf.Sample(false)})
	docs := officeDocs("")
	main := map[string]string{"word/document.xml": partTypes + "wordprocessingml.document.main+xml"}
	bomb := pack(map[string]string{"word/document.xml": strings.Repeat("a", maxOfficeUnpacked+1)}, main)
	// It says that a part is smaller than it is.
	var liar bytes.Buffer
	zw := zip.NewWriter(&liar)
	list, _ := zw.Create("[Content_Types].xml")
	fmt.Fprintf(list, `<Types><Override PartName="/word/document.xml" ContentType="%s"/></Types>`, main["word/document.xml"])
	var packed bytes.Buffer
	fw, _ := flate.NewWriter(&packed, flate.BestSpeed)
	fw.Write(make([]byte, 1<<20))
	fw.Close()
	raw, _ := zw.CreateRaw(&zip.FileHeader{Name: "word/document.xml", Method: zip.Deflate, CompressedSize64: uint64(packed.Len()), UncompressedSize64: 10})
	raw.Write(packed.Bytes())
	zw.Close()
	many := map[string]string{}
	for i := range maxOfficeParts + 1 {
		many[fmt.Sprintf("word/%d.xml", i)] = "x"
	}
	for _, tt := range []struct {
		name string
		data []byte
		want string
	}{
		{"a.pdf", pdf.Sample(false), "Only .docx"},
		{"a.doc", []byte("\xd0\xcf\x11\xe0"), "Only .docx"},
		{"a.docm", docs["docx"], "Only .docx"},
		{"a", docs["docx"], "Only .docx"},
		{"a.docx", []byte("\xd0\xcf\x11\xe0\xa1\xb1"), "has a password or is in an old format"},
		{"a.docx", []byte("words"), "isn’t a Word file"},
		{"a.docx", docs["xlsx"], "isn’t a Word file"},
		{"a.xlsx", docs["pptx"], "isn’t an Excel file"},
		{"a.pptx", docs["html"], "isn’t a PowerPoint file"},
		{"a.docx", docs["docx"][:len(docs["docx"])/2], "isn’t a Word file"},
		{"a.docx", pack(map[string]string{"word/vbaProject.bin": "x"}, main), "has macros"},
		{"a.docx", pack(map[string]string{`word\VBAPROJECT.BIN`: "x"}, main), "has macros"},
		{"a.docx", pack(nil, map[string]string{"word/document.xml": "application/vnd.ms-word.document.macroEnabled.main+xml"}), "has macros"},
		{"a.docx", withTypes(`<Types><Override ContentType="` + main["word/document.xml"] + `"/><Override ContentType="application/vnd.ms-office.vbaProjec&#116;"/></Types>`), "has macros"},
		{"a.docx", withTypes(`<Types><Override ContentType="` + main["word/document.xml"] + `"/><Default Extension="x" ContentType="application/vnd.ms-excel.&#x6d;acrosheet+xml"/></Types>`), "has macros"},
		{"a.docx", withTypes(`<Types><!-- ` + strings.Repeat("a", maxOfficeTypes) + ` --><Override ContentType="` + main["word/document.xml"] + `"/></Types>`), "too complex"},
		{"a.docx", withTypes(`<Types><!-- ` + main["word/document.xml"] + ` --></Types>`), "isn’t a Word file"},
		{"a.docx", withTypes(`<Types><Override ContentType="` + main["word/document.xml"] + `x"/></Types>`), "isn’t a Word file"},
		{"a.docx", withTypes(`<Types><Override ContentType="` + main["word/document.xml"] + `"/>`), "isn’t a Word file"},
		{"a.docx", liar.Bytes(), "isn’t a Word file"},
		{"a.docx", bomb, "too large once unpacked"},
		{"a.docx", pack(many, main), "too complex"},
		{"a.docx", pack(map[string]string{"[content_types].xml": "x"}, main), "isn’t a Word file"},
		{"a.html", []byte("just words, 1 < 2"), "isn’t an HTML file"},
		{"a.html", []byte("<html>\x00</html>"), "isn’t an HTML file"},
		{"a.html", docs["docx"], "isn’t an HTML file"},
		{"a.html", []byte("<html>" + strings.Repeat("&", maxCleanPage/4) + "<p>"), "too complex"},
	} {
		if body := c.sent("office-to-pdf", tt.name, tt.data, http.StatusUnprocessableEntity); !strings.Contains(string(body), tt.want) {
			t.Errorf("%s: %s, want %q", tt.name, body, tt.want)
		}
	}
	if *runs != 0 {
		t.Errorf("LibreOffice ran %d times", *runs)
	}
	if n := files(c); n != 0 {
		t.Errorf("%d files were stored", n)
	}
}

func TestWhatLibreOfficeMakesIsChecked(t *testing.T) {
	doc := officeDocs("")["docx"]
	for name, tt := range map[string]struct {
		out  map[string][]byte
		want string
	}{
		"nothing":        {nil, "couldn’t be read"},
		"not a PDF":      {map[string][]byte{"a.pdf": []byte("junk")}, "couldn’t be processed"},
		"no pages":       {map[string][]byte{"a.pdf": pagesFixture(0)}, "nothing in this file"},
		"too many pages": {map[string][]byte{"a.pdf": pagesFixture(501)}, "a PDF of 501 pages"},
	} {
		c, _, _ := officeServer(t, "quim-topdf", tt.out)
		if body := c.sent("office-to-pdf", "a.docx", doc, http.StatusUnprocessableEntity); !strings.Contains(string(body), tt.want) {
			t.Errorf("%s: %s", name, body)
		}
	}
}

func TestAPictureBecomesAPDF(t *testing.T) {
	c := as(t, New(testStore(t), "", signIn(t)), "rosa-topdf")
	var photo bytes.Buffer
	jpeg.Encode(&photo, image.NewGray(image.Rect(0, 0, 40, 20)), nil)
	for name, data := range map[string][]byte{"My photo.JPG": photo.Bytes(), "a.jpeg": photo.Bytes(), "b.png": magentaPicture()} {
		var out toolAnswer
		json.Unmarshal(c.sent("image-to-pdf", name, data, http.StatusCreated), &out)
		if len(out.Files) != 1 || !strings.HasSuffix(out.Files[0].Name, ".pdf") {
			t.Fatalf("%s: %+v", name, out.Files)
		}
		var view struct{ Pages []pdf.Page }
		json.Unmarshal(c.call("GET", "/api/pdfs/"+out.Files[0].ID+"/pages", nil, http.StatusOK), &view)
		if len(view.Pages) != 1 || !strings.Contains(view.Pages[0].SVG, "/images/5") {
			t.Errorf("%s: %+v", name, view)
		}
		c.call("GET", "/api/pdfs/"+out.Files[0].ID+"/images/5", nil, http.StatusOK)
	}
	for name, tt := range map[string]struct {
		data []byte
		want string
	}{
		"a.gif": {[]byte("GIF89a"), "Only JPG and PNG"}, "a.png": {[]byte("junk"), "isn’t a JPG or PNG"}, "a.pdf": {pdf.Sample(false), "Only JPG and PNG"},
	} {
		if body := c.sent("image-to-pdf", name, tt.data, http.StatusUnprocessableEntity); !strings.Contains(string(body), tt.want) {
			t.Errorf("%s: %s", name, body)
		}
	}
}

// Only Word is open to guests. The rest say so in the server, however they are
// asked for.
func TestTheOtherConversionsAreForThoseSignedIn(t *testing.T) {
	const id = "1-a.pdf"
	sent := map[string][]byte{id: pdf.Sample(false)}
	paths := map[string]string{
		"office-to-pdf": "/api/tools/office-to-pdf?name=a.docx", "image-to-pdf": "/api/tools/image-to-pdf?name=a.png",
	}
	for _, ext := range []string{"xlsx", "pptx", "html", "png", "jpg"} {
		paths["convert/"+ext] = "/api/pdfs/" + id + "/convert?to=" + ext
	}
	s := New(testStore(t), "", signIn(t)).WithTools(runner{}, nil, nil)
	srv := httptest.NewServer(s)
	defer srv.Close()
	inside := New(testStore(t), "", signIn(t)) // what the worker checks by itself
	inside.WithTools(runner{}, inside.pdfWorker, inProcess{inside})
	inner := httptest.NewServer(inside)
	defer inner.Close()

	for tool, path := range paths {
		if registry[tool] == nil || registry[tool].Access != SignedIn {
			t.Fatalf("%s is open to guests", tool)
		}
		guestTool(t, srv.URL, tool, path, sent, http.StatusForbidden)
		guestTool(t, srv.URL, "", path, sent, http.StatusForbidden)
		for _, other := range []string{"compress", "convert/docx"} {
			if status := guestStatus(t, inner.URL, other, path, sent); status < 400 {
				t.Errorf("%s as %s = %d", tool, other, status)
			}
		}
		client{t, srv.URL}.call("POST", path, nil, http.StatusUnauthorized)
	}

	// Without its program it isn't there, and the rest is.
	off := New(testStore(t), "", signIn(t))
	c := as(t, off, "sam-topdf")
	stored := uploaded(t, c)
	c.sent("office-to-pdf", "a.docx", nil, http.StatusNotImplemented)
	for _, ext := range []string{"pptx", "png", "jpg"} {
		c.call("POST", "/api/pdfs/"+stored+"/convert?to="+ext, nil, http.StatusNotImplemented)
	}
	// Without sign-in, everything is open.
	open := httptest.NewServer(New(testStore(t), "", nil))
	defer open.Close()
	anyone := client{t, open.URL}
	stored = uploaded(t, anyone)
	anyone.converted(stored, "xlsx")
	anyone.sent("image-to-pdf", "a.png", magentaPicture(), http.StatusCreated)
}

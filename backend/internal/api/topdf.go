package api

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"io"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"

	"tinypdf/internal/native"
	"tinypdf/internal/pdf"
)

// The other way round: a file of another format is sent, and a PDF made from it
// is kept. The file itself is not.

// A picture becomes a page without any program.
var _ = registerTool(Tool{ID: "image-to-pdf", Upload: true, Run: pictureToPDF})

func pictureToPDF(_ context.Context, in *ToolInput) (*ToolResult, error) {
	switch strings.ToLower(filepath.Ext(in.Name)) {
	case ".jpg", ".jpeg", ".png":
	default:
		return nil, Refuse("Only JPG and PNG pictures can become a PDF.")
	}
	out, err := pdf.FromPicture(in.Data)
	switch {
	case errors.Is(err, pdf.ErrNotPicture):
		return nil, Refuse("This file isn’t a JPG or PNG picture, or it is damaged.")
	case errors.Is(err, pdf.ErrPictureTooLarge):
		return nil, Refuse("This picture is too large: a JPG can have up to 100 megapixels, and a PNG up to 40.")
	case err != nil:
		return nil, err
	}
	return &ToolResult{Files: []NewFile{{in.Base(), out}}}, nil
}

// Office files and web pages are laid out by LibreOffice.
var _ = registerTool(Tool{ID: "office-to-pdf", Upload: true, Needs: []native.Tool{native.LibreOffice{}}, Run: officeToPDF})

// officeKind is a format LibreOffice reads. Both filters are named, so what is
// inside a file never chooses the code that reads it.
type officeKind struct {
	label    string
	mainType string // what the main part of an Office file has to be; "" for HTML
	infilter string
	export   string
}

const officeTypes = "application/vnd.openxmlformats-officedocument."

var officeKinds = map[string]officeKind{
	"docx": {"a Word file (.docx)", officeTypes + "wordprocessingml.document.main+xml", "MS Word 2007 XML", "writer_pdf_Export"},
	"xlsx": {"an Excel file (.xlsx)", officeTypes + "spreadsheetml.sheet.main+xml", "Calc MS Excel 2007 XML", "calc_pdf_Export"},
	"pptx": {"a PowerPoint file (.pptx)", officeTypes + "presentationml.presentation.main+xml", "Impress MS PowerPoint 2007 XML", "impress_pdf_Export"},
	"html": {"an HTML file", "", "HTML (StarWriter)", "writer_pdf_Export"},
}

func officeToPDF(ctx context.Context, in *ToolInput) (*ToolResult, error) {
	ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(in.Name)), ".")
	if ext == "htm" {
		ext = "html"
	}
	kind, ok := officeKinds[ext]
	if !ok {
		return nil, Refuse("Only .docx, .xlsx, .pptx and .html files can become a PDF.")
	}
	data := in.Data
	var err error
	if ext == "html" {
		data, err = checkHTML(data)
	} else {
		err = checkOffice(data, kind)
	}
	if err != nil {
		return nil, err
	}
	res, err := in.Runner.Run(ctx, native.LibreOffice{}, native.Job{
		Args:   []string{"--infilter=" + kind.infilter, "--convert-to", "pdf:" + kind.export, "--outdir", "out", "in/a." + ext},
		Files:  map[string][]byte{"a." + ext: data},
		Limits: native.Limits{Output: int64(maxPDFSize)},
	})
	if err != nil {
		return nil, err
	}
	// It says all went well when it could not read the file.
	out, ok := res.Files["a.pdf"]
	if !ok {
		return nil, Refuse("This file couldn’t be read. It may be damaged.")
	}
	doc, err := pdf.Open(out)
	if err != nil {
		return nil, err
	}
	switch n := doc.PageCount(); {
	case n == 0:
		return nil, Refuse("There is nothing in this file to print.")
	case n > usualToolPages:
		return nil, Refuse("This would be a PDF of %d pages, and the most is %d.", n, usualToolPages)
	}
	return &ToolResult{Files: []NewFile{{in.Base(), out}}}, nil
}

// How much an Office file, which is a zip, may hold.
const (
	maxOfficeParts    = 5000
	maxOfficeUnpacked = 250 << 20
)

// checkOffice refuses a file that isn't of the kind its name says, and one with
// macros. The sandbox is what makes reading it safe, not this.
func checkOffice(data []byte, kind officeKind) error {
	if bytes.HasPrefix(data, []byte("\xd0\xcf\x11\xe0")) {
		return Refuse("This file has a password or is in an old format. Save it without a password as %s and try again.", kind.label)
	}
	notOne := Refuse("This isn’t %s, or it is damaged.", kind.label)
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return notOne
	}
	if len(zr.File) > maxOfficeParts {
		return Refuse("This file is too complex to work on.")
	}
	var types string
	unpacked, seen := uint64(0), map[string]bool{}
	for _, f := range zr.File {
		name := strings.ToLower(strings.ReplaceAll(f.Name, `\`, "/"))
		if unpacked += min(f.UncompressedSize64, maxOfficeUnpacked+1); unpacked > maxOfficeUnpacked {
			return Refuse("This file is too large once unpacked.")
		}
		if seen[name] {
			return notOne
		}
		seen[name] = true
		if strings.HasSuffix(name, "vbaproject.bin") {
			return errMacros
		}
		if name == "[content_types].xml" {
			r, err := f.Open()
			if err != nil {
				return notOne
			}
			body, err := io.ReadAll(io.LimitReader(r, 1<<20))
			r.Close()
			if err != nil {
				return notOne
			}
			types = strings.ToLower(string(body))
		}
	}
	switch {
	case strings.Contains(types, "macroenabled"), strings.Contains(types, "vbaproject"):
		return errMacros
	case !strings.Contains(types, kind.mainType):
		return notOne
	}
	return nil
}

var errMacros = Refuse("This file has macros. Save it without them and try again.")

var (
	htmlTag     = regexp.MustCompile(`(?i)<(!doctype\s+html|html|head|body|title|meta|div|p|h[1-6]|table|ul|ol|span|article|section|main)[\s>/]`)
	htmlCharset = regexp.MustCompile(`(?i)<meta[^>]*charset|<\?xml[^>]*encoding`)
)

// checkHTML refuses what isn't a web page. One that doesn't say how its letters
// are written is taken for UTF-8 when it can be, as browsers do.
func checkHTML(data []byte) ([]byte, error) {
	if bytes.IndexByte(data, 0) >= 0 || !htmlTag.Match(data) {
		return nil, Refuse("This isn’t an HTML file, or it isn’t saved as UTF-8.")
	}
	if utf8.Valid(data) && !htmlCharset.Match(data) {
		return append([]byte(`<meta charset="utf-8">`), bytes.TrimPrefix(data, []byte("\ufeff"))...), nil
	}
	return data, nil
}

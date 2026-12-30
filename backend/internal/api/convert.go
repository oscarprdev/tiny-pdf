package api

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"time"

	"tinypdf/internal/document"
	"tinypdf/internal/native"
	"tinypdf/internal/pdf"
	"tinypdf/internal/storage"
)

// The formats a PDF is converted to besides Word, which is a document the app
// can edit and lives in docs.go. The PDF is only read.

// HTML has the same text and pictures as Word, as a web page.
var _ = registerTool(Tool{ID: "convert/html", Run: toHTML})

func toHTML(_ context.Context, in *ToolInput) (*ToolResult, error) {
	content, images, err := in.Doc.Extract()
	if errors.Is(err, document.ErrEmpty) {
		return nil, Refuse("There is no text or picture in this PDF to convert.")
	}
	if err != nil {
		return nil, err
	}
	page, err := document.HTML(content, in.Base(), func(name string) ([]byte, error) {
		if data, ok := images[name]; ok {
			return data, nil
		}
		return nil, storage.ErrNotFound
	}, maxPDFSize)
	if errors.Is(err, document.ErrTooLarge) {
		return nil, Refuse("This page would take more than %d MB with its pictures. Split the PDF first.", maxPDFSize>>20)
	}
	if err != nil {
		return nil, err
	}
	return &ToolResult{Ext: "html", Files: []NewFile{{in.Base(), page}}}, nil
}

// Excel has the text in cells, a sheet for each page. The cells are guessed from
// where the text is, see pdf.Sheets.
var _ = registerTool(Tool{ID: "convert/xlsx", Run: toXlsx})

func toXlsx(_ context.Context, in *ToolInput) (*ToolResult, error) {
	sheets := in.Doc.Sheets()
	if len(sheets) == 0 {
		return nil, Refuse("There is no text in this PDF to convert. A scanned page is a picture of text.")
	}
	data, err := document.Xlsx(sheets)
	if err != nil {
		return nil, err
	}
	return &ToolResult{Ext: "xlsx", Files: []NewFile{{in.Base(), data}}}, nil
}

// Pictures of the pages, by Poppler. One page is one picture, and several come
// in a zip.
var (
	_ = registerTool(Tool{ID: "convert/png", Needs: []native.Tool{native.PDFToPPM{}}, Limits: pictureLimits, Run: toPictures("png", "-png")})
	_ = registerTool(Tool{ID: "convert/jpg", Needs: []native.Tool{native.PDFToPPM{}}, Limits: pictureLimits, Run: toPictures("jpg", "-jpeg", "-jpegopt", "quality=88")})
)

var pictureLimits = ToolLimits{Pages: maxDrawnPages, Time: 3 * time.Minute}

func toPictures(ext string, format ...string) func(context.Context, *ToolInput) (*ToolResult, error) {
	return func(ctx context.Context, in *ToolInput) (*ToolResult, error) {
		// Fewer dots on a large page, whose picture would not fit in memory.
		dpi := min(pictureDPI, maxPictureSide*72/max(in.Doc.LongestSide(), 1))
		args := append([]string{"-r", strconv.FormatFloat(dpi, 'f', 3, 64), "-cropbox"}, format...)
		res, err := in.Runner.Run(ctx, native.PDFToPPM{}, native.Job{
			Args:   append(args, "in/a.pdf", "out/page"),
			Files:  map[string][]byte{"a.pdf": in.Data},
			Limits: native.Limits{Time: pictureLimits.Time, Output: int64(maxPDFSize)},
		})
		if errors.Is(err, native.ErrOutput) {
			return nil, picturesTooLarge(ext)
		}
		if err != nil {
			return nil, err
		}
		pages := in.Doc.PageCount()
		if len(res.Files) != pages {
			return nil, errors.New("convert: there isn't a picture for each page")
		}
		names := slices.Sorted(maps.Keys(res.Files)) // their numbers are all as long
		if pages == 1 {
			return &ToolResult{Ext: ext, Files: []NewFile{{in.Base(), res.Files[names[0]]}}}, nil
		}
		var b bytes.Buffer
		zw := zip.NewWriter(&b)
		for i, name := range names {
			if !isKind(ext, res.Files[name]) {
				return nil, errors.New("convert: a page is not a picture")
			}
			w, err := zw.CreateHeader(&zip.FileHeader{
				Name:   fmt.Sprintf("%s-page-%0*d.%s", in.Base(), max(2, len(strconv.Itoa(pages))), i+1, ext),
				Method: zip.Store, // they are compressed already
			})
			if err != nil {
				return nil, err
			}
			if _, err := w.Write(res.Files[name]); err != nil {
				return nil, err
			}
			delete(res.Files, name)
		}
		if err := zw.Close(); err != nil {
			return nil, err
		}
		if b.Len() > maxPDFSize {
			return nil, picturesTooLarge(ext)
		}
		return &ToolResult{Ext: "zip", Files: []NewFile{{in.Base() + "-" + ext, b.Bytes()}}}, nil
	}
}

func picturesTooLarge(ext string) error {
	what := "Try JPG, or split the PDF first."
	if ext == "jpg" {
		what = "Split the PDF first."
	}
	return Refuse("The pictures of these pages take more than %d MB. %s", maxPDFSize>>20, what)
}

// PowerPoint is made by LibreOffice, a slide for each page. It reads the page as
// a drawing, so text is still text, each line in a box of its own. It also paints
// the text a page hides, as that of a recognized scan, so that is taken out of
// what it reads.
var _ = registerTool(Tool{
	ID:     "convert/pptx",
	Needs:  []native.Tool{native.LibreOffice{}},
	Limits: ToolLimits{Pages: maxDrawnPages, Time: maxToolTime},
	Run:    toPptx,
})

var slideFile = regexp.MustCompile(`^ppt/slides/slide[0-9]+\.xml$`)

func toPptx(ctx context.Context, in *ToolInput) (*ToolResult, error) {
	data, err := in.Doc.WithoutHiddenText(ctx, maxPDFSize)
	switch {
	case errors.Is(err, pdf.ErrMarkedTooLarge):
		return nil, Refuse("This PDF is too large to make slides from. Split it first.")
	case errors.Is(err, pdf.ErrTooMuchToMark):
		return nil, Refuse("This PDF has too much on its pages to make slides from. Split it first.")
	case err != nil:
		return nil, err
	}
	if data == nil {
		data = in.Data
	}
	res, err := in.Runner.Run(ctx, native.LibreOffice{}, native.Job{
		Args:   []string{"--infilter=impress_pdf_import", "--convert-to", "pptx:Impress MS PowerPoint 2007 XML", "--outdir", "out", "in/a.pdf"},
		Files:  map[string][]byte{"a.pdf": data},
		Limits: native.Limits{Time: maxToolTime, Output: int64(maxPDFSize)},
	})
	if err != nil {
		return nil, err
	}
	// It says all went well when nothing was made.
	out := res.Files["a.pptx"]
	zr, err := zip.NewReader(bytes.NewReader(out), int64(len(out)))
	if err != nil {
		return nil, errors.New("convert: no slides were made")
	}
	slides := 0
	for _, f := range zr.File {
		if slideFile.MatchString(f.Name) {
			slides++
		}
	}
	if slides != in.Doc.PageCount() {
		return nil, errors.New("convert: there isn't a slide for each page")
	}
	return &ToolResult{Ext: "pptx", Files: []NewFile{{in.Base(), out}}}, nil
}

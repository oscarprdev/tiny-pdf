package api

import (
	"context"
	"errors"
	"math"
	"slices"
	"strconv"
	"strings"

	"tinypdf/internal/native"
	"tinypdf/internal/pdf"
)

// OCR makes a copy of a scanned PDF whose words can be selected and searched.
// Poppler draws each page that has no text, Tesseract reads the picture and
// writes a page of invisible text, and that is drawn over the page it came from
// (pdf.AddTextLayers), which looks as it did. The body is
//
//	{"languages": ["eng", "spa"]}
//
// and English without one. It is heavy, so only those signed in may use it.
var _ = registerTool(Tool{
	ID:     "ocr",
	Needs:  []native.Tool{native.PDFToPPM{}, native.Tesseract{}},
	Limits: ToolLimits{Time: maxToolTime, Files: 1, Output: maxPDFSize},
	Run:    recognizeText,
})

// ocrLanguages are those the image ships, see the Dockerfile.
var ocrLanguages = []string{"eng", "spa"}

// recognition is what the page is told about the pages of the PDF.
type recognition struct {
	Pages      int `json:"pages"`      // all of them
	Recognized int `json:"recognized"` // got text
	Skipped    int `json:"skipped"`    // had text already
	Empty      int `json:"empty"`      // had none, and none was found
	Unread     int `json:"unread"`     // couldn't be read whole, and were left as they are
}

// ocrLanguage is what Tesseract is told to read, as in "eng+spa". Only the
// names above ever reach it.
func ocrLanguage(in *ToolInput) (string, error) {
	var opts struct {
		Languages []string `json:"languages"`
	}
	if err := in.Options(&opts); err != nil {
		return "", err
	}
	if opts.Languages == nil {
		return ocrLanguages[0], nil
	}
	var asked []string
	for _, l := range ocrLanguages {
		if slices.Contains(opts.Languages, l) {
			asked = append(asked, l)
		}
	}
	unknown := slices.ContainsFunc(opts.Languages, func(l string) bool { return !slices.Contains(ocrLanguages, l) })
	if len(asked) == 0 || unknown {
		return "", Refuse("Text can be recognized in English, Spanish or both.")
	}
	return strings.Join(asked, "+"), nil
}

func recognizeText(ctx context.Context, in *ToolInput) (*ToolResult, error) {
	language, err := ocrLanguage(in)
	if err != nil {
		return nil, err
	}
	pages := in.Doc.PageCount()
	if pages == 0 {
		return nil, Refuse("This PDF has no pages.")
	}
	todo, unread := in.Doc.PagesWithoutText()
	if len(todo) > maxOCRPages {
		return nil, Refuse("%d pages of this PDF have no text, and OCR takes up to %d at a time. Split the PDF first.", len(todo), maxOCRPages)
	}
	// Every page is looked at before the first one is read, which takes long.
	dots := make([]float64, len(todo))
	for i, page := range todo {
		w, h := in.Doc.ShownSize(page)
		dots[i] = min(ocrDPI, maxPictureSide*72/max(w, h, 1))
		if dots[i] < minOCRDPI {
			return nil, Refuse("Page %d is too large to recognize: a page can be up to %d inches on a side.", page+1, int(maxPictureSide/minOCRDPI))
		}
	}

	layers := map[int]*pdf.Doc{}
	for i, page := range todo {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		layer, err := readPage(ctx, in, page, dots[i], language)
		if err != nil {
			return nil, err
		}
		if hasText(layer) {
			layers[page] = layer
		}
	}
	info := recognition{Pages: pages, Recognized: len(layers), Skipped: pages - len(todo) - len(unread), Empty: len(todo) - len(layers), Unread: len(unread)}
	if len(layers) == 0 {
		return &ToolResult{Info: info}, nil
	}

	out, err := in.Doc.AddTextLayers(ctx, layers, maxPDFSize)
	switch {
	case errors.Is(err, pdf.ErrUnmarkable):
		return nil, Refuse("Part of this PDF can’t be read, so text can’t be added to it.")
	case errors.Is(err, pdf.ErrTooMuchToMark):
		return nil, Refuse("This PDF has too much on its pages to add text to.")
	case errors.Is(err, pdf.ErrMarkedTooLarge):
		return nil, native.ErrOutput
	case err != nil:
		return nil, err
	}
	made, err := pdf.Open(out)
	if err != nil || made.PageCount() != pages {
		return nil, errors.New("ocr: the result is not the same document")
	}
	return &ToolResult{Files: []NewFile{{Name: in.Base() + "-ocr", Data: out}}, Info: info}, nil
}

// hasText tells whether every page of d writes text, as a layer with words does.
func hasText(d *pdf.Doc) bool {
	without, unread := d.PagesWithoutText()
	return len(without)+len(unread) == 0
}

// readPage draws the page, from 0, at dpi and has Tesseract write its text.
func readPage(ctx context.Context, in *ToolInput, page int, dpi float64, language string) (*pdf.Doc, error) {
	n := strconv.Itoa(page + 1)
	// As the app shows it: cropped and turned.
	drawn, err := in.Runner.Run(ctx, native.PDFToPPM{}, native.Job{
		Args:   []string{"-r", strconv.FormatFloat(dpi, 'f', 3, 64), "-cropbox", "-gray", "-png", "-f", n, "-l", n, "-singlefile", "in/a.pdf", "out/page"},
		Files:  map[string][]byte{"a.pdf": in.Data},
		Limits: native.Limits{Time: ocrPageTime},
	})
	if err != nil {
		return nil, err
	}
	picture := drawn.Files["page.png"]
	if picture == nil {
		return nil, errors.New("ocr: the page was not drawn")
	}
	read, err := in.Runner.Run(ctx, native.Tesseract{}, native.Job{
		Args:   []string{"in/page.png", "out/page", "-l", language, "--dpi", strconv.Itoa(int(math.Round(dpi))), "-c", "textonly_pdf=1", "pdf"},
		Files:  map[string][]byte{"page.png": picture},
		Limits: native.Limits{Time: ocrPageTime},
	})
	if err != nil {
		return nil, err
	}
	layer, err := pdf.Open(read.Files["page.pdf"])
	if err != nil || layer.PageCount() != 1 {
		return nil, errors.New("ocr: no page of text was written")
	}
	return layer, nil
}

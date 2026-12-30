package api

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"

	"tinypdf/internal/pdf"
)

// Sign draw puts a signature drawn by hand on a page, as a picture, in a copy of
// the PDF. It is a mark, not a digital signature: nothing proves who drew it.
var _ = registerTool(Tool{
	ID:        "sign-draw",
	Access:    Guests,
	Protected: protectedSigning,
	// Only the page it goes on is worked on.
	Limits: ToolLimits{Pages: maxSignPages, Files: 1, Output: maxPDFSize},
	Run:    signDraw,
})

const protectedSigning = "This PDF is protected, so it can’t be signed here. Remove its password first."

const noDrawing = "Draw your signature first."

type signDrawOptions struct {
	Page  int     `json:"page"` // from 1
	X     float64 `json:"x"`    // the top left corner and the width, in
	Y     float64 `json:"y"`    // fractions of the page as it is shown
	Width float64 `json:"width"`
	Image []byte  `json:"image"` // a PNG
}

func signDraw(_ context.Context, in *ToolInput) (*ToolResult, error) {
	var opts signDrawOptions
	if err := in.Options(&opts); err != nil {
		return nil, err
	}
	img, err := readDrawing(opts.Image)
	if err != nil {
		return nil, err
	}
	out, err := in.Doc.Stamp(opts.Page-1, img, opts.X, opts.Y, opts.Width)
	switch {
	case errors.Is(err, pdf.ErrNoPage):
		return nil, Refuse("This PDF has no page %d.", opts.Page)
	case errors.Is(err, pdf.ErrOffPage):
		return nil, Refuse("The signature has to be inside the page.")
	case err != nil:
		return nil, err
	}
	return &ToolResult{Files: []NewFile{{in.Base() + "-signed", out}}}, nil
}

// readDrawing decodes the picture of a signature, which has to show something.
func readDrawing(data []byte) (image.Image, error) {
	switch {
	case len(data) == 0:
		return nil, Refuse(noDrawing)
	case len(data) > maxDrawing:
		return nil, Refuse("The picture of a signature can take up to %d MB.", maxDrawing>>20)
	}
	// The size is read from the header, before anything is made to hold it.
	config, err := png.DecodeConfig(bytes.NewReader(data))
	if err == nil && (config.Width > maxDrawingSide || config.Height > maxDrawingSide) {
		return nil, Refuse("The picture of a signature can be up to %d by %d pixels.", maxDrawingSide, maxDrawingSide)
	}
	var img image.Image
	if err == nil {
		img, err = png.Decode(bytes.NewReader(data))
	}
	if err != nil {
		return nil, Refuse("The signature has to be a PNG picture.")
	}
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if _, _, _, a := img.At(x, y).RGBA(); a != 0 {
				return img, nil
			}
		}
	}
	return nil, Refuse(noDrawing)
}

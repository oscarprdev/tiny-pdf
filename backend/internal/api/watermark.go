package api

import (
	"context"
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"

	"tinypdf/internal/native"
	"tinypdf/internal/pdf"
)

// Watermarking makes a new PDF with a line of gray text, or a picture, over
// every page. The body is
//
//	{"text": "Draft"} or {"image": "<base64 of a PNG or JPEG>"}
//
// and optionally "position" (one of nine places), "size" (the width of the mark
// as a percent of the page's), "opacity" (percent) and "rotation" (degrees,
// counterclockwise). It runs on the Go engine, so it needs no program.

var _ = registerTool(Tool{ID: "watermark", Access: Guests, Limits: ToolLimits{Pages: maxWatermarkPages, Files: 1, Output: maxPDFSize}, Run: watermark})

// places are the anchors of a mark: left to right, then top to bottom.
var places = map[string][2]int{
	"top-left": {-1, -1}, "top": {0, -1}, "top-right": {1, -1},
	"left": {-1, 0}, "center": {0, 0}, "right": {1, 0},
	"bottom-left": {-1, 1}, "bottom": {0, 1}, "bottom-right": {1, 1},
}

type watermarkOptions struct {
	Text     string   `json:"text"`
	Image    []byte   `json:"image"`
	Position string   `json:"position"`
	Size     *float64 `json:"size"` // nil when not said, as 0 is a rotation
	Opacity  *float64 `json:"opacity"`
	Rotation *float64 `json:"rotation"`
}

// placement is where the options put the mark, with what they leave out.
func (o watermarkOptions) placement() (pdf.Placement, error) {
	none := pdf.Placement{}
	or := func(v *float64, usual float64) float64 {
		if v != nil {
			return *v
		}
		return usual
	}
	position := o.Position
	if position == "" {
		position = "center"
	}
	at, ok := places[position]
	size, opacity, rotation := or(o.Size, 50), or(o.Opacity, 30), or(o.Rotation, 45)
	switch {
	case !ok:
		return none, Refuse("The position is one of nine places, from top-left through center to bottom-right.")
	case size < 5 || size > 100:
		return none, Refuse("The size is between 5%% and 100%% of the page’s width.")
	case opacity < 5 || opacity > 100:
		return none, Refuse("The opacity is between 5%% and 100%%.")
	case rotation < -180 || rotation > 180:
		return none, Refuse("The rotation is between -180° and 180°.")
	}
	return pdf.Placement{Across: at[0], Down: at[1], Size: size / 100, Opacity: opacity / 100, Rotation: rotation}, nil
}

// stamp is what the options ask to draw: exactly one of a text and a picture.
func (o watermarkOptions) stamp() (pdf.Stamp, error) {
	none := pdf.Stamp{}
	text := strings.TrimSpace(o.Text)
	switch {
	case text == "" && len(o.Image) == 0:
		return none, Refuse("Write a text or choose a picture.")
	case text != "" && len(o.Image) > 0:
		return none, Refuse("Send a text or a picture, not both.")
	case utf8.RuneCountInString(text) > maxWatermarkText:
		return none, Refuse("The text can have up to %d characters.", maxWatermarkText)
	case strings.ContainsFunc(text, unicode.IsControl):
		return none, Refuse("The text has to be one line, without tabs or other control characters.")
	case len(o.Image) > maxWatermarkImage:
		return none, Refuse("The picture can be up to %d MB.", maxWatermarkImage>>20)
	}
	var stamp pdf.Stamp
	var err error
	if text != "" {
		stamp, err = pdf.TextStamp(text)
	} else {
		stamp, err = pdf.ImageStamp(o.Image)
	}
	var unwritable *pdf.UnwritableError
	switch {
	case errors.As(err, &unwritable):
		return none, Refuse("A text watermark can’t write “%c”. Send it as a picture instead.", unwritable.Rune)
	case errors.Is(err, pdf.ErrPictureKind):
		return none, Refuse("The picture has to be a PNG or JPEG.")
	case errors.Is(err, pdf.ErrPictureSize):
		return none, Refuse("The picture can be up to %d pixels on a side and %d megapixels.", pdf.MaxStampSide, pdf.MaxStampPixels>>20)
	case errors.Is(err, pdf.ErrPictureScans):
		return none, Refuse("The picture is saved in too many passes. Save it again as a PNG.")
	case errors.Is(err, pdf.ErrPictureBroken):
		return none, Refuse("The picture is damaged.")
	}
	return stamp, err
}

func watermark(ctx context.Context, in *ToolInput) (*ToolResult, error) {
	var opts watermarkOptions
	if err := in.Options(&opts); err != nil {
		return nil, err
	}
	placement, err := opts.placement()
	if err != nil {
		return nil, err
	}
	stamp, err := opts.stamp()
	if err != nil {
		return nil, err
	}
	if in.Doc.PageCount() == 0 {
		return nil, Refuse("This PDF has no pages.")
	}

	out, err := in.Doc.Watermark(ctx, stamp, placement, maxPDFSize)
	switch {
	case errors.Is(err, pdf.ErrUnmarkable):
		return nil, Refuse("Part of this PDF can’t be read, so it can’t be watermarked.")
	case errors.Is(err, pdf.ErrTooMuchToMark):
		return nil, Refuse("This PDF has too much on its pages to watermark.")
	case errors.Is(err, pdf.ErrMarkedTooLarge):
		return nil, native.ErrOutput
	case err != nil:
		return nil, err
	}
	return &ToolResult{Files: []NewFile{{Name: in.Base() + "-watermarked", Data: out}}}, nil
}

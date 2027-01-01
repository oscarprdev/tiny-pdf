package api

import (
	"context"
	"errors"
	"slices"

	"tinypdf/internal/pdf"
)

// Organizing makes a new PDF of the pages of one, in the order asked for:
// pages can be left out, repeated and turned. The body is
//
//	{"pages": [{"page": 3}, {"page": 1, "rotate": 90}]}
//
// with pages counted from 1 and rotate in degrees clockwise, on top of the
// page's own. It runs on the Go engine, so it needs no program.

var _ = registerTool(Tool{ID: "organize", Access: Guests, Limits: ToolLimits{Pages: maxOrganize, Files: 1}, Run: organize})

func organize(_ context.Context, in *ToolInput) (*ToolResult, error) {
	var opts struct {
		Pages []struct {
			Page   int `json:"page"`
			Rotate int `json:"rotate"`
		} `json:"pages"`
	}
	if err := in.Options(&opts); err != nil {
		return nil, err
	}
	total := in.Doc.PageCount()
	switch n := len(opts.Pages); {
	case n == 0:
		return nil, Refuse("Keep at least one page.")
	case n > maxOrganize:
		return nil, Refuse("That would make a PDF of %d pages. It can have up to %d.", n, maxOrganize)
	}
	picks := make([]pdf.PagePick, len(opts.Pages))
	same := len(picks) == total
	for i, p := range opts.Pages {
		if p.Page < 1 || p.Page > total {
			return nil, Refuse("This PDF has %d pages, so there is no page %d.", total, p.Page)
		}
		if !slices.Contains([]int{0, 90, 180, 270}, p.Rotate) {
			return nil, Refuse("Pages turn in steps of 90°.")
		}
		picks[i] = pdf.PagePick{Index: p.Page - 1, Rotate: p.Rotate}
		same = same && p.Page == i+1 && p.Rotate == 0
	}
	if same {
		return nil, Refuse("Nothing would change. Move, turn, copy or delete a page first.")
	}

	out, err := in.Doc.Organize(picks)
	switch {
	case errors.Is(err, pdf.ErrInseparable):
		return nil, Refuse("%s", pageFailure(err))
	case errors.Is(err, pdf.ErrTooMuchToRepeat):
		return nil, Refuse("That’s too much to copy. Keep fewer pages or copies.")
	case err != nil:
		return nil, err
	}
	return &ToolResult{Files: []NewFile{{Name: in.Base() + "-organized", Data: out}}}, nil
}

// pageFailure words why a PDF could not be made of some pages of another.
func pageFailure(err error) string {
	switch {
	case errors.Is(err, pdf.ErrInseparable):
		return "Part of this PDF can’t be read, so pages can’t be left out of it."
	case errors.Is(err, pdf.ErrTooMuchToRepeat):
		return "These pages hold too much to copy into a new PDF."
	}
	return err.Error()
}

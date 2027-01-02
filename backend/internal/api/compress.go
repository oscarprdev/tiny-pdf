package api

import (
	"context"
	"errors"

	"tinypdf/internal/native"
	"tinypdf/internal/pdf"
)

// Compress makes a smaller copy of a PDF. The JPEG images are re-encoded where
// that costs little (pdf.RecompressImages), then qpdf writes the file again:
// objects packed into compressed streams, streams compressed harder, and
// nothing that is no longer used. No page is drawn, so guests may use it.
var _ = registerTool(Tool{
	ID:     "compress",
	Access: Guests,
	Needs:  []native.Tool{native.QPDF{}},
	// Compressing is never worth a signature, so it refuses on its own.
	KeepsSigned: true,
	Run:         compressPDF,
})

// compression is what the page is told: the sizes in bytes, and how many images
// lost some quality for it.
type compression struct {
	Before int `json:"before"`
	After  int `json:"after"`
	Images int `json:"images"`
}

// What qpdf exits with when it did the work but had something to say about the
// file. It may have guessed at what is damaged, and nothing here could tell what
// the copy lost, so there is none.
const qpdfWarnings = 3

var qpdfCompress = []string{
	"--object-streams=generate",
	"--compress-streams=y",
	"--decode-level=generalized", // never an image's own compression
	"--recompress-flate",
	"--compression-level=9",
	"in/a.pdf", "out/a.pdf",
}

func compressPDF(ctx context.Context, in *ToolInput) (*ToolResult, error) {
	if in.Doc.Signed() {
		return nil, Refuse("This PDF is digitally signed, and compressing it would break the signature.")
	}
	data, images, err := in.Doc.RecompressImages(ctx)
	if err != nil {
		return nil, err
	}
	// qpdf reads the tables alone, so a rebuilt file gets a complete one.
	if images == 0 {
		if data, err = in.Doc.Repaired(); err != nil {
			return nil, err
		}
	}
	res, err := in.Runner.Run(ctx, native.QPDF{}, native.Job{
		Args:  qpdfCompress,
		Files: map[string][]byte{"a.pdf": data},
		// The time left to the tool, which ends ctx sooner, not the minute a
		// program gets by default.
		Limits: native.Limits{Time: usualToolTime},
	})
	var exit *native.ExitError
	if errors.As(err, &exit) && exit.Code == qpdfWarnings {
		return nil, Refuse("This PDF has errors, so it can’t be compressed safely.")
	}
	if err != nil {
		return nil, err
	}
	out := res.Files["a.pdf"]
	// Nothing to gain: no file, and the size stays.
	if len(out) >= len(in.Data) {
		return &ToolResult{Info: compression{Before: len(in.Data), After: len(in.Data)}}, nil
	}
	// A copy that doesn't open, or has lost pages, is no copy.
	made, err := pdf.Open(out)
	if err != nil || made.PageCount() != in.Doc.PageCount() {
		return nil, errors.New("compress: the result is not the same document")
	}
	return &ToolResult{
		Files: []NewFile{{Name: in.Base() + "-compressed", Data: out}},
		Info:  compression{Before: len(in.Data), After: len(out), Images: images},
	}, nil
}

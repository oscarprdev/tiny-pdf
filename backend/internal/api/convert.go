package api

import (
	"context"
	"errors"

	"tinypdf/internal/document"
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
	page := document.HTML(content, in.Base(), func(name string) ([]byte, error) {
		if data, ok := images[name]; ok {
			return data, nil
		}
		return nil, storage.ErrNotFound
	})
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

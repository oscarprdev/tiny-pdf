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

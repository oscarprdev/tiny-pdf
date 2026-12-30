package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"tinypdf/internal/pdf"
)

// signedSample passes for a signed PDF: it has a line of text, a field to fill
// and a signature field with a signature that means nothing.
func signedSample() []byte {
	content := "BT /Helv 22 Tf 72 730 Td (Signed text) Tj ET"
	return classic(
		"<< /Type /Catalog /Pages 2 0 R /AcroForm << /Fields [6 0 R 7 0 R] /DA (/Helv 0 Tf 0 g) /DR << /Font << /Helv 5 0 R >> >> >> >>",
		"<< /Type /Pages /Kids [3 0 R 8 0 R] /Count 2 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Contents 4 0 R /Resources << /Font << /Helv 5 0 R >> >> /Annots [6 0 R] >>",
		"<< /Length 44 >>\nstream\n"+content+"\nendstream",
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>",
		"<< /Type /Annot /Subtype /Widget /FT /Tx /T (name) /V (Ada) /Rect [150 680 450 700] >>",
		"<< /FT /Sig /T (signature) /V << /Type /Sig /ByteRange [0 10 20 30] /Contents <00> >> >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] >>",
	)
}

func TestASignedPDFIsNotChangedUnasked(t *testing.T) {
	s := New(testStore(t), "", signIn(t))
	s.WithTools(&protectingQPDF{out: protectedSample()}, s.pdfWorker, s.guestTools)
	c := as(t, s, "sam-signed")
	signed := uploadPDF(t, c, signedSample())
	time.Sleep(2 * time.Millisecond) // ids are the time and the name
	plain := uploaded(t, c)
	time.Sleep(2 * time.Millisecond)
	// A merged one, for what is done to the PDFs inside a document. It differs, or
	// it would be taken for the first one sent twice.
	merged := uploadPDF(t, c, append(signedSample(), "% to merge\n"...))
	c.call("POST", "/api/pdfs/"+merged+"/merge?signed=break&source="+plain, nil, http.StatusOK)

	text := pdf.TextRequest{Start: &pdf.TextPos{Run: 3}, End: &pdf.TextPos{Run: 3, Offset: 6}, Selected: "Signed"}
	cut := pdf.PieceMove{X: 0.08, Y: 0.05, W: 0.6, H: 0.06, DY: 0.2}
	sources := func(ids ...string) map[string]any { return map[string]any{"sources": ids} }
	for _, tt := range []struct {
		name, method, path, of string // of is the PDF the request would change
		body                   any
		want                   int
	}{
		{"fields", "PUT", "/api/pdfs/" + signed + "/fields", signed, map[string]string{"name": "Linus"}, http.StatusOK},
		{"text", "POST", "/api/pdfs/" + signed + "/text", signed, text, http.StatusOK},
		{"cut", "POST", "/api/pdfs/" + signed + "/cut", signed, cut, http.StatusOK},
		{"merging into it", "POST", "/api/pdfs/" + signed + "/merge?source=" + plain, signed, nil, http.StatusOK},
		{"merging it into another", "POST", "/api/pdfs/" + plain + "/merge?source=" + signed, plain, nil, http.StatusOK},
		{"merging a sent one", "POST", "/api/pdfs/" + plain + "/merge?name=b.pdf", plain, signedSample(), http.StatusOK},
		{"moving a part", "POST", "/api/pdfs/" + merged + "/parts/0/move?to=1", merged, nil, http.StatusOK},
		{"splitting a part", "POST", "/api/pdfs/" + merged + "/parts/1/split", merged, nil, http.StatusOK},
		{"removing a part", "DELETE", "/api/pdfs/" + merged + "/parts/1", merged, nil, http.StatusOK},
		{"combine", "POST", "/api/pdfs/" + signed + "/combine", "", sources(plain), http.StatusCreated},
		{"combine as a source", "POST", "/api/pdfs/" + plain + "/combine", "", sources(signed), http.StatusCreated},
		{"split", "POST", "/api/pdfs/" + signed + "/split", "", map[string]string{"mode": "pages"}, http.StatusCreated},
		{"protect", "POST", "/api/pdfs/" + signed + "/tools/protect", "", protectOptions{OpenPassword: "sesame"}, http.StatusCreated},
		{"a tool that says nothing", "POST", "/api/pdfs/" + signed + "/tools/test-light", "", nil, http.StatusCreated},
	} {
		t.Run(tt.name, func(t *testing.T) {
			c := client{t, c.url}
			var before []byte
			if tt.of != "" {
				before = c.call("GET", "/api/pdfs/"+tt.of, nil, http.StatusOK)
			}
			count := listed(c)

			body := c.call(tt.method, tt.path, tt.body, http.StatusPreconditionRequired)
			if !strings.Contains(string(body), "This PDF is digitally signed. What is made from it won’t carry a valid signature.") {
				t.Errorf("answer = %s", body)
			}
			if tt.of != "" && !bytes.Equal(c.call("GET", "/api/pdfs/"+tt.of, nil, http.StatusOK), before) {
				t.Error("it changed without being asked")
			}
			if got := listed(c); got != count {
				t.Errorf("files went from %d to %d", count, got)
			}

			sep := "?"
			if strings.Contains(tt.path, "?") {
				sep = "&"
			}
			c.call(tt.method, tt.path+sep+"signed=break", tt.body, tt.want)
		})
	}
}

func TestSignedToolsAndKeptBytes(t *testing.T) {
	c := as(t, New(testStore(t), "", signIn(t)), "sid-signed")
	data := signedSample()
	id := uploadPDF(t, c, data)
	same := func(what string, got []byte) {
		t.Helper()
		if !bytes.Equal(got, data) {
			t.Errorf("%s: the signed bytes changed", what)
		}
	}
	same("viewing", c.call("GET", "/api/pdfs/"+id, nil, http.StatusOK))
	c.call("GET", "/api/pdfs/"+id+"/pages", nil, http.StatusOK)
	c.call("GET", "/api/pdfs/"+id+"/fields", nil, http.StatusOK)
	same("downloading", c.call("GET", "/api/pdfs/"+id+"?download=1", nil, http.StatusOK))
	same("its version", c.call("GET", "/api/pdfs/"+id+"/history/"+c.history(id)[0].ID, nil, http.StatusOK))
	var renamed File
	json.Unmarshal(c.call("PATCH", "/api/pdfs/"+id, map[string]string{"name": "kept"}, http.StatusOK), &renamed)
	same("renamed", c.call("GET", "/api/pdfs/"+renamed.ID, nil, http.StatusOK))

	// A tool that hands back what it was given has it stored as it is.
	made := c.tool(renamed.ID, "test-keeps", nil, http.StatusCreated).Files[0]
	same("made by a tool", c.call("GET", "/api/pdfs/"+made.ID+"?download=1", nil, http.StatusOK))
}

var _ = registerTool(Tool{ID: "test-keeps", KeepsSigned: true, Run: func(_ context.Context, in *ToolInput) (*ToolResult, error) {
	return &ToolResult{Files: []NewFile{{in.Base() + "-kept", in.Data}}}, nil
}})

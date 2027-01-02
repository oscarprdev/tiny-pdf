package api

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"testing"

	"tinypdf/internal/native"
	"tinypdf/internal/pdf"
)

// keptJob keeps what a program was given, and fails.
type keptJob struct{ job *native.Job }

func (keptJob) Available(native.Tool) error { return nil }

func (k keptJob) Run(_ context.Context, _ native.Tool, job native.Job) (native.Result, error) {
	*k.job = job
	return native.Result{}, native.ErrFailed
}

// incomplete is a PDF of two pages saved with an incomplete table.
func incomplete() []byte {
	base := classic(
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R 4 0 R] /Count 2 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] >>",
	)
	base = base[:bytes.LastIndex(base, []byte("startxref"))]
	b := bytes.NewBuffer(append(base, "startxref\n0\n%%EOF\n"...))
	off := b.Len()
	b.WriteString("1 0 obj\n<< /Type /Catalog /Pages 2 0 R >>\nendobj\n")
	xref := b.Len()
	fmt.Fprintf(b, "xref\n1 1\n%010d 00000 n\r\ntrailer\n<< /Size 5 /Root 1 0 R /Prev 0 >>\nstartxref\n%d\n%%%%EOF\n", off, xref)
	return b.Bytes()
}

// A program reads the tables alone, so it is given a file with a complete one.
func TestProgramsAreGivenTheRecoveredPDF(t *testing.T) {
	stored := incomplete()
	d, err := pdf.Open(stored)
	if err != nil || d.PageCount() != 2 {
		t.Fatalf("fixture: %v", err)
	}
	want, err := d.Repaired()
	if err != nil || bytes.Equal(want, stored) {
		t.Fatalf("fixture has nothing to repair: %v", err)
	}
	var job native.Job
	c, _ := compressServer(t, keptJob{&job}, "rhea-recover")
	id := uploadPDF(t, c, stored)

	for tool, options := range map[string]string{
		"tools/protect":   `{"openPassword":"secret"}`,
		"tools/compress":  "",
		"convert?to=png":  "",
		"convert?to=pptx": "",
	} {
		t.Run(tool, func(t *testing.T) {
			job = native.Job{}
			c.call("POST", "/api/pdfs/"+id+"/"+tool, []byte(options), http.StatusUnprocessableEntity)
			if !bytes.Equal(job.Files["a.pdf"], want) {
				t.Errorf("the program was given %d bytes, want %d", len(job.Files["a.pdf"]), len(want))
			}
		})
	}
}

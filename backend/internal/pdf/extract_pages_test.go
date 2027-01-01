package pdf

import (
	"bytes"
	"testing"
)

func TestExtractPagesMakesANewPDF(t *testing.T) {
	src := pagesPDF(5)
	d := mustOpen(t, src)

	out, err := d.ExtractPages([]int{1, 2})
	if err != nil {
		t.Fatal(err)
	}
	got := mustOpen(t, out)
	if got.PageCount() != 2 || shown(t, got) != "2,3" { // shown also checks the pages kept their inherited size
		t.Fatalf("got %d pages: %s", got.PageCount(), shown(t, got))
	}
	if p := got.Parts(); len(p) != 1 || p[0].Pages != 2 {
		t.Fatalf("parts = %+v", p)
	}
	for _, left := range []string{"Page 1", "Page 4", "Page 5"} {
		if bytes.Contains(out, []byte(left)) {
			t.Errorf("%q is still in the file", left)
		}
	}
	if len(out) >= len(src) {
		t.Errorf("file did not shrink: %d -> %d", len(src), len(out))
	}
	if !bytes.Equal(src, pagesPDF(5)) || mustOpen(t, src).PageCount() != 5 {
		t.Fatal("the document was changed")
	}

	// The order asked for is the order of the result.
	out, err = d.ExtractPages([]int{4, 0})
	if err != nil {
		t.Fatal(err)
	}
	if got := mustOpen(t, out); shown(t, got) != "5,1" {
		t.Fatalf("order = %s", shown(t, got))
	}

	// The result can be taken apart again.
	again, err := mustOpen(t, out).ExtractPages([]int{1})
	if err != nil || shown(t, mustOpen(t, again)) != "1" {
		t.Fatalf("second extract: %v", err)
	}
}

func TestExtractPagesOfAMergedDocument(t *testing.T) {
	d := mustOpen(t, mergedThree(t))

	out, err := d.ExtractPages([]int{1})
	if err != nil {
		t.Fatal(err)
	}
	got := mustOpen(t, out)
	if got.PageCount() != 1 || order(t, got) != "BBB" || len(got.Parts()) != 1 || got.Parts()[0].Name != "" {
		t.Fatalf("got %d pages, %s, parts %+v", got.PageCount(), order(t, got), got.Parts())
	}
	// Only the form of that page comes along, and it is still a form.
	if fieldNames(got) != "country (2),email (2),name (2),newsletter (2),notes (2),plan (2)" {
		t.Fatalf("fields = %s", fieldNames(got))
	}
	if bytes.Contains(out, []byte("AAA")) || bytes.Contains(out, []byte("CCC")) {
		t.Error("another page is still in the file")
	}

	// Two pages with a form each keep both.
	out, err = d.ExtractPages([]int{0, 2})
	if err != nil {
		t.Fatal(err)
	}
	if got := mustOpen(t, out); order(t, got) != "AAA,CCC" || len(got.Fields()) != 12 {
		t.Fatalf("got %s, %d fields", order(t, got), len(got.Fields()))
	}
}

func TestExtractPagesRefusesWhatItCannotDo(t *testing.T) {
	d := mustOpen(t, pagesPDF(3))
	tests := []struct {
		name    string
		indexes []int
	}{
		{"nothing", nil},
		{"a page before the first", []int{-1}},
		{"a page past the end", []int{3}},
		{"the same page twice", []int{1, 1}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := d.ExtractPages(tt.indexes); err == nil {
				t.Error("want an error")
			}
		})
	}
}

func TestExtractPagesBuildsFromTheKeptPages(t *testing.T) {
	for name, pages := range map[string][]int{"two pages": {2, 0}, "one page": {2}} {
		t.Run(name, func(t *testing.T) {
			out, err := mustOpen(t, crossReferenced()).ExtractPages(pages)
			if err != nil {
				t.Fatal(err)
			}
			if got := mentioned(t, out, "REMOVED"); got != nil {
				t.Errorf("should not be in the file: %q", got)
			}
		})
	}
}

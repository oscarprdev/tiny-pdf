package pdf

import (
	"bytes"
	"errors"
	"fmt"
	"regexp"
	"testing"
)

var sizeEntry = regexp.MustCompile(`/Size \d+`)

// withSize replaces the /Size of the newest trailer.
func withSize(t *testing.T, data []byte, size int) []byte {
	t.Helper()
	all := sizeEntry.FindAllIndex(data, -1)
	if all == nil {
		t.Fatal("no /Size")
	}
	at := all[len(all)-1]
	out := append([]byte{}, data[:at[0]]...)
	out = fmt.Appendf(out, "/Size %d", size)
	return append(out, data[at[1]:]...)
}

// withObject appends an update that lists one more object.
func withObject(t *testing.T, data []byte, num int, body string) []byte {
	t.Helper()
	d := mustOpen(t, data)
	b := bytes.NewBuffer(append([]byte{}, data...))
	off := b.Len()
	fmt.Fprintf(b, "%d 0 obj\n%s\nendobj\n", num, body)
	xref := b.Len()
	fmt.Fprintf(b, "xref\n%d 1\n%010d 00000 n\r\ntrailer\n<< /Size %d /Root 1 0 R /Prev %d >>\nstartxref\n%d\n%%%%EOF\n",
		num, off, num+1, d.startxref, xref)
	return b.Bytes()
}

// lost counts the objects the document refers to and can't give.
func lost(d *Doc) (n int) {
	for num := range d.reachable() {
		if d.object(num) == nil {
			n++
		}
	}
	return n
}

// changes are the saves that add objects to a document.
func changes(t *testing.T) []struct {
	name string
	base func(compressed bool) []byte
	save func(*Doc) ([]byte, error)
} {
	runs, _ := pageRuns(t, Sample(false))
	title := findRun(t, runs, "Tiny PDF sample form")
	type change = struct {
		name string
		base func(compressed bool) []byte
		save func(*Doc) ([]byte, error)
	}
	return []change{
		{"fill", Sample, func(d *Doc) ([]byte, error) {
			return d.Fill(map[string]string{"name": "Grace"})
		}},
		{"edit text", Sample, func(d *Doc) ([]byte, error) {
			out, _, err := d.EditText(TextRequest{Start: &TextPos{title, 0}, End: &TextPos{title, 4}, Selected: "Tiny"})
			return out, err
		}},
		{"move piece", Sample, func(d *Doc) ([]byte, error) {
			req := titleBox
			req.DX, req.DY = 0.1, 0.2
			return d.MovePiece(req)
		}},
		{"stamp", Sample, func(d *Doc) ([]byte, error) {
			return d.Stamp(0, mark(), 0.1, 0.2, 0.25)
		}},
		{"merge", Sample, func(d *Doc) ([]byte, error) {
			return d.Merge(mustOpen(t, Sample(false)), "a.pdf", "b.pdf")
		}},
		{"split part", func(compressed bool) []byte {
			return merge(t, Sample(compressed), pagesPDF(2))
		}, func(d *Doc) ([]byte, error) {
			return d.SplitPart(1, "b.pdf")
		}},
	}
}

// keeps saves a change to src and checks the result against the same change
// made to normal.
func keeps(t *testing.T, normal, src []byte, save func(*Doc) ([]byte, error)) *Doc {
	t.Helper()
	want, err := save(mustOpen(t, normal))
	if err != nil {
		t.Fatal(err)
	}
	out, err := save(mustOpen(t, src))
	if err != nil {
		t.Fatal(err)
	}
	w, got := mustOpen(t, want), mustOpen(t, out)
	if n := lost(got); n != 0 {
		t.Errorf("%d objects lost", n)
	}
	if got.PageCount() != w.PageCount() || len(got.Fields()) != len(w.Fields()) {
		t.Errorf("%d pages and %d fields, want %d and %d",
			got.PageCount(), len(got.Fields()), w.PageCount(), len(w.Fields()))
	}
	return got
}

func TestSaveKeepsAddedObjectsNearTheLimit(t *testing.T) {
	for _, c := range changes(t) {
		for _, compressed := range []bool{false, true} {
			for _, size := range []int{maxObjectNum - 7, maxObjectNum, 9_000_000, int(^uint(0) >> 1)} {
				t.Run(fmt.Sprintf("%s/compressed=%v/size=%d", c.name, compressed, size), func(t *testing.T) {
					base := c.base(compressed)
					keeps(t, base, withSize(t, base, size), c.save)
				})
			}
		}
	}
}

func TestSaveWithTheHighestNumberListed(t *testing.T) {
	for _, c := range changes(t) {
		t.Run(c.name, func(t *testing.T) {
			base := c.base(false)
			got := keeps(t, base, withObject(t, base, maxObjectNum, "(kept)"), c.save)
			if o := got.object(maxObjectNum); fmt.Sprint(o) != fmt.Sprint(String("kept")) {
				t.Errorf("object %d = %v", maxObjectNum, o)
			}
		})
	}
}

func TestSaveLeavesAReferenceToNothing(t *testing.T) {
	src := withSize(t, sheet("/MediaBox [0 0 600 800] /Missing 4 0 R"), 9_000_000)
	got := mustOpen(t, stamp(t, src))
	if o := got.object(4); o != nil {
		t.Errorf("object 4 = %v, want nothing", o)
	}
}

func TestWatermarkRefusesWhenNumbersRunOut(t *testing.T) {
	src := withObject(t, Sample(false), maxObjectNum, "(kept)")
	_, err := mustOpen(t, src).Watermark(t.Context(), textStamp(t, "x"), middle, 1<<20)
	if !errors.Is(err, ErrUnmarkable) {
		t.Errorf("err = %v, want %v", err, ErrUnmarkable)
	}
}

// Filling the number space takes millions of objects, so the update is given
// one above the limit directly.
func TestSaveRefusesANumberAboveTheLimit(t *testing.T) {
	for _, compressed := range []bool{false, true} {
		u := mustOpen(t, Sample(compressed)).newUpdate()
		u.objs[maxObjectNum+1] = String("over")
		if out, err := u.bytes(); !errors.Is(err, errNoNumbers) || out != nil {
			t.Errorf("compressed=%v: %d bytes, err = %v", compressed, len(out), err)
		}
	}
}

// A form given as a reference above the limit is no form, and merging still works.
func TestMergeWithAFormThatCannotBeRead(t *testing.T) {
	src := buildPDF("",
		"<< /Type /Catalog /Pages 2 0 R /AcroForm 9000000 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 600 800] >>")
	got := mustOpen(t, merge(t, src, Sample(false)))
	if got.PageCount() != 2 || len(got.Fields()) != len(mustOpen(t, Sample(false)).Fields()) {
		t.Errorf("%d pages and %d fields", got.PageCount(), len(got.Fields()))
	}
}

var startOfTable = regexp.MustCompile(`startxref\s+\d+`)

// unindexed are ways a file can have a position that does not lead to its table.
var unindexed = []struct {
	name   string
	damage func([]byte) []byte
}{
	{"position past the end", func(data []byte) []byte { return withPosition(data, "99999999") }},
	{"position zero", func(data []byte) []byte { return withPosition(data, "0") }},
	{"no position", func(data []byte) []byte {
		return bytes.ReplaceAll(data, []byte("startxref"), []byte("%ignored_"))
	}},
	{"bytes before the header", func(data []byte) []byte { return append([]byte("\n\n\n"), data...) }},
}

// withPosition replaces the position given by the newest startxref.
func withPosition(data []byte, position string) []byte {
	all := startOfTable.FindAllIndex(data, -1)
	at := all[len(all)-1]
	out := append([]byte{}, data[:at[0]]...)
	out = append(out, "startxref\n"+position...)
	return append(out, data[at[1]:]...)
}

// again is a second save, which has to find everything the first one kept.
func again(t *testing.T) func(*Doc) ([]byte, error) {
	return func(d *Doc) ([]byte, error) {
		if len(d.Fields()) > 0 {
			return d.Fill(map[string]string{"name": "Ada"})
		}
		return d.Merge(mustOpen(t, pagesPDF(1)), "a.pdf", "c.pdf")
	}
}

func TestSaveKeepsARebuiltDocument(t *testing.T) {
	cases := changes(t)
	split := cases[len(cases)-1]
	split.name, split.base = "split part of plain pages", func(bool) []byte { return merge(t, pagesPDF(3), pagesPDF(2)) }
	for _, c := range append(cases, split) {
		for _, compressed := range []bool{false, true} {
			base := c.base(compressed)
			// A sample in object streams can't be rebuilt until something is
			// added to it, which leaves its catalog outside them.
			if compressed {
				base = merge(t, Sample(true), pagesPDF(2))
			}
			for _, u := range unindexed {
				t.Run(fmt.Sprintf("%s/compressed=%v/%s", c.name, compressed, u.name), func(t *testing.T) {
					src := u.damage(base)
					var saved []byte
					got := keeps(t, base, src, func(d *Doc) ([]byte, error) {
						out, err := c.save(d)
						saved = out
						return out, err
					})
					if !bytes.HasPrefix(saved, src) {
						t.Error("the bytes of the file changed")
					}
					if got.rebuilt || got.trailer["Prev"] != nil {
						t.Error("the result has no complete table of its own")
					}
					first, err := c.save(mustOpen(t, base))
					if err != nil {
						t.Fatal(err)
					}
					keeps(t, first, saved, again(t))
				})
			}
		}
	}
}

func TestSaveOfARebuiltDocumentRefusesANumberAboveTheLimit(t *testing.T) {
	u := mustOpen(t, withPosition(Sample(false), "0")).newUpdate()
	u.objs[maxObjectNum+1] = String("over")
	if out, err := u.bytes(); !errors.Is(err, errNoNumbers) || out != nil {
		t.Errorf("%d bytes, err = %v", len(out), err)
	}
}

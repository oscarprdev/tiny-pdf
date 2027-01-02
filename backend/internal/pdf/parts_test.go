package pdf

import (
	"bytes"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// named returns a sample whose "name" field holds who, so its page can be
// told apart from the others.
func named(t *testing.T, who string, compressed bool) []byte {
	t.Helper()
	out, err := mustOpen(t, Sample(compressed)).Fill(map[string]string{"name": who})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func partNames(d *Doc) string {
	var names []string
	for _, p := range d.Parts() {
		names = append(names, p.Name)
	}
	return strings.Join(names, ",")
}

// order lists who each page belongs to, by the value drawn on it.
func order(t *testing.T, d *Doc) string {
	t.Helper()
	pages, _ := d.Pages(nil)
	var who []string
	for _, p := range pages {
		for _, w := range []string{"AAA", "BBB", "CCC"} {
			if strings.Contains(p.SVG, ">"+w+"<") {
				who = append(who, w)
			}
		}
	}
	return strings.Join(who, ",")
}

func mergedThree(t *testing.T) []byte {
	t.Helper()
	out := named(t, "AAA", false)
	for _, c := range []struct {
		who  string
		file string
	}{{"BBB", "b.pdf"}, {"CCC", "c.pdf"}} {
		var err error
		out, err = mustOpen(t, out).Merge(mustOpen(t, named(t, c.who, true)), "a.pdf", c.file)
		if err != nil {
			t.Fatal(err)
		}
	}
	return out
}

func TestPartsOfAMergedDocument(t *testing.T) {
	d := mustOpen(t, Sample(false))
	if p := d.Parts(); len(p) != 1 || p[0].Pages != 1 || p[0].Name != "" {
		t.Fatalf("a plain file is one part: %+v", p)
	}

	d = mustOpen(t, mergedThree(t))
	parts := d.Parts()
	if partNames(d) != "a.pdf,b.pdf,c.pdf" || len(parts) != 3 {
		t.Fatalf("parts = %+v", parts)
	}
	for i, p := range parts {
		if p.Index != i || p.Start != i || p.Pages != 1 {
			t.Fatalf("part %d = %+v", i, p)
		}
	}
	if order(t, d) != "AAA,BBB,CCC" {
		t.Fatalf("order = %s", order(t, d))
	}
	// Merging again adds a child to the same root instead of nesting.
	if _, _, ok := d.partsRoot(); !ok {
		t.Fatal("the root should be marked")
	}
}

func TestMovePart(t *testing.T) {
	src := mergedThree(t)
	d := mustOpen(t, src)

	for _, c := range []struct {
		from, to int
		want     string
	}{
		{0, 1, "BBB,AAA,CCC"},
		{0, 2, "BBB,CCC,AAA"},
		{2, 0, "CCC,AAA,BBB"},
		{1, 1, "AAA,BBB,CCC"},
	} {
		out, err := d.MovePart(c.from, c.to)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.HasPrefix(out, src) {
			t.Fatal("a move must append an incremental update")
		}
		if got := order(t, mustOpen(t, out)); got != c.want {
			t.Errorf("move %d to %d: %s, want %s", c.from, c.to, got, c.want)
		}
	}

	// Names follow their PDF, and a new merge goes after the last one.
	out, _ := d.MovePart(0, 2)
	moved := mustOpen(t, out)
	if partNames(moved) != "b.pdf,c.pdf,a.pdf" {
		t.Fatalf("names = %s", partNames(moved))
	}
	more, err := moved.Merge(mustOpen(t, named(t, "AAA", false)), "x", "d.pdf")
	if err != nil {
		t.Fatal(err)
	}
	if got := partNames(mustOpen(t, more)); got != "b.pdf,c.pdf,a.pdf,d.pdf" {
		t.Fatalf("names after merging again = %s", got)
	}

	for _, bad := range [][2]int{{-1, 0}, {0, 3}, {3, 0}, {0, -1}} {
		if _, err := d.MovePart(bad[0], bad[1]); err == nil {
			t.Errorf("move %v should fail", bad)
		}
	}
	if _, err := mustOpen(t, Sample(false)).MovePart(0, 0); err == nil {
		t.Error("a file that was not merged has nothing to move")
	}
}

func TestRemovePart(t *testing.T) {
	src := mergedThree(t)
	d := mustOpen(t, src)

	out, err := d.RemovePart(1)
	if err != nil {
		t.Fatal(err)
	}
	got := mustOpen(t, out)
	if got.PageCount() != 2 || order(t, got) != "AAA,CCC" || partNames(got) != "a.pdf,c.pdf" {
		t.Fatalf("after removing b: %d pages, %s, %s", got.PageCount(), order(t, got), partNames(got))
	}
	if bytes.Contains(out, []byte("BBB")) {
		t.Error("what was removed is still in the file")
	}
	if len(out) >= len(src) {
		t.Errorf("file did not shrink: %d -> %d", len(src), len(out))
	}
	if fieldNames(got) != "country,country (3),email,email (3),name,name (3),newsletter,newsletter (3),notes,notes (3),plan,plan (3)" {
		t.Fatalf("fields = %s", fieldNames(got))
	}

	// The first PDF can go too, and merging afterwards still works.
	out, err = got.RemovePart(0)
	if err != nil {
		t.Fatal(err)
	}
	last := mustOpen(t, out)
	if order(t, last) != "CCC" || partNames(last) != "c.pdf" || len(last.Fields()) != 6 {
		t.Fatalf("after removing a: %s %s %d fields", order(t, last), partNames(last), len(last.Fields()))
	}
	if _, err := last.RemovePart(0); err == nil {
		t.Error("the last PDF cannot be removed")
	}
	more, err := last.Merge(mustOpen(t, named(t, "BBB", true)), "c.pdf", "b.pdf")
	if err != nil {
		t.Fatal(err)
	}
	if got := mustOpen(t, more); order(t, got) != "CCC,BBB" || partNames(got) != "c.pdf,b.pdf" {
		t.Fatalf("after merging again: %s %s", order(t, got), partNames(got))
	}

	if _, err := d.RemovePart(3); err == nil {
		t.Error("removing a part that does not exist should fail")
	}
	if _, err := mustOpen(t, Sample(false)).RemovePart(0); err == nil {
		t.Error("a file that was not merged has nothing to remove")
	}
}

// Rewriting leaves out what nothing points to any more.
func TestRewriteDropsUnreachableObjects(t *testing.T) {
	d := mustOpen(t, Sample(false))
	u := d.newUpdate()
	u.add(Dict{"Junk": String("orphan-marker")})
	junk, err := u.bytes()
	if err != nil {
		t.Fatal(err)
	}
	withJunk := mustOpen(t, junk)
	if !bytes.Contains(withJunk.data, []byte("orphan-marker")) {
		t.Fatal("setup")
	}
	if out := withJunk.Rewrite(); bytes.Contains(out, []byte("orphan-marker")) {
		t.Fatal("the orphan survived the rewrite")
	}
	if got := mustOpen(t, withJunk.Rewrite()); len(got.Fields()) != 6 || got.PageCount() != 1 {
		t.Fatalf("rewrite lost content: %d fields, %d pages", len(got.Fields()), got.PageCount())
	}
}

// pagesPDF is a PDF of n pages, "Page 1" to "Page n". The page size and the
// font are set on the page tree and inherited by the pages, like many real
// files do.
func pagesPDF(n int) []byte {
	objs := []string{"", "", "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>"}
	var kids []string
	for i := 1; i <= n; i++ {
		page := len(objs) + 1
		kids = append(kids, fmt.Sprintf("%d 0 R", page))
		objs = append(objs,
			fmt.Sprintf("<< /Type /Page /Parent 2 0 R /Contents %d 0 R >>", page+1),
			streamObj("", fmt.Sprintf("BT /F1 12 Tf 20 300 Td (Page %d) Tj ET", i)))
	}
	objs[0] = "<< /Type /Catalog /Pages 2 0 R >>"
	objs[1] = fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d /MediaBox [0 0 300 400] /Resources << /Font << /F1 3 0 R >> >> >>", strings.Join(kids, " "), n)
	var b bytes.Buffer
	b.WriteString("%PDF-1.4\n")
	offsets := make([]int, len(objs))
	for i, o := range objs {
		offsets[i] = b.Len()
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	xref := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f\r\n", len(objs)+1)
	for _, o := range offsets {
		fmt.Fprintf(&b, "%010d 00000 n\r\n", o)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objs)+1, xref)
	return b.Bytes()
}

var pageText = regexp.MustCompile(`>(Page \d+)<`)

// shown lists the text of every page, in page order, and checks that each
// one kept the size it inherited.
func shown(t *testing.T, d *Doc) string {
	t.Helper()
	pages, _ := d.Pages(nil)
	var out []string
	for i, p := range pages {
		if p.Width != 300 || p.Height != 400 {
			t.Errorf("page %d is %.0fx%.0f, it lost the size it inherited", i, p.Width, p.Height)
		}
		if m := pageText.FindStringSubmatch(p.SVG); m != nil {
			out = append(out, strings.TrimPrefix(m[1], "Page "))
		}
	}
	return strings.Join(out, ",")
}

func TestSplitAPlainPDFIntoPages(t *testing.T) {
	src := pagesPDF(5)
	d := mustOpen(t, src)
	if p := d.Parts(); len(p) != 1 || p[0].Pages != 5 {
		t.Fatalf("parts = %+v", p)
	}
	out, err := d.SplitPart(0, "report.pdf")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(out, src) {
		t.Fatal("a split must append an incremental update")
	}
	split := mustOpen(t, out)
	if split.PageCount() != 5 || len(split.Parts()) != 5 || shown(t, split) != "1,2,3,4,5" {
		t.Fatalf("after split: %d pages, %d parts, %s", split.PageCount(), len(split.Parts()), shown(t, split))
	}
	if names := partNames(split); names != "report.pdf · page 1,report.pdf · page 2,report.pdf · page 3,report.pdf · page 4,report.pdf · page 5" {
		t.Fatalf("names = %s", names)
	}

	// Each page can now be moved or removed on its own.
	out, err = split.MovePart(4, 0)
	if err != nil {
		t.Fatal(err)
	}
	moved := mustOpen(t, out)
	if shown(t, moved) != "5,1,2,3,4" {
		t.Fatalf("after move: %s", shown(t, moved))
	}
	out, err = moved.RemovePart(2) // "Page 2"
	if err != nil {
		t.Fatal(err)
	}
	if left := mustOpen(t, out); shown(t, left) != "5,1,3,4" || left.PageCount() != 4 {
		t.Fatalf("after remove: %s", shown(t, left))
	}

	if _, err := mustOpen(t, pagesPDF(1)).SplitPart(0, "one.pdf"); err == nil {
		t.Error("a single page cannot be split")
	}
	if _, err := split.SplitPart(0, "x"); err == nil {
		t.Error("a page cannot be split again")
	}
	if _, err := d.SplitPart(3, "x"); err == nil {
		t.Error("there is no part 3")
	}
}

func TestSplitOnePDFOfAMergedDocument(t *testing.T) {
	merged, err := mustOpen(t, pagesPDF(2)).Merge(mustOpen(t, pagesPDF(3)), "two.pdf", "three.pdf")
	if err != nil {
		t.Fatal(err)
	}
	d := mustOpen(t, merged)
	out, err := d.SplitPart(1, "ignored")
	if err != nil {
		t.Fatal(err)
	}
	split := mustOpen(t, out)
	parts := split.Parts()
	if len(parts) != 4 || parts[0].Name != "two.pdf" || parts[0].Pages != 2 || parts[1].Name != "three.pdf · page 1" || parts[3].Name != "three.pdf · page 3" {
		t.Fatalf("parts = %+v", parts)
	}
	if shown(t, split) != "1,2,1,2,3" || split.PageCount() != 5 {
		t.Fatalf("pages = %s", shown(t, split))
	}

	// The PDF before it can still be split, and a new merge goes last.
	out, err = split.SplitPart(0, "ignored")
	if err != nil {
		t.Fatal(err)
	}
	both := mustOpen(t, out)
	if len(both.Parts()) != 5 || partNames(both) != "two.pdf · page 1,two.pdf · page 2,three.pdf · page 1,three.pdf · page 2,three.pdf · page 3" {
		t.Fatalf("names = %s", partNames(both))
	}
	more, err := both.Merge(mustOpen(t, pagesPDF(1)), "x", "one.pdf")
	if err != nil {
		t.Fatal(err)
	}
	if got := mustOpen(t, more); len(got.Parts()) != 6 || got.Parts()[5].Name != "one.pdf" {
		t.Fatalf("after merging again: %+v", got.Parts())
	}
}

// Removing a PDF takes its form fields along and leaves the others.
func TestRemovingAPartKeepsTheFieldsOfTheOthers(t *testing.T) {
	src, err := mustOpen(t, Sample(false)).Merge(mustOpen(t, Sample(false)), "a.pdf", "b.pdf")
	if err != nil {
		t.Fatal(err)
	}
	d := mustOpen(t, src)
	out, err := d.RemovePart(0)
	if err != nil {
		t.Fatal(err)
	}
	if got := mustOpen(t, out); len(got.Fields()) != 6 || fieldNames(got) != "country (2),email (2),name (2),newsletter (2),notes (2),plan (2)" {
		t.Fatalf("fields = %s", fieldNames(got))
	}
}

func TestRemovePartBuildsFromTheKeptParts(t *testing.T) {
	split := func(t *testing.T) ([]byte, error) {
		return mustOpen(t, crossReferenced()).SplitPart(0, "a.pdf")
	}
	merged := func(t *testing.T) ([]byte, error) {
		return mustOpen(t, crossReferenced()).Merge(mustOpen(t, pagesPDF(1)), "a.pdf", "b.pdf")
	}
	tests := []struct {
		name  string
		src   func(*testing.T) ([]byte, error)
		index int
		left  []string
	}{
		{"a single page", split, 1, []string{"REMOVED"}},
		{"the first PDF", merged, 0, []string{"REMOVED", "(Report)"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			src, err := tt.src(t)
			if err != nil {
				t.Fatal(err)
			}
			out, err := mustOpen(t, src).RemovePart(tt.index)
			if err != nil {
				t.Fatal(err)
			}
			if got := mentioned(t, out, tt.left...); got != nil {
				t.Errorf("should not be in the file: %q", got)
			}
		})
	}
}

// What is left after a removal is still a merged document that works.
func TestRemovePartKeepsTheRestWorking(t *testing.T) {
	linked := buildPDF("",
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R 4 0 R] /Count 2 /MediaBox [0 0 300 400] /Rotate 90 >>",
		"<< /Type /Page /Parent 2 0 R /Annots [5 0 R 6 0 R] >>",
		"<< /Type /Page /Parent 2 0 R >>",
		"<< /Type /Annot /Subtype /Link /Rect [0 0 1 1] /A << /S /URI /URI (https://example.com) >> >>",
		"<< /Type /Annot /Subtype /Link /Rect [0 0 1 1] /Dest [4 0 R /Fit] >>",
	)
	src, err := mustOpen(t, linked).Merge(mustOpen(t, Sample(true)), "links.pdf", "form.pdf")
	if err != nil {
		t.Fatal(err)
	}
	src, err = mustOpen(t, src).Merge(mustOpen(t, pagesPDF(1)), "x", "last.pdf")
	if err != nil {
		t.Fatal(err)
	}
	out, err := mustOpen(t, src).RemovePart(2)
	if err != nil {
		t.Fatal(err)
	}
	got := mustOpen(t, out)
	parts := got.Parts()
	if partNames(got) != "links.pdf,form.pdf" || parts[0].Pages != 2 || parts[1].Start != 2 {
		t.Fatalf("parts = %+v", parts)
	}
	pages := got.pages()
	if pages[0].rotate != 90 || pages[0].box != [4]float64{0, 0, 300, 400} {
		t.Errorf("the first page lost what it inherited: %+v", pages[0])
	}
	links := got.array(pages[0].dict["Annots"])
	if got.dict(got.dict(links[0])["A"])["URI"] == nil {
		t.Error("the web link is gone")
	}
	if dest := got.array(got.dict(links[1])["Dest"]); len(dest) == 0 || dest[0] != Object(pages[1].ref) {
		t.Errorf("the link to a kept page points at %v", dest)
	}
	filled, err := got.Fill(map[string]string{"name": "Grace"})
	if err != nil {
		t.Fatal(err)
	}
	if v := mustOpen(t, filled).Fields(); len(v) != 6 || !slices.ContainsFunc(v, func(f Field) bool { return f.Value == "Grace" }) {
		t.Errorf("fields = %+v", v)
	}
	moved, err := got.MovePart(1, 0)
	if err != nil || partNames(mustOpen(t, moved)) != "form.pdf,links.pdf" {
		t.Errorf("move: %v", err)
	}
}

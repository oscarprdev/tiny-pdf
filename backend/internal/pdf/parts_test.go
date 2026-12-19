package pdf

import (
	"bytes"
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
	withJunk := mustOpen(t, u.bytes())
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

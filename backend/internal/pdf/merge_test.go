package pdf

import (
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
)

func mustOpen(t *testing.T, data []byte) *Doc {
	t.Helper()
	d, err := Open(data)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func merge(t *testing.T, a, b []byte) []byte {
	t.Helper()
	out, err := mustOpen(t, a).Merge(mustOpen(t, b), "a.pdf", "b.pdf")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(out), string(a)) {
		t.Fatal("merge must append an incremental update")
	}
	return out
}

func fieldNames(d *Doc) string {
	var names []string
	for _, f := range d.Fields() {
		names = append(names, f.Name)
	}
	sort.Strings(names)
	return strings.Join(names, ",")
}

// Pages of both files end up in one document, whichever way each file is
// stored (classic or compressed cross-reference).
func TestMergeAppendsPages(t *testing.T) {
	for _, c := range []struct{ a, b bool }{{false, false}, {false, true}, {true, false}, {true, true}} {
		a, b := Sample(c.a), Sample(c.b)
		out := merge(t, a, b)
		d := mustOpen(t, out)
		if d.PageCount() != 2 {
			t.Fatalf("%+v: %d pages", c, d.PageCount())
		}
		pages, _ := d.Pages(nil)
		for i, p := range pages {
			if p.Width != 612 || p.Height != 792 || !strings.Contains(p.SVG, ">Tiny PDF sample form<") {
				t.Fatalf("%+v: page %d is not the sample page: %.0fx%.0f", c, i, p.Width, p.Height)
			}
		}
		if !strings.HasPrefix(string(a), "%PDF") || len(mustOpen(t, a).Fields()) != 6 {
			t.Fatal("the inputs must stay as they were")
		}

		// A third file lands after the second, in the same tree.
		d3 := mustOpen(t, merge(t, out, Sample(false)))
		if d3.PageCount() != 3 {
			t.Fatalf("%+v: %d pages after a third file", c, d3.PageCount())
		}

		// Compacting keeps everything.
		small := mustOpen(t, d.Rewrite())
		if small.PageCount() != 2 || len(small.Fields()) != 12 {
			t.Fatalf("%+v: rewrite gave %d pages and %d fields", c, small.PageCount(), len(small.Fields()))
		}
	}
}

// Fields of the second file stay fillable. Names already taken are renamed
// so the two files do not share a value.
func TestMergeKeepsFormsApart(t *testing.T) {
	out := merge(t, Sample(false), Sample(true))
	d := mustOpen(t, out)
	want := "country,country (2),email,email (2),name,name (2),newsletter,newsletter (2),notes,notes (2),plan,plan (2)"
	if got := fieldNames(d); got != want {
		t.Fatalf("fields = %s", got)
	}

	filled, err := d.Fill(map[string]string{"name (2)": "Grace", "plan (2)": "pro", "newsletter (2)": "Yes"})
	if err != nil {
		t.Fatal(err)
	}
	values := map[string]Field{}
	for _, f := range mustOpen(t, filled).Fields() {
		values[f.Name] = f
	}
	if values["name (2)"].Value != "Grace" || values["plan (2)"].Value != "pro" || values["newsletter (2)"].Value == "Off" {
		t.Fatalf("second form not filled: %+v", values)
	}
	if values["name"].Value != "Ada Lovelace" || values["plan"].Value != "basic" {
		t.Fatalf("first form changed: %+v", values)
	}

	// A third copy gets the next free suffix.
	d3 := mustOpen(t, merge(t, out, Sample(false)))
	if got := fieldNames(d3); !strings.Contains(got, "name (3)") || len(d3.Fields()) != 18 {
		t.Fatalf("third copy: %s", got)
	}

	// The fields are drawn on their own page: the page with form-field
	// appearances holds the values that were filled in.
	pages, _ := mustOpen(t, filled).Pages(nil)
	if !strings.Contains(pages[1].SVG, ">Grace<") || strings.Contains(pages[0].SVG, ">Grace<") {
		t.Fatal("the value should show on the second page only")
	}
}

// Text edits work on pages that came from another file.
func TestMergeThenEditText(t *testing.T) {
	out := merge(t, Sample(false), Sample(true))
	d := mustOpen(t, out)
	pages, _ := d.Pages(nil)
	m := regexp.MustCompile(`data-r="(\d+)"[^>]*>Tiny PDF sample form<`).FindStringSubmatch(pages[1].SVG)
	if m == nil {
		t.Fatal("no title on page 2")
	}
	run, _ := strconv.Atoi(m[1])
	edited, e, err := d.EditText(TextRequest{Page: 1, Start: &TextPos{run, 0}, End: &TextPos{run, 4}, Selected: "Tiny"})
	if err != nil || e.Page != 1 {
		t.Fatalf("edit = %+v, %v", e, err)
	}
	d = mustOpen(t, edited)
	edited, _, err = d.EditText(TextRequest{Page: 1, Edit: e.ID, Text: "Big"})
	if err != nil {
		t.Fatal(err)
	}
	pages, edits := mustOpen(t, edited).Pages(nil)
	if !strings.Contains(pages[1].SVG, ">Big<") || strings.Contains(pages[0].SVG, ">Big<") || len(edits) != 1 || edits[0].Page != 1 {
		t.Fatalf("edit landed on the wrong page: %+v", edits)
	}
}

func TestMergeRejectsFilesWithoutPages(t *testing.T) {
	empty := []byte("%PDF-1.4\n1 0 obj\n<< /Type /Catalog /Pages 2 0 R >>\nendobj\n2 0 obj\n<< /Type /Pages /Kids [] /Count 0 >>\nendobj\ntrailer\n<< /Root 1 0 R /Size 3 >>\n")
	if _, err := mustOpen(t, Sample(false)).Merge(mustOpen(t, empty), "a.pdf", "empty.pdf"); err == nil {
		t.Fatal("adding a file without pages should fail")
	}
}

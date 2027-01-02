package pdf

import (
	"bytes"
	"errors"
	"fmt"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// buildPDF writes a PDF of objects numbered from 1, the first being the catalog.
func buildPDF(trailer string, objs ...string) []byte {
	var b bytes.Buffer
	b.WriteString("%PDF-1.7\n")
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
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R %s >>\nstartxref\n%d\n%%%%EOF\n", len(objs)+1, trailer, xref)
	return b.Bytes()
}

func organize(t *testing.T, data []byte, picks ...PagePick) []byte {
	t.Helper()
	out, err := mustOpen(t, data).Organize(picks)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func pick(indexes ...int) []PagePick {
	out := make([]PagePick, len(indexes))
	for i, n := range indexes {
		out[i] = PagePick{Index: n}
	}
	return out
}

func pageNumbers(t *testing.T, data []byte) string {
	t.Helper()
	pages, _ := mustOpen(t, data).Pages(nil)
	var out []string
	for _, p := range pages {
		if m := pageText.FindStringSubmatch(p.SVG); m != nil {
			out = append(out, strings.TrimPrefix(m[1], "Page "))
		}
	}
	return strings.Join(out, ",")
}

// annots are the annotations of each page, as references.
func annots(d *Doc) [][]Ref {
	var out [][]Ref
	for _, pg := range d.pages() {
		var refs []Ref
		for _, a := range d.array(pg.dict["Annots"]) {
			r, _ := a.(Ref)
			refs = append(refs, r)
		}
		out = append(out, refs)
	}
	return out
}

func TestOrganizeReordersDropsAndRepeatsPages(t *testing.T) {
	src := pagesPDF(5)
	out := organize(t, src, pick(4, 0, 2, 0)...)
	got := mustOpen(t, out)
	if shown(t, got) != "5,1,3,1" { // shown also checks the inherited size
		t.Fatalf("pages = %s", shown(t, got))
	}
	for _, pg := range got.pages() {
		if pg.resources == nil || pg.ref.Num == 0 {
			t.Fatalf("a page lost its resources: %+v", pg.dict)
		}
	}
	if refs := got.pages(); refs[1].ref == refs[3].ref {
		t.Error("a repeated page needs an object of its own")
	}
	for _, gone := range []string{"Page 2", "Page 4"} {
		if bytes.Contains(out, []byte(gone)) {
			t.Errorf("%q is still in the file", gone)
		}
	}
	if Updates(out) != 1 {
		t.Errorf("the result keeps %d revisions", Updates(out))
	}
	if !bytes.Equal(src, pagesPDF(5)) {
		t.Fatal("the document was changed")
	}
	// A repeated page shares its content, so it costs next to nothing.
	many := organize(t, src, pick(0, 0, 0, 0, 0, 0, 0, 0, 0, 0)...)
	if n := bytes.Count(many, []byte("(Page 1)")); n != 1 {
		t.Errorf("the content is stored %d times", n)
	}
	// And the result can be organized again.
	if again := organize(t, out, pick(3, 1)...); pageNumbers(t, again) != "1,1" {
		t.Errorf("again = %s", pageNumbers(t, again))
	}
}

func TestOrganizeAddsTheTurnToThePagesOwn(t *testing.T) {
	// One page turned by its own /Rotate, one by the tree it hangs from.
	src := buildPDF("",
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R 4 0 R] /Count 2 /MediaBox [0 0 300 400] /CropBox [0 0 200 100] /Rotate 90 >>",
		"<< /Type /Page /Parent 2 0 R >>",
		"<< /Type /Page /Parent 2 0 R /Rotate 270 >>",
	)
	tests := []struct {
		page, turn    int
		rotate        int
		width, height float64
	}{
		{0, 0, 90, 100, 200},
		{0, 90, 180, 200, 100},
		{0, 270, 0, 200, 100},
		{1, 0, 270, 100, 200},
		{1, 90, 0, 200, 100},
		{1, 180, 90, 100, 200},
	}
	picks := make([]PagePick, len(tests))
	for i, tt := range tests {
		picks[i] = PagePick{Index: tt.page, Rotate: tt.turn}
	}
	got := mustOpen(t, organize(t, src, picks...))
	pages, _ := got.Pages(nil)
	for i, tt := range tests {
		if r := got.pages()[i].rotate; r != tt.rotate {
			t.Errorf("page %d turned by %d: rotate = %d, want %d", tt.page, tt.turn, r, tt.rotate)
		}
		if pages[i].Width != tt.width || pages[i].Height != tt.height {
			t.Errorf("page %d turned by %d is drawn %.0fx%.0f, want %.0fx%.0f", tt.page, tt.turn, pages[i].Width, pages[i].Height, tt.width, tt.height)
		}
	}
}

// crossReferenced is a document where the second page is referred to, or shares
// something, in every way the parser may meet. Everything that belongs to that
// page alone says REMOVED.
func crossReferenced() []byte {
	form := func(resources, content string) string {
		return streamObj("/Type /XObject /Subtype /Form /BBox [0 0 10 10] "+resources, content)
	}
	src := buildPDF("/Info 30 0 R",
		// 1: catalog
		"<< /Type /Catalog /Pages 2 0 R /AcroForm << /Fields [13 0 R 16 0 R] /DA (/F1 0 Tf 0 g) /DR 5 0 R /CO [16 0 R 13 0 R] /XFA (REMOVED-XFA) >>"+
			" /Outlines 20 0 R /Names << /Dests << /Names [(two) [4 0 R /Fit]] >> >> /OpenAction [4 0 R /Fit] /StructTreeRoot 22 0 R"+
			" /Metadata 24 0 R /PageLabels << /Nums [1 << /P (REMOVED-LABEL) >>] >> /Threads [25 0 R] /Lang (en) >>",
		// 2: page tree, with resources every page shares
		"<< /Type /Pages /Kids [3 0 R 4 0 R 6 0 R] /Count 3 /MediaBox [0 0 300 400] /Resources 5 0 R >>",
		// 3: first page
		"<< /Type /Page /Parent 2 0 R /Contents 7 0 R /Annots [9 0 R 10 0 R 11 0 R 14 0 R 29 0 R] /B [26 0 R] /StructParents 0 >>",
		// 4: the page to remove
		"<< /Type /Page /Parent 2 0 R /Contents 8 0 R /Annots [12 0 R 15 0 R 17 0 R] /B [27 0 R] >>",
		// 5: shared resources
		"<< /Font << /F1 18 0 R >> /XObject << /Mine 19 0 R /Theirs 28 0 R /Nested 31 0 R >> >>",
		// 6: third page
		"<< /Type /Page /Parent 2 0 R /Contents 32 0 R >>",
		streamObj("", "BT /F1 12 Tf 20 300 Td (Page 1) Tj ET /Mine Do"),
		streamObj("", "BT /F1 12 Tf 20 300 Td (REMOVED-CONTENT) Tj ET /Theirs Do"),
		// 9-12: links from the first page, and a note on the second
		"<< /Type /Annot /Subtype /Link /Rect [0 0 1 1] /Dest [4 0 R /Fit] >>",
		"<< /Type /Annot /Subtype /Link /Rect [0 0 1 1] /A << /S /GoTo /D [6 0 R /Fit] >> >>",
		"<< /Type /Annot /Subtype /Text /Rect [0 0 1 1] /Contents (a reply) /IRT 12 0 R >>",
		"<< /Type /Annot /Subtype /Text /Rect [0 0 1 1] /Contents (REMOVED-NOTE) /P 4 0 R >>",
		// 13-15: a field with a widget on both pages
		"<< /FT /Tx /T (both) /V (hello) /Kids [14 0 R 15 0 R] >>",
		"<< /Type /Annot /Subtype /Widget /Parent 13 0 R /Rect [0 0 50 10] /P 3 0 R /A << /S /ResetForm /Fields [16 0 R 13 0 R] >> >>",
		"<< /Type /Annot /Subtype /Widget /Parent 13 0 R /Rect [0 0 50 10] /P 4 0 R /AP << /N 33 0 R >> >>",
		// 16-17: a field of the second page alone
		"<< /FT /Tx /T (theirs) /V (REMOVED-VALUE) /Kids [17 0 R] >>",
		"<< /Type /Annot /Subtype /Widget /Parent 16 0 R /Rect [0 0 50 10] /P 4 0 R >>",
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
		// 19: a form of the first page, with the shared resources as its own
		form("/Resources 5 0 R", "/Nested Do"),
		// 20-21: bookmarks
		"<< /Type /Outlines /First 21 0 R /Last 21 0 R >>",
		"<< /Title (REMOVED-BOOKMARK) /Parent 20 0 R /Dest [4 0 R /Fit] >>",
		// 22-23: structure tree
		"<< /Type /StructTreeRoot /K 23 0 R >>",
		"<< /Type /StructElem /S /P /P 22 0 R /Pg 4 0 R /Alt (REMOVED-ALT) >>",
		streamObj("/Type /Metadata /Subtype /XML", "REMOVED-XMP"),
		// 25-27: an article thread
		"<< /Type /Thread /F 26 0 R /I << /Title (REMOVED-THREAD) >> >>",
		"<< /Type /Bead /T 25 0 R /P 3 0 R /N 27 0 R /V 27 0 R >>",
		"<< /Type /Bead /P 4 0 R /N 26 0 R /V 26 0 R >>",
		// 28: a drawing of the second page alone
		form("", "BT (REMOVED-DRAWING) Tj ET"),
		// 29: a link to a page that an earlier change left out of the tree
		"<< /Type /Annot /Subtype /Link /Rect [0 0 1 1] /Dest [34 0 R /Fit] >>",
		"<< /Title (Report) /Custom 4 0 R >>",
		// 31: a form that borrows the resources of whoever draws it
		form("", "BT (nested) Tj ET"),
		streamObj("", "BT /F1 12 Tf 20 300 Td (Page 3) Tj ET"),
		form("", "BT (REMOVED-APPEARANCE) Tj ET"),
		"<< /Type /Page /Contents 35 0 R >>",
		streamObj("", "BT (REMOVED-ORPHAN) Tj ET"),
	)
	// An earlier revision of the first page stays in the file it was made from.
	d, err := Open(src)
	if err != nil {
		panic(err)
	}
	u := d.newUpdate()
	u.objs[24] = &Stream{Dict: Dict{"Type": Name("Metadata")}, Data: []byte("REMOVED-XMP-2")}
	out, err := u.bytes()
	if err != nil {
		panic(err)
	}
	return out
}

func TestOrganizeLeavesNothingOfARemovedPage(t *testing.T) {
	src := crossReferenced()
	out := organize(t, src, pick(2, 0)...)
	if at := bytes.Index(out, []byte("REMOVED")); at >= 0 {
		t.Errorf("%q is still in the file", out[at:min(at+24, len(out))])
	}
	got := mustOpen(t, out)
	if pageNumbers(t, out) != "3,1" {
		t.Fatalf("pages = %s", pageNumbers(t, out))
	}
	if !bytes.Contains(out, []byte("(nested)")) {
		t.Error("a drawing the kept page needs is gone")
	}
	pages, _ := got.Pages(nil)
	if !strings.Contains(pages[1].SVG, ">nested<") {
		t.Errorf("the nested drawing no longer shows: %s", pages[1].SVG)
	}
	if fieldNames(got) != "both" || got.Fields()[0].Value != "hello" {
		t.Errorf("fields = %+v", got.Fields())
	}
	// The link to the page that stayed still works, the others lost their target.
	first, kept := got.pages()[1], got.pages()[0].ref
	var targets []string
	for _, a := range got.array(first.dict["Annots"]) {
		ad := got.dict(a)
		if got.name(ad["Subtype"]) != "Link" {
			continue
		}
		dest := got.array(ad["Dest"])
		if dest == nil {
			dest = got.array(got.dict(ad["A"])["D"])
		}
		switch {
		case dest == nil:
			targets = append(targets, "none")
		case dest[0] == Object(kept):
			targets = append(targets, "page 3")
		default:
			targets = append(targets, fmt.Sprint(dest[0]))
		}
	}
	if strings.Join(targets, ",") != "none,page 3,none" {
		t.Errorf("link targets = %q", targets)
	}
	if info := got.trailer["Info"]; info != nil {
		t.Errorf("info = %v", info)
	}
}

func TestOrganizeKeepsRepeatedFormsFillable(t *testing.T) {
	for _, compressed := range []bool{false, true} {
		out := organize(t, Sample(compressed), pick(0, 0, 0)...)
		d := mustOpen(t, out)
		if d.PageCount() != 3 || fieldNames(d) != "country,email,name,newsletter,notes,plan" {
			t.Fatalf("%d pages, fields %s", d.PageCount(), fieldNames(d))
		}
		filled, err := d.Fill(map[string]string{"name": "Grace", "plan": "pro", "newsletter": "true"})
		if err != nil {
			t.Fatal(err)
		}
		after := mustOpen(t, filled)
		pages, _ := after.Pages(nil)
		seen := map[Ref]bool{}
		for i, pg := range after.pages() {
			if n := strings.Count(pages[i].SVG, `data-f="name"`); n != 1 {
				t.Errorf("page %d has %d name fields", i, n)
			}
			if !strings.Contains(pages[i].SVG, ">Grace<") {
				t.Errorf("page %d doesn't show the value", i)
			}
			for _, a := range after.array(pg.dict["Annots"]) {
				ref, ok := a.(Ref)
				if !ok || seen[ref] {
					t.Fatalf("page %d shares the annotation %v", i, a)
				}
				seen[ref] = true
				if after.dict(a)["P"] != Object(pg.ref) {
					t.Errorf("page %d: annotation %v points at %v", i, ref, after.dict(a)["P"])
				}
			}
		}
		for _, f := range after.fields() {
			want := 3
			if f.Name == "plan" {
				want = 6
			}
			if len(f.widgets) != want {
				t.Errorf("%s has %d widgets, want %d", f.Name, len(f.widgets), want)
			}
		}
	}
}

func TestOrganizeFormsOfRemovedPagesGo(t *testing.T) {
	out := organize(t, mergedThree(t), pick(2, 0)...)
	got := mustOpen(t, out)
	if order(t, got) != "CCC,AAA" || len(got.Fields()) != 12 {
		t.Fatalf("got %s, %d fields", order(t, got), len(got.Fields()))
	}
	if bytes.Contains(out, []byte("BBB")) {
		t.Error("the removed page's values are still in the file")
	}
}

// Popups and replies point at another annotation of their page, also on a copy.
func TestOrganizeKeepsNotesTogetherOnCopies(t *testing.T) {
	src := buildPDF("",
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /Annots [4 0 R 5 0 R 6 0 R] >>",
		"<< /Type /Annot /Subtype /Text /Rect [0 0 1 1] /Popup 5 0 R >>",
		"<< /Type /Annot /Subtype /Popup /Rect [0 0 1 1] /Parent 4 0 R >>",
		"<< /Type /Annot /Subtype /Text /Rect [0 0 1 1] /IRT 4 0 R >>",
	)
	got := mustOpen(t, organize(t, src, pick(0, 0)...))
	for i, on := range annots(got) {
		if len(on) != 3 {
			t.Fatalf("page %d has %d annotations", i, len(on))
		}
		note, popup, reply := got.dict(on[0]), got.dict(on[1]), got.dict(on[2])
		if note["Popup"] != Object(on[1]) || popup["Parent"] != Object(on[0]) || reply["IRT"] != Object(on[0]) {
			t.Errorf("page %d: popup %v, parent %v, reply to %v, annotations %v", i, note["Popup"], popup["Parent"], reply["IRT"], on)
		}
	}
}

// The export values of a button list one entry per widget, so they follow the
// widgets that stay.
func TestOrganizeKeepsButtonExportValuesInStep(t *testing.T) {
	src := buildPDF("",
		"<< /Type /Catalog /Pages 2 0 R /AcroForm << /Fields [5 0 R] >> >>",
		"<< /Type /Pages /Kids [3 0 R 4 0 R] /Count 2 >>",
		"<< /Type /Page /Parent 2 0 R /Annots [6 0 R] >>",
		"<< /Type /Page /Parent 2 0 R /Annots [7 0 R] >>",
		"<< /FT /Btn /Ff 32768 /T (size) /Kids [6 0 R 7 0 R] /Opt [(small) (large)] >>",
		"<< /Type /Annot /Subtype /Widget /Parent 5 0 R /Rect [0 0 1 1] >>",
		"<< /Type /Annot /Subtype /Widget /Parent 5 0 R /Rect [0 0 1 1] >>",
	)
	got := mustOpen(t, organize(t, src, pick(1, 1)...))
	field := got.dict(got.array(got.acroForm()["Fields"])[0])
	var opts []string
	for _, o := range got.array(field["Opt"]) {
		s, _ := got.Resolve(o).(String)
		opts = append(opts, string(s))
	}
	if strings.Join(opts, ",") != "large,large" || len(got.array(field["Kids"])) != 2 {
		t.Errorf("opt = %v, kids = %v", opts, field["Kids"])
	}
}

func TestOrganizeChangesOfOneCopyStayThere(t *testing.T) {
	out := organize(t, pagesPDF(2), pick(0, 0)...)
	moved, err := mustOpen(t, out).MovePiece(PieceMove{Page: 0, X: 0, Y: 0, W: 0.5, H: 0.5, DX: 0.5, DY: 0.5})
	if err != nil {
		t.Fatal(err)
	}
	before, _ := mustOpen(t, out).Pages(nil)
	after, _ := mustOpen(t, moved).Pages(nil)
	if before[1].SVG != after[1].SVG || before[0].SVG == after[0].SVG {
		t.Error("the change should show on the first copy alone")
	}
}

func TestOrganizeRefuses(t *testing.T) {
	d := mustOpen(t, pagesPDF(3))
	for name, picks := range map[string][]PagePick{
		"nothing":                 nil,
		"a page before the first": pick(-1),
		"a page past the end":     pick(3),
		"a turn of 45 degrees":    {{Index: 0, Rotate: 45}},
		"a turn backwards":        {{Index: 0, Rotate: -90}},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := d.Organize(picks); err == nil {
				t.Error("want an error")
			}
		})
	}
}

// Without reading a page it can't be told what it shares with the others, so
// nothing may be removed. Reordering needs no reading.
func TestOrganizeNeedsToReadAPageToRemoveOthers(t *testing.T) {
	src := buildPDF("",
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R 4 0 R] /Count 2 /Resources 6 0 R >>",
		"<< /Type /Page /Parent 2 0 R /Contents 5 0 R >>",
		"<< /Type /Page /Parent 2 0 R >>",
		streamObj("/Filter /LZWDecode", "xx"),
		"<< /XObject << >> >>",
	)
	d := mustOpen(t, src)
	if _, err := d.Organize(pick(0)); !errors.Is(err, ErrInseparable) {
		t.Errorf("err = %v", err)
	}
	if _, err := d.Organize(pick(1, 0)); err != nil {
		t.Errorf("reordering: %v", err)
	}
}

func TestOrganizeBoundsWhatCopiesMultiply(t *testing.T) {
	page := func(annot string, n int) []byte {
		return buildPDF("",
			"<< /Type /Catalog /Pages 2 0 R >>",
			"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
			"<< /Type /Page /Parent 2 0 R /Annots ["+strings.Repeat(annot+" ", n)+"] >>",
		)
	}
	copies := func(n int) []PagePick { return make([]PagePick, n) }

	long := "<< /Subtype /Text /Rect [0 0 1 1] /Contents (" + strings.Repeat("a", 1<<20) + ") >>"
	if _, err := mustOpen(t, page(long, 1)).Organize(copies(100)); !errors.Is(err, ErrTooMuchToRepeat) {
		t.Errorf("large annotations: %v", err)
	}
	var objs []string
	var refs []string
	for i := range 100 {
		refs = append(refs, strconv.Itoa(i+4)+" 0 R")
		objs = append(objs, "<< /Type /Annot /Subtype /Text /Rect [0 0 1 1] >>")
	}
	many := buildPDF("", append([]string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /Annots [" + strings.Join(refs, " ") + "] >>",
	}, objs...)...)
	if _, err := mustOpen(t, many).Organize(copies(maxCopiedAnnots/100 + 2)); !errors.Is(err, ErrTooMuchToRepeat) {
		t.Errorf("many annotations: %v", err)
	}
	if _, err := mustOpen(t, many).Organize(copies(3)); err != nil {
		t.Errorf("a few copies: %v", err)
	}
}

// A font made of drawings may be written inside the resources, with the list
// every page shares as its own.
func TestOrganizeCutsTheResourcesOfInlineFonts(t *testing.T) {
	src := buildPDF("",
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R 4 0 R] /Count 2 /Resources 5 0 R >>",
		"<< /Type /Page /Parent 2 0 R /Contents 6 0 R >>",
		"<< /Type /Page /Parent 2 0 R >>",
		"<< /Font << /T3 << /Type /Font /Subtype /Type3 /CharProcs << /a 7 0 R >> /Resources 5 0 R >> >> /XObject << /Theirs 8 0 R >> >>",
		streamObj("", "BT /T3 1 Tf (a) Tj ET"),
		streamObj("", "0 0 1 1 re f"),
		streamObj("/Type /XObject /Subtype /Form /BBox [0 0 1 1]", "(REMOVED) Tj"),
	)
	if out := organize(t, src, pick(0)...); bytes.Contains(out, []byte("REMOVED")) {
		t.Error("a drawing of the removed page is still in the file")
	}
}

// A child field that takes its type from its parent stays one field, however
// often its page is repeated.
func TestOrganizeRepeatsNestedFields(t *testing.T) {
	src := buildPDF("",
		"<< /Type /Catalog /Pages 2 0 R /AcroForm << /Fields [4 0 R] >> >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /Annots [5 0 R] >>",
		"<< /FT /Tx /T (address) /Kids [5 0 R] >>",
		"<< /Type /Annot /Subtype /Widget /Parent 4 0 R /T (city) /V (Leon) /Rect [0 0 50 10] >>",
	)
	got := mustOpen(t, organize(t, src, pick(0, 0)...))
	if fieldNames(got) != "address.city" || got.Fields()[0].Value != "Leon" {
		t.Fatalf("fields = %+v", got.Fields())
	}
	if f := got.fields()[0]; len(f.widgets) != 2 {
		t.Errorf("%d widgets, want 2", len(f.widgets))
	}
}

// A name means a different thing in each category of the resources, so a page
// keeps the entry of the category its operator looks in, and no other.
func TestOrganizeKeepsResourcesByCategory(t *testing.T) {
	tests := []struct{ name, category, draws string }{
		{"a font", "Font", "BT /X1 12 Tf ET"},
		{"a drawing", "XObject", "/X1 Do"},
		{"a graphics state", "ExtGState", "/X1 gs"},
		{"a shading", "Shading", "/X1 sh"},
		{"a fill pattern", "Pattern", "/Pattern cs /X1 scn"},
		{"a stroke pattern", "Pattern", "/Pattern CS 1 /X1 SCN"},
		{"marked content", "Properties", "/OC /X1 BDC EMC"},
		{"a marked point", "Properties", "/Tag /X1 DP"},
	}
	// The same name in every category of a list both pages share.
	categories := []string{"Font", "XObject", "ExtGState", "Shading", "Pattern", "Properties"}
	var resources strings.Builder
	var entries []string
	for i, c := range categories {
		fmt.Fprintf(&resources, "/%s << /X1 %d 0 R >> ", c, i+7)
		entry := "<< /Marker (in-" + c + ") >>"
		if c == "XObject" || c == "Pattern" {
			entry = streamObj("/Subtype /Form /Marker (in-"+c+") /Resources << >>", "")
		}
		entries = append(entries, entry)
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			src := buildPDF("", append([]string{
				"<< /Type /Catalog /Pages 2 0 R >>",
				"<< /Type /Pages /Kids [3 0 R 4 0 R] /Count 2 /Resources 5 0 R >>",
				"<< /Type /Page /Parent 2 0 R /Contents 6 0 R >>",
				"<< /Type /Page /Parent 2 0 R >>",
				"<< " + resources.String() + ">>",
				streamObj("", tt.draws),
			}, entries...)...)
			out := organize(t, src, pick(0)...)
			for _, c := range categories {
				if got, want := bytes.Contains(out, []byte("(in-"+c+")")), c == tt.category; got != want {
					t.Errorf("the %s entry is in the file: %v, want %v", c, got, want)
				}
			}
		})
	}
}

// A font set by a graphics state and drawn with the page's resources keeps what
// its glyphs draw.
func TestOrganizeKeepsWhatFontsOfGraphicsStatesDraw(t *testing.T) {
	src := buildPDF("",
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R 4 0 R] /Count 2 /Resources 5 0 R >>",
		"<< /Type /Page /Parent 2 0 R /Contents 6 0 R >>",
		"<< /Type /Page /Parent 2 0 R >>",
		"<< /ExtGState << /G << /Font [7 0 R 1] >> >> /XObject << /Glyph 9 0 R >> >>",
		streamObj("", "/G gs BT (a) Tj ET"),
		"<< /Type /Font /Subtype /Type3 /CharProcs << /a 8 0 R >> >>",
		streamObj("", "/Glyph Do"),
		streamObj("/Subtype /Form /BBox [0 0 1 1] /Marker (in-glyph)", ""),
	)
	if out := organize(t, src, pick(0)...); !bytes.Contains(out, []byte("(in-glyph)")) {
		t.Error("what the font draws is gone")
	}
}

// allocated runs f and tells how many bytes it asked for, freed or not.
func allocated(f func()) uint64 {
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	f()
	runtime.ReadMemStats(&after)
	return after.TotalAlloc - before.TotalAlloc
}

// Lists written in a dictionary are copied with it, once for each copy, so the
// copying itself has to stop when they add up to too much.
func TestOrganizeStopsCopyingWhenTooMuch(t *testing.T) {
	numbers := "[" + strings.Repeat("1 ", 100_000) + "]"
	document := func(tree, page, annot string) []byte {
		return buildPDF("",
			"<< /Type /Catalog /Pages 2 0 R >>",
			"<< /Type /Pages /Kids [3 0 R] /Count 1 "+tree+">>",
			"<< /Type /Page /Parent 2 0 R "+page+">>",
			"<< /Type /Annot /Subtype /Ink /Rect [0 0 1 1] "+annot+">>",
		)
	}
	// Pages that inherit from their tree each get a copy of what they inherit.
	var kids []string
	leaves := make([]string, 500)
	backwards := make([]PagePick, len(leaves))
	for i := range leaves {
		kids = append(kids, strconv.Itoa(i+3)+" 0 R")
		leaves[i] = "<< /Type /Page /Parent 2 0 R >>"
		backwards[i] = PagePick{Index: len(leaves) - 1 - i}
	}
	inheriting := buildPDF("", append([]string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [" + strings.Join(kids, " ") + "] /Count 500 /Resources << /ColorSpace << /C " + numbers + " >> >> >>",
	}, leaves...)...)
	repeated := make([]PagePick, 500)

	tests := map[string]struct {
		src   []byte
		picks []PagePick
	}{
		"an annotation":                {document("", "/Annots [4 0 R] ", "/InkList ["+numbers+"] "), repeated},
		"an annotation in the list":    {document("", "/Annots [<< /Subtype /Ink /InkList "+numbers+" >>] ", ""), repeated},
		"a value of the page":          {document("", "/Group << /S /Transparency /X "+numbers+" >> ", ""), repeated},
		"a value the page inherits":    {document("/MediaBox "+numbers+" ", "", ""), repeated},
		"resources many pages inherit": {inheriting, backwards},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			d := mustOpen(t, tt.src)
			var err error
			n := allocated(func() { _, err = d.Organize(tt.picks) })
			if !errors.Is(err, ErrTooMuchToRepeat) {
				t.Errorf("err = %v", err)
			}
			if n > 256<<20 {
				t.Errorf("%d MB allocated", n>>20)
			}
		})
	}
}

// A widget belongs to one field once, however often it is listed there or in
// others.
func TestOrganizeTakesAWidgetOnce(t *testing.T) {
	src := buildPDF("",
		"<< /Type /Catalog /Pages 2 0 R /AcroForm << /Fields [4 0 R 6 0 R] >> >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /Annots [5 0 R] >>",
		"<< /FT /Tx /T (name) /Kids ["+strings.Repeat("5 0 R ", 20_000)+"] >>",
		"<< /Type /Annot /Subtype /Widget /Parent 4 0 R /Rect [0 0 1 1] >>",
		"<< /FT /Tx /T (again) /Kids [5 0 R] >>",
	)
	d := mustOpen(t, src)
	var out []byte
	var err error
	if n := allocated(func() { out, err = d.Organize(make([]PagePick, 500)) }); n > 256<<20 {
		t.Errorf("%d MB allocated", n>>20)
	}
	if err != nil {
		t.Fatal(err)
	}
	got := mustOpen(t, out)
	fields := got.array(got.acroForm()["Fields"])
	if len(fields) != 1 || len(got.array(got.dict(fields[0])["Kids"])) != 500 {
		t.Errorf("fields = %d", len(fields))
	}
}

// linkedPDF has pages of links. Each page has a list of its own, or all of them
// list the annotations of the first.
func linkedPDF(pages, links int, shared bool) []byte {
	var kids []string
	objs := []string{"<< /Type /Catalog /Pages 2 0 R >>", ""}
	list := ""
	for range pages {
		page := len(objs) + 1
		kids = append(kids, strconv.Itoa(page)+" 0 R")
		var annots []string
		if !shared || list == "" {
			for i := range links {
				annots = append(annots, strconv.Itoa(page+1+i)+" 0 R")
			}
			list = strings.Join(annots, " ")
		}
		objs = append(objs, "<< /Type /Page /Parent 2 0 R /Annots ["+list+"] >>")
		for range annots {
			objs = append(objs, "<< /Type /Annot /Subtype /Link /Rect [0 0 1 1] /A << /S /URI /URI (https://example.com) >> >>")
		}
	}
	objs[1] = "<< /Type /Pages /Kids [" + strings.Join(kids, " ") + "] /Count " + strconv.Itoa(pages) + " >>"
	return buildPDF("", objs...)
}

// Only copies count against the limit of annotations: a long document full of
// links can be put in another order.
func TestOrganizeLimitsOnlyRepeatedAnnotations(t *testing.T) {
	const pages, links = 500, 41
	backwards := make([]PagePick, pages)
	for i := range backwards {
		backwards[i] = PagePick{Index: pages - 1 - i}
	}

	out, err := mustOpen(t, linkedPDF(pages, links, false)).Organize(backwards)
	if err != nil {
		t.Fatalf("reordering: %v", err)
	}
	total := 0
	for _, on := range annots(mustOpen(t, out)) {
		total += len(on)
	}
	if total != pages*links {
		t.Errorf("%d annotations, want %d", total, pages*links)
	}

	// Pages listing the same annotations copy them, though none is picked twice.
	if _, err := mustOpen(t, linkedPDF(pages, links, true)).Organize(backwards); !errors.Is(err, ErrTooMuchToRepeat) {
		t.Errorf("shared lists: %v", err)
	}
}

// The references of a signature point at parts of the document, the catalog
// among them. Copying the signature takes none of those parts along.
func TestOrganizeDoesNotFollowSignatureReferences(t *testing.T) {
	targets := map[string]string{"the catalog": "1 0 R", "the page tree": "2 0 R", "a page left out": "4 0 R"}
	// A catalog should say what it is, but readers take one that doesn't.
	for kind, typ := range map[string]string{"typed": "/Type /Catalog ", "untyped": ""} {
		for name, target := range targets {
			t.Run(kind+" catalog, data is "+name, func(t *testing.T) {
				src := buildPDF("",
					"<< "+typ+"/Pages 2 0 R /AcroForm << /Fields [5 0 R] >> /Outlines 9 0 R >>",
					"<< /Type /Pages /Kids [3 0 R 4 0 R] /Count 2 >>",
					"<< /Type /Page /Parent 2 0 R /Annots [6 0 R] >>",
					"<< /Type /Page /Parent 2 0 R /Contents 8 0 R >>",
					"<< /FT /Sig /T (signature) /V 7 0 R /Kids [6 0 R] >>",
					"<< /Type /Annot /Subtype /Widget /Parent 5 0 R /Rect [0 0 1 1] >>",
					"<< /Type /Sig /Reference [<< /Type /SigRef /TransformMethod /FieldMDP /Data "+target+" >>] >>",
					streamObj("", "BT (REMOVED-CONTENT) Tj ET"),
					"<< /First 10 0 R /Last 10 0 R >>",
					"<< /Title (REMOVED-BOOKMARK) /Parent 9 0 R /Dest [4 0 R /Fit] >>",
				)
				out := organize(t, src, pick(0)...)
				if at := bytes.Index(out, []byte("REMOVED")); at >= 0 {
					t.Errorf("%q is still in the file", out[at:min(at+24, len(out))])
				}
				got := mustOpen(t, out)
				if fields := got.array(got.acroForm()["Fields"]); got.PageCount() != 1 || len(fields) != 1 {
					t.Errorf("%d pages, %d fields", got.PageCount(), len(fields))
				}
			})
		}
	}
}

// mentioned lists which of the words are in the file, as bytes or inside a
// decoded stream.
func mentioned(t *testing.T, data []byte, words ...string) []string {
	t.Helper()
	d := mustOpen(t, data)
	all := [][]byte{data}
	for n := range d.xref {
		if s, ok := d.object(n).(*Stream); ok {
			if plain, err := d.decode(s); err == nil {
				all = append(all, plain)
			}
		}
	}
	var out []string
	for _, w := range words {
		if slices.ContainsFunc(all, func(b []byte) bool { return bytes.Contains(b, []byte(w)) }) {
			out = append(out, w)
		}
	}
	return out
}

// What the builder copies along with a kept page is limited to what that page
// uses.
func TestPagesTakenKeepOnlyWhatTheyUse(t *testing.T) {
	// Object 3 is the page taken and object 4 the other one; extra ones start at 5.
	document := func(catalog, page string, objs ...string) []byte {
		return buildPDF("", append([]string{
			"<< /Type /Catalog /Pages 2 0 R " + catalog + " >>",
			"<< /Type /Pages /Kids [3 0 R 4 0 R] /Count 2 >>",
			"<< /Type /Page /Parent 2 0 R " + page + " >>",
			"<< /Type /Page /Parent 2 0 R >>",
		}, objs...)...)
	}
	tests := []struct {
		name       string
		src        []byte
		kept, left []string
	}{
		{
			"layers",
			document("/OCProperties << /OCGs [5 0 R 6 0 R] /D << /Order [(LEFT-LABEL) 5 0 R 6 0 R] /ON [5 0 R 6 0 R] /OFF [6 0 R]"+
				" /AS [<< /Event /View /Category [/View] /OCGs [5 0 R 6 0 R] >>] /Name (LEFT-CONFIG) >> /Configs [<< /Name (LEFT-OTHER) >>] >>",
				"/Contents 7 0 R /Resources << /Properties << /L 5 0 R >> >>",
				"<< /Type /OCG /Name (KEPT-LAYER) >>",
				"<< /Type /OCG /Name (LEFT-LAYER) >>",
				streamObj("", "/OC /L BDC EMC")),
			[]string{"KEPT-LAYER", "/OCProperties", "/Event /View"},
			[]string{"LEFT-LAYER", "LEFT-LABEL", "LEFT-CONFIG", "LEFT-OTHER"},
		},
		{
			"a thread action",
			document("", "/Annots [5 0 R]",
				"<< /Type /Annot /Subtype /Link /Rect [0 0 1 1] /A << /S /Thread /D 6 0 R /B 7 0 R >> >>",
				"<< /F 7 0 R /I << /Title (LEFT-THREAD) >> >>",
				"<< /T 6 0 R >>"),
			nil, []string{"LEFT-THREAD"},
		},
		{
			"structure destinations",
			document("", "/Annots [5 0 R]",
				"<< /Type /Annot /Subtype /Link /Rect [0 0 1 1] /A << /S /GoTo /D [3 0 R /Fit] /SD [6 0 R /Fit] >> >>",
				"<< /S /P /P 7 0 R >>",
				"<< /K [6 0 R 8 0 R] >>",
				"<< /S /P /P 7 0 R /Alt (LEFT-ALT) >>"),
			[]string{"/GoTo"}, []string{"LEFT-ALT"},
		},
		{
			"private data of a drawing",
			document("", "/Contents 6 0 R /Resources << /XObject << /X 5 0 R >> >>",
				streamObj("/Type /XObject /Subtype /Form /BBox [0 0 1 1] /PieceInfo << /App << /Private (LEFT-PRIVATE) >> >>", "(KEPT-DRAWING) Tj"),
				streamObj("", "/X Do")),
			[]string{"KEPT-DRAWING"}, []string{"LEFT-PRIVATE"},
		},
		{
			"fonts of the form",
			document("/AcroForm << /Fields [5 0 R] /DA (/F1 0 Tf 0 g) /DR << /Font << /F1 6 0 R /F2 7 0 R /F3 8 0 R >> >> >>",
				"/Annots [5 0 R]",
				"<< /Type /Annot /Subtype /Widget /FT /Tx /T (a) /DA (/F2 9 Tf 0 g) /Rect [0 0 1 1] >>",
				"<< /Type /Font /Marker (KEPT-DEFAULT) >>",
				"<< /Type /Font /Marker (KEPT-OWN) >>",
				"<< /Type /Font /Marker (LEFT-FONT) >>"),
			[]string{"KEPT-DEFAULT", "KEPT-OWN"}, []string{"LEFT-FONT"},
		},
		{
			"options of a button",
			buildPDF("",
				"<< /Type /Catalog /Pages 2 0 R /AcroForm << /Fields [5 0 R] >> >>",
				"<< /Type /Pages /Kids [3 0 R 4 0 R] /Count 2 >>",
				"<< /Type /Page /Parent 2 0 R /Annots [6 0 R] >>",
				"<< /Type /Page /Parent 2 0 R /Annots [7 0 R] >>",
				"<< /FT /Btn /T (size) /Kids [6 0 R 7 0 R] /Opt [(a) (LEFT-OPTION) (c)] >>",
				"<< /Type /Annot /Subtype /Widget /Parent 5 0 R /Rect [0 0 1 1] >>",
				"<< /Type /Annot /Subtype /Widget /Parent 5 0 R /Rect [0 0 1 1] >>",
			),
			nil, []string{"LEFT-OPTION"},
		},
		{
			"resource lists named elsewhere",
			document("", "/Annots [8 0 R] /Contents 9 0 R /Resources 5 0 R",
				"<< /XObject 6 0 R >>",
				"<< /Used 7 0 R /Unused 10 0 R >>",
				streamObj("/Type /XObject /Subtype /Form /BBox [0 0 1 1]", "(KEPT-DRAWING) Tj"),
				"<< /Type /Annot /Subtype /Text /Rect [0 0 1 1] /DR 5 0 R /Extra 6 0 R >>",
				streamObj("", "/Used Do"),
				streamObj("/Type /XObject /Subtype /Form /BBox [0 0 1 1]", "(LEFT-DRAWING) Tj")),
			[]string{"KEPT-DRAWING"}, []string{"LEFT-DRAWING"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out := organize(t, tt.src, pick(0)...)
			if got := mentioned(t, out, tt.left...); got != nil {
				t.Errorf("should not be in the file: %q", got)
			}
			if got := mentioned(t, out, tt.kept...); len(got) != len(tt.kept) {
				t.Errorf("in the file: %q, want all of %q", got, tt.kept)
			}
		})
	}
}

// A button keeps its chosen value only while a widget on a new page has it.
func TestPagesTakenKeepAButtonValueOnlyWithItsWidget(t *testing.T) {
	widget := func(parent, state string) string {
		return "<< /Type /Annot /Subtype /Widget /Parent " + parent + " /Rect [0 0 9 9] /AS /Off /AP << /N << /" + state + " 8 0 R /Off 8 0 R >> >> >>"
	}
	// Object 6 is the widget on the page taken and object 7 the one on the other.
	document := func(field, parent, first, second string, extra ...string) []byte {
		return buildPDF("", append([]string{
			"<< /Type /Catalog /Pages 2 0 R /AcroForm << /Fields [" + field + "] >> >>",
			"<< /Type /Pages /Kids [3 0 R 4 0 R] /Count 2 >>",
			"<< /Type /Page /Parent 2 0 R /Annots [6 0 R] >>",
			"<< /Type /Page /Parent 2 0 R /Annots [7 0 R] >>",
			parent,
			widget("5 0 R", first),
			widget("5 0 R", second),
			streamObj("/Subtype /Form /BBox [0 0 9 9]", ""),
		}, extra...)...)
	}
	radio := func(values string) string {
		return "<< /FT /Btn /Ff 32768 /T (pick) " + values + " /Kids [6 0 R 7 0 R] >>"
	}
	tests := []struct {
		name  string
		src   []byte
		value string // of the field in the new file
		gone  bool   // the value naming LEFT
	}{
		{"chosen on the other page", document("5 0 R", radio("/V /LEFT /DV /LEFT"), "Here", "LEFT"), "Off", true},
		{"a value held elsewhere", document("5 0 R", radio("/V 9 0 R"), "Here", "LEFT", "/LEFT"), "Off", true},
		{"a value written as text", document("5 0 R", radio("/V (LEFT)"), "Here", "LEFT"), "Off", true},
		{"a value on the parent of the field", document("9 0 R",
			"<< /T (pick) /Parent 9 0 R /Kids [6 0 R 7 0 R] >>", "Here", "LEFT",
			"<< /FT /Btn /Ff 32768 /T (group) /V /LEFT /Kids [5 0 R] >>"), "Off", true},
		{"a value written on a widget", buildPDF("",
			"<< /Type /Catalog /Pages 2 0 R /AcroForm << /Fields [5 0 R] >> >>",
			"<< /Type /Pages /Kids [3 0 R 4 0 R] /Count 2 >>",
			"<< /Type /Page /Parent 2 0 R /Annots [6 0 R] >>",
			"<< /Type /Page /Parent 2 0 R /Annots [7 0 R] >>",
			radio(""),
			widget("5 0 R /V /LEFT /DV /LEFT", "Here"),
			widget("5 0 R", "LEFT"),
			streamObj("/Subtype /Form /BBox [0 0 9 9]", ""),
		), "Off", true},
		{"chosen on the page taken", document("5 0 R", radio("/V /Here /DV /Here"), "Here", "There"), "Here", false},
		{"the same state on both pages", document("5 0 R", radio("/V /Same"), "Same", "Same"), "Same", false},
		{"chosen under the parent of the field", document("9 0 R",
			"<< /T (pick) /Parent 9 0 R /Kids [6 0 R 7 0 R] >>", "Here", "There",
			"<< /FT /Btn /Ff 32768 /T (group) /V /Here /Kids [5 0 R] >>"), "Here", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out := organize(t, tt.src, pick(0)...)
			if got := mentioned(t, out, "LEFT"); tt.gone && got != nil {
				t.Errorf("the value is still in the file")
			}
			d := mustOpen(t, out)
			fields := d.Fields()
			if len(fields) != 1 || fields[0].Value != tt.value || len(fields[0].Options) != 1 {
				t.Fatalf("fields = %+v", fields)
			}
			filled, err := d.Fill(map[string]string{fields[0].Name: fields[0].Options[0]})
			if err != nil {
				t.Fatal(err)
			}
			if got := mustOpen(t, filled).Fields()[0].Value; got != fields[0].Options[0] {
				t.Errorf("filled value = %q", got)
			}
		})
	}
}

// A new PDF with pages left out lists only the color spaces it draws with.
func TestPagesTakenKeepOnlyTheColorSpacesDrawnWith(t *testing.T) {
	spot := func(colorant string) string {
		return "[/Separation /" + colorant + " /DeviceGray << /FunctionType 2 /Domain [0 1] /N 1 >>]"
	}
	shading := "<< /ShadingType 2 /ColorSpace /Used /Coords [0 0 1 1] >>"
	image := "/Subtype /Image /Width 1 /Height 1 /BitsPerComponent 8 /ColorSpace /Used"
	// The page taken draws with the list both pages share, which has Used,
	// LEFT-SPOT under Other, and the entries of spaces. Object 7 is the image.
	document := func(content, used, spaces, extra string) []byte {
		return buildPDF("",
			"<< /Type /Catalog /Pages 2 0 R >>",
			"<< /Type /Pages /Kids [3 0 R 4 0 R] /Count 2 /Resources 5 0 R >>",
			"<< /Type /Page /Parent 2 0 R /Contents 6 0 R >>",
			"<< /Type /Page /Parent 2 0 R >>",
			"<< /ColorSpace << /Used "+used+" /Other "+spot("LEFT-SPOT")+" "+spaces+" >> "+extra+" >>",
			streamObj("", content),
			streamObj(image, "a"),
		)
	}
	drawn := func(content, extra string) []byte {
		return document(content, spot("KEPT-SPOT"), "", extra)
	}
	based := func(top string) []byte {
		return document("/Top cs", spot("KEPT-SPOT"), "/Top "+top, "")
	}
	function := "<< /FunctionType 2 /Domain [0 1] /N 1 >>"
	tests := []struct {
		name string
		src  []byte
		kept []string
	}{
		{"a fill color", drawn("/Used cs 1 scn", ""), []string{"KEPT-SPOT"}},
		{"a stroke color", drawn("/Used CS 1 SCN", ""), []string{"KEPT-SPOT"}},
		{"an inline image", drawn("BI /W 1 /H 1 /BPC 8 /CS /Used ID a EI", ""), []string{"KEPT-SPOT"}},
		{"the base of an inline image", drawn("BI /W 1 /H 1 /BPC 8 /CS [/I /Used 0 <00>] ID a EI", ""), []string{"KEPT-SPOT"}},
		{"an image", drawn("/X Do", "/XObject << /X 7 0 R >>"), []string{"KEPT-SPOT"}},
		{"a shading", drawn("/S sh", "/Shading << /S "+shading+" >>"), []string{"KEPT-SPOT"}},
		{"a shading pattern", drawn("/Pattern cs /P scn", "/Pattern << /P << /PatternType 2 /Shading "+shading+" >> >>"), []string{"KEPT-SPOT"}},
		{"the base of an indexed space", based("[/Indexed /Used 0 <00>]"), []string{"KEPT-SPOT"}},
		{"the base of a pattern space", based("[/Pattern /Used]"), []string{"KEPT-SPOT"}},
		{"the alternate of a spot color", based("[/DeviceN [/Other] /Used " + function + "]"), []string{"KEPT-SPOT"}},
		{"a colorant named like another entry", document("/Used cs", spot("Other"), "", ""), []string{"/Separation"}},
		{"a default for device colors", document("1 g", spot("KEPT-SPOT"), "/DefaultGray "+spot("KEPT-DEFAULT"), ""), []string{"KEPT-DEFAULT"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out := organize(t, tt.src, pick(0)...)
			if got := mentioned(t, out, "LEFT-SPOT"); got != nil {
				t.Errorf("should not be in the file: %q", got)
			}
			if got := mentioned(t, out, tt.kept...); len(got) != len(tt.kept) {
				t.Errorf("in the file: %q, want all of %q", got, tt.kept)
			}
		})
	}
	t.Run("no page left out", func(t *testing.T) {
		out := organize(t, drawn("/Used cs", ""), pick(1, 0)...)
		if got := mentioned(t, out, "LEFT-SPOT", "KEPT-SPOT"); len(got) != 2 {
			t.Errorf("in the file: %q", got)
		}
	})
}

// A transparency group names its color space outside any content, so the name
// is kept along with the page or drawing that has the group.
func TestPagesTakenKeepTheColorSpaceOfAGroup(t *testing.T) {
	space := func(marker string) string {
		return "[/CalRGB << /WhitePoint [0.95 1 1.09] /" + marker + " true >>]"
	}
	const group = "/Group << /S /Transparency /CS /Used >>"
	shared := "/Used " + space("KEPT")
	own := "/Resources << /ColorSpace << " + shared + " >> >>"
	// Object 5 is the page taken and object 6 the other one. They come from
	// two PDFs, so that either can be removed. Both draw with the list in
	// object 7, object 9 is a form and object 10 an annotation showing it.
	document := func(page, content, listed, form string) []byte {
		return buildPDF("",
			"<< /Type /Catalog /Pages 2 0 R >>",
			"<< /Type /Pages /Kids [3 0 R 4 0 R] /Count 2 /TinyParts true /Resources 7 0 R >>",
			"<< /Type /Pages /Parent 2 0 R /Kids [5 0 R] /Count 1 >>",
			"<< /Type /Pages /Parent 2 0 R /Kids [6 0 R] /Count 1 >>",
			"<< /Type /Page /Parent 3 0 R /Contents 8 0 R "+page+" >>",
			"<< /Type /Page /Parent 4 0 R /Group << /S /Transparency /CS /Other >> >>",
			"<< /ColorSpace << /Other "+space("LEFT")+" "+listed+" >> /XObject << /X 9 0 R >>"+
				" /ExtGState << /G << /SMask << /S /Luminosity /G 9 0 R >> >> >> >>",
			streamObj("", content),
			streamObj("/Type /XObject /Subtype /Form /BBox [0 0 9 9] "+form, ""),
			"<< /Type /Annot /Subtype /Stamp /Rect [0 0 9 9] /AP << /N 9 0 R >> >>",
		)
	}
	tests := []struct {
		name  string
		src   []byte
		drawn bool // the group belongs to something the page taken shows
	}{
		{"a page", document(group, "", shared, ""), true},
		{"a form with its own list", document("", "/X Do", "", group+" "+own), true},
		{"a form with the name in the list of the page", document("", "/X Do", shared, group+" /Resources << >>"), true},
		{"a form without a list", document("", "/X Do", shared, group), true},
		{"a soft mask", document("", "/G gs", shared, group), true},
		{"an annotation appearance", document("/Annots [10 0 R]", "", "", group+" "+own), true},
		{"a form that is not drawn", document("", "", shared, group), false},
		{"a space nested too deeply to follow", document("/Group << /S /Transparency /CS "+
			strings.Repeat("[/Indexed ", 10)+"/Used"+strings.Repeat(" 0 <00>]", 10)+" >>", "", shared, ""), false},
	}
	paths := []struct {
		name string
		take func(*Doc) ([]byte, error)
	}{
		{"organize", func(d *Doc) ([]byte, error) { return d.Organize(pick(0)) }},
		{"extract", func(d *Doc) ([]byte, error) { return d.ExtractPages([]int{0}) }},
		{"remove a PDF", func(d *Doc) ([]byte, error) { return d.RemovePart(1) }},
	}
	for _, tt := range tests {
		for _, path := range paths {
			t.Run(tt.name+"/"+path.name, func(t *testing.T) {
				out, err := path.take(mustOpen(t, tt.src))
				if err != nil {
					t.Fatal(err)
				}
				if got := mentioned(t, out, "LEFT"); got != nil {
					t.Errorf("should not be in the file: %q", got)
				}
				if got := mentioned(t, out, "KEPT") != nil; got != tt.drawn {
					t.Errorf("the color space of the group is in the file: %v, want %v", got, tt.drawn)
				}
			})
		}
	}
}

// The title and author describe the whole document.
func TestPagesTakenLeaveTheInformationBehind(t *testing.T) {
	d, err := Open(pagesPDF(2))
	if err != nil {
		t.Fatal(err)
	}
	u := d.newUpdate()
	d.trailer["Info"] = u.add(Dict{"Title": String("WHOLE-TITLE"), "Author": String("WHOLE-AUTHOR")})
	src, err := u.bytes()
	if err != nil {
		t.Fatal(err)
	}
	extract := func(pages ...int) []byte {
		out, err := mustOpen(t, src).ExtractPages(pages)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	for name, tt := range map[string]struct {
		out  []byte
		kept bool
	}{
		"a page organized out":  {organize(t, src, pick(0)...), false},
		"a page repeated alone": {organize(t, src, pick(1, 1)...), false},
		"a page split off":      {extract(0), false},
		"pages reordered":       {organize(t, src, pick(1, 0)...), true},
		"a page duplicated":     {organize(t, src, pick(0, 1, 0)...), true},
		"every page split off":  {extract(0, 1), true},
	} {
		t.Run(name, func(t *testing.T) {
			if got := mentioned(t, tt.out, "WHOLE-TITLE", "WHOLE-AUTHOR"); len(got) == 2 != tt.kept || len(got) == 1 {
				t.Errorf("in the file: %q", got)
			}
		})
	}
}

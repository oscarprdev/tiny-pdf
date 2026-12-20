package pdf

import (
	"bytes"
	"math"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

var titleRe = regexp.MustCompile(`<text ([^>]*)transform="matrix\(([^)]*)\)"[^>]*>Tiny PDF sample form</text>`)

// titles returns the translation of every "Tiny PDF sample form" drawn on
// a page, and whether each one is a run of the page content (has data-r).
func titles(t *testing.T, data []byte) (pos [][2]float64, own []bool) {
	t.Helper()
	pages, _ := mustOpen(t, data).Pages(nil)
	for _, m := range titleRe.FindAllStringSubmatch(pages[0].SVG, -1) {
		f := strings.Fields(m[2])
		if len(f) != 6 {
			t.Fatalf("matrix = %q", m[2])
		}
		e, _ := strconv.ParseFloat(f[4], 64)
		g, _ := strconv.ParseFloat(f[5], 64)
		pos = append(pos, [2]float64{e, g})
		own = append(own, strings.Contains(m[1], "data-r"))
	}
	return pos, own
}

// The title of the sample sits near the top left of the page.
var titleBox = PieceMove{Page: 0, X: 0.08, Y: 0.05, W: 0.6, H: 0.06}

func within(a, b float64) bool { return math.Abs(a-b) < 0.01 }

func TestMovePieceDrawsItAgainWhereItWent(t *testing.T) {
	for _, compressed := range []bool{false, true} {
		src := Sample(compressed)
		before, _ := titles(t, src)
		if len(before) != 1 {
			t.Fatalf("%d titles before", len(before))
		}

		req := titleBox
		req.DX, req.DY = 0.1, 0.2
		out, err := mustOpen(t, src).MovePiece(req)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.HasPrefix(out, src) {
			t.Fatal("the change must be appended to the original bytes")
		}
		if mustOpen(t, out).PageCount() != 1 {
			t.Fatal("page count changed")
		}

		after, own := titles(t, out)
		// The old one is still in the content (under the white) and a copy
		// sits where the piece went: 0.1 of 612 to the right, 0.2 of 792 down.
		if len(after) != 2 || !own[0] || own[1] {
			t.Fatalf("titles after = %v own=%v", after, own)
		}
		if !within(after[1][0]-after[0][0], 0.1*612) || !within(after[1][1]-after[0][1], -0.2*792) {
			t.Errorf("moved by %v, %v", after[1][0]-after[0][0], after[1][1]-after[0][1])
		}
	}
}

// What was in the page keeps its operator numbers, so a click or an edit
// made before the move still points at the same text.
func TestMovePieceKeepsOperatorNumbers(t *testing.T) {
	src := Sample(false)
	runs := func(data []byte) map[string]string {
		pages, _ := mustOpen(t, data).Pages(nil)
		out := map[string]string{}
		for _, m := range textRe.FindAllStringSubmatch(pages[0].SVG, -1) {
			out[m[1]] = m[2]
		}
		return out
	}
	req := titleBox
	req.DY = 0.3
	out, err := mustOpen(t, src).MovePiece(req)
	if err != nil {
		t.Fatal(err)
	}
	was, now := runs(src), runs(out)
	for run, text := range was {
		if now[run] != text {
			t.Errorf("run %s was %q, now %q", run, text, now[run])
		}
	}
}

// The piece can be moved more than once, and text elsewhere can still be
// edited after it.
func TestMovePieceTwiceThenEditText(t *testing.T) {
	d := mustOpen(t, Sample(false))
	req := titleBox
	req.DY = 0.2
	once, err := d.MovePiece(req)
	if err != nil {
		t.Fatal(err)
	}
	// Move what is now at the new place further: down again, and right.
	req.Y += 0.2
	req.DX = 0.1
	twice, err := mustOpen(t, once).MovePiece(req)
	if err != nil {
		t.Fatal(err)
	}
	pos, _ := titles(t, twice)
	// Four titles are in the SVG: the page's own, the first copy, and the
	// two copies the second move drew (the page as it was, clipped). The
	// last one is the piece as it shows now: 0.1 right and 0.4 down.
	if len(pos) != 4 || !within(pos[3][0]-pos[0][0], 0.1*612) || !within(pos[3][1]-pos[0][1], -0.4*792) {
		t.Fatalf("titles = %v", pos)
	}

	pages, _ := mustOpen(t, twice).Pages(nil)
	m := regexp.MustCompile(`data-r="(\d+)"[^>]*>Full name<`).FindStringSubmatch(pages[0].SVG)
	if m == nil {
		t.Fatal("no label on the page")
	}
	run, _ := strconv.Atoi(m[1])
	edited, e, err := mustOpen(t, twice).EditText(TextRequest{Page: 0, Start: &TextPos{run, 0}, End: &TextPos{run, 4}, Selected: "Full"})
	if err != nil || e.ID == 0 {
		t.Fatalf("edit = %+v, %v", e, err)
	}
	if got, _ := titles(t, edited); len(got) != 4 {
		t.Fatalf("an edit changed the moved pieces: %v", got)
	}
}

func TestMovePieceStaysOnThePage(t *testing.T) {
	src := Sample(false)
	req := titleBox
	req.DX, req.DY = 5, -5 // far past the edges
	out, err := mustOpen(t, src).MovePiece(req)
	if err != nil {
		t.Fatal(err)
	}
	pos, _ := titles(t, out)
	// Right edge: the box ends at 1; top edge: it starts at 0.
	if !within(pos[1][0]-pos[0][0], (1-req.X-req.W)*612) || !within(pos[1][1]-pos[0][1], req.Y*792) {
		t.Errorf("clamped move = %v", pos)
	}
}

func TestMovePieceRejectsWhatItCannotDo(t *testing.T) {
	d := mustOpen(t, Sample(false))
	src := Sample(false)

	if out, err := d.MovePiece(titleBox); err != nil || !bytes.Equal(out, src) {
		t.Errorf("not moving anything should change nothing: %v", err)
	}
	for name, req := range map[string]PieceMove{
		"no such page": {Page: 3, W: 0.5, H: 0.5, DX: 0.1},
		"before first": {Page: -1, W: 0.5, H: 0.5, DX: 0.1},
		"no width":     {Page: 0, X: 0.5, W: 0, H: 0.5, DX: 0.1},
		"off the page": {Page: 0, X: 1.5, W: 0.5, H: 0.5, DX: 0.1},
	} {
		if _, err := d.MovePiece(req); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}

// A page that left q operators open still gets the white and the copy
// drawn in a clean graphics state.
func TestMovePieceClosesOpenSaves(t *testing.T) {
	src := bytes.Replace(Sample(false), []byte("BT /Helv 22 Tf 72 730 Td (Tiny PDF sample form) Tj ET"), []byte("q 0.5 0 0 0.5 0 0 cm BT /Helv 22 Tf 144 1460 Td (Tiny PDF sample form) Tj ET"), 1)
	// The sample's offsets are no longer exact, which Open repairs by scanning.
	before, _ := titles(t, src)
	req := titleBox
	req.DX = 0.1
	out, err := mustOpen(t, src).MovePiece(req)
	if err != nil {
		t.Fatal(err)
	}
	after, _ := titles(t, out)
	if len(after) != 2 || !within(after[1][0]-before[0][0], 0.1*612) {
		t.Fatalf("title %v, after %v", before, after)
	}
}

// Rotated pages move by what is seen on the screen.
func TestViewMatrixInverts(t *testing.T) {
	for _, rot := range []int{0, 90, 180, 270} {
		pg := page{box: [4]float64{10, 20, 310, 420}, rotate: rot}
		base, w, h := pg.view()
		to := base.invert()
		for _, c := range [][2]float64{{10, 20}, {310, 420}, {100, 300}} {
			u, v := base.apply(c[0], c[1])
			if u < -0.001 || v < -0.001 || u > w+0.001 || v > h+0.001 {
				t.Errorf("rotate %d: %v lands outside the page at %v, %v", rot, c, u, v)
			}
			x, y := to.apply(u, v)
			if !within(x, c[0]) || !within(y, c[1]) {
				t.Errorf("rotate %d: %v came back as %v, %v", rot, c, x, y)
			}
		}
	}
}

package pdf

import (
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"
	"unicode"

	"tinypdf/internal/document"
)

// maxImageBytes caps the images copied out of one PDF.
const maxImageBytes = 40 << 20

// item is a piece of text on a page, in page space (y grows downward). y is
// its baseline.
type item struct {
	x0, x1, y, size float64
	text            string
	bold, italic    bool
}

// line is the items that share a baseline, joined.
type line struct {
	y, x0, x1, size float64 // size is that of most of its text
	runs            []document.Run
	text            string
	bold            bool // all of it
}

// pageImage is an image placed on a page.
type pageImage struct {
	top  float64
	name string
	w, h float64
}

// element is a block with the place it has on its page, for reading order.
type element struct {
	top   float64
	block document.Block
}

// Extract reads the text and the images of the PDF as a document that
// flows. A PDF only says where each piece of text goes, so the paragraphs
// are guessed from the lines: how far apart they are, how long, how big.
// Page layout (columns, tables) is flattened. The images are returned by the
// names the document uses.
func (d *Doc) Extract() (*document.Document, map[string][]byte, error) {
	type pageData struct {
		lines  []line
		placed []placement
		base   matrix
		w, h   float64
	}
	var pages []pageData
	weight := map[float64]int{} // font size -> characters set in it
	for i, pg := range d.pages() {
		r, _ := d.renderPage(pg, i, func(int) string { return "" })
		base, w, h := pg.view()
		items := textItems(r.shown, base)
		for _, it := range items {
			weight[math.Round(it.size*2)/2] += len([]rune(it.text))
		}
		pages = append(pages, pageData{groupLines(items), r.placed, base, w, h})
	}
	body, most := 11.0, 0
	for size, n := range weight {
		if n > most || (n == most && size < body) {
			body, most = size, n
		}
	}

	out := &document.Document{}
	images := map[string][]byte{}
	names := map[int]string{} // object number -> stored name, "" if it cannot be used
	total := 0
	imageName := func(num int) string {
		if name, ok := names[num]; ok {
			return name
		}
		names[num] = ""
		data, mime, err := d.Image(num)
		if err != nil || total+len(data) > maxImageBytes {
			return ""
		}
		ext := "png"
		if mime == "image/jpeg" {
			ext = "jpg"
		}
		name := fmt.Sprintf("%d.%s", num, ext)
		images[name], names[num] = data, name
		total += len(data)
		return name
	}

	for _, p := range pages {
		var els []element
		for _, para := range paragraphs(p.lines) {
			els = append(els, element{para[0].y - para[0].size, makeBlock(para, body)})
		}
		for _, im := range placedImages(p.placed, p.base, p.w, p.h, len(p.lines) > 0, imageName) {
			els = append(els, element{im.top, document.Block{Kind: document.Image, Image: im.name, Width: im.w, Height: im.h}})
		}
		sort.SliceStable(els, func(i, j int) bool { return els[i].top < els[j].top })
		for _, e := range els {
			out.Blocks = append(out.Blocks, e.block)
		}
	}
	if len(out.Blocks) == 0 {
		return nil, nil, document.ErrEmpty
	}
	// Keep only the images a block uses.
	used := map[string][]byte{}
	for _, b := range out.Blocks {
		if b.Kind == document.Image {
			used[b.Image] = images[b.Image]
		}
	}
	return out, used, nil
}

var ligatures = strings.NewReplacer("ﬀ", "ff", "ﬁ", "fi", "ﬂ", "fl", "ﬃ", "ffi", "ﬄ", "ffl", "­", "")

// flowText turns every kind of space into a plain one and drops control
// characters, which a document cannot hold.
func flowText(s string) string {
	s = ligatures.Replace(s)
	return strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r):
			return ' '
		case unicode.IsControl(r):
			return -1
		}
		return r
	}, s)
}

// textItems turns text runs into items on the page. Text that is not
// horizontal (watermarks, vertical labels) is left out, and so is text drawn
// twice in the same place (a faked bold, a copy under a patch).
func textItems(runs []*run, base matrix) []item {
	var items []item
	seen := map[string]bool{}
	for _, rn := range runs {
		text := flowText(rn.text)
		if strings.TrimSpace(text) == "" {
			continue
		}
		size := math.Hypot(rn.trm[2], rn.trm[3])
		x0, y0 := base.apply(rn.trm[4], rn.trm[5])
		ex, ey := rn.trm.apply(rn.adv, 0)
		x1, y1 := base.apply(ex, ey)
		if size < 0.5 || math.Abs(y1-y0) > 0.15*math.Abs(x1-x0) {
			continue
		}
		if x1 < x0 {
			x0, x1 = x1, x0
		}
		key := fmt.Sprintf("%s|%d|%d", text, int(x0/2), int(y0/2))
		if seen[key] {
			continue
		}
		seen[key] = true
		items = append(items, item{x0: x0, x1: x1, y: y0, size: size, text: text, bold: rn.font.bold, italic: rn.font.italic})
	}
	return items
}

// groupItems puts together the items that share a baseline, top to bottom.
func groupItems(items []item) [][]item {
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].y != items[j].y {
			return items[i].y < items[j].y
		}
		return items[i].x0 < items[j].x0
	})
	var groups [][]item
	for _, it := range items {
		if n := len(groups); n > 0 {
			ref := groups[n-1][0]
			if math.Abs(it.y-ref.y) <= 0.6*math.Min(it.size, ref.size) {
				groups[n-1] = append(groups[n-1], it)
				continue
			}
		}
		groups = append(groups, []item{it})
	}
	return groups
}

// groupLines is the lines of a page, top to bottom.
func groupLines(items []item) []line {
	groups := groupItems(items)
	lines := make([]line, 0, len(groups))
	for _, g := range groups {
		if ln := joinLine(g); ln.text != "" {
			lines = append(lines, ln)
		}
	}
	return lines
}

// joinLine writes the items of a line left to right: a space where there is
// a gap, a tab where the gap is wide (a column, a table cell).
func joinLine(g []item) line {
	sort.SliceStable(g, func(i, j int) bool { return g[i].x0 < g[j].x0 })
	ln := line{x0: g[0].x0, x1: g[0].x1}
	widest := 0
	for i, it := range g {
		if n := len([]rune(it.text)); n > widest {
			widest, ln.size, ln.y = n, it.size, it.y
		}
		ln.x1 = math.Max(ln.x1, it.x1)
		text := it.text
		if i > 0 {
			prev := g[i-1]
			gap := it.x0 - prev.x1
			switch {
			case gap > 3*it.size:
				ln.runs = addText(ln.runs, "\t", prev.bold, prev.italic)
			case gap > 0.12*it.size && !strings.HasSuffix(prev.text, " ") && !strings.HasPrefix(text, " "):
				ln.runs = addText(ln.runs, " ", prev.bold, prev.italic)
			}
		}
		ln.runs = addText(ln.runs, text, it.bold, it.italic)
	}
	// No spaces at the ends of the line.
	if len(ln.runs) > 0 {
		ln.runs[0].Text = strings.TrimLeft(ln.runs[0].Text, " ")
		last := &ln.runs[len(ln.runs)-1]
		last.Text = strings.TrimRight(last.Text, " \t")
	}
	ln.runs = dropEmpty(ln.runs)
	ln.bold = len(ln.runs) > 0
	for _, r := range ln.runs {
		ln.text += r.Text
		if !r.Bold && strings.TrimSpace(r.Text) != "" {
			ln.bold = false
		}
	}
	return ln
}

// addText appends text to runs, extending the last run when it has the same style.
func addText(runs []document.Run, text string, bold, italic bool) []document.Run {
	if n := len(runs); n > 0 && runs[n-1].Bold == bold && runs[n-1].Italic == italic {
		runs[n-1].Text += text
		return runs
	}
	return append(runs, document.Run{Text: text, Bold: bold, Italic: italic})
}

func dropEmpty(runs []document.Run) []document.Run {
	out := runs[:0]
	for _, r := range runs {
		if r.Text != "" {
			out = append(out, r)
		}
	}
	return out
}

// listItem matches the start of a bullet or a numbered item.
var listItem = regexp.MustCompile(`^(?:[•◦▪▫‣∙●○■□–—*-]\s|\(?\d{1,3}[.)]\s|[a-z]\)\s)`)

// paragraphs groups the lines of a page into paragraphs.
func paragraphs(lines []line) [][]line {
	left, right := margins(lines)
	var out [][]line
	for _, ln := range lines {
		if n := len(out); n > 0 && continues(out[n-1], ln, left, right) {
			out[n-1] = append(out[n-1], ln)
		} else {
			out = append(out, []line{ln})
		}
	}
	return out
}

// margins estimates where the text block starts and ends, from the longer
// lines, ignoring a few that stick out.
func margins(lines []line) (left, right float64) {
	var xs0, xs1 []float64
	for _, ln := range lines {
		if len([]rune(ln.text)) >= 20 {
			xs0, xs1 = append(xs0, ln.x0), append(xs1, ln.x1)
		}
	}
	if len(xs0) == 0 {
		for _, ln := range lines {
			xs0, xs1 = append(xs0, ln.x0), append(xs1, ln.x1)
		}
	}
	if len(xs0) == 0 {
		return 0, 0
	}
	sort.Float64s(xs0)
	sort.Float64s(xs1)
	return xs0[len(xs0)/10], xs1[len(xs1)*8/10]
}

// continues reports whether ln is the next line of the paragraph p.
func continues(p []line, ln line, left, right float64) bool {
	prev, first := p[len(p)-1], p[0]
	size := math.Max(prev.size, ln.size)
	switch {
	case ln.y-prev.y > 1.5*size: // a blank line between them
		return false
	case math.Abs(prev.size-ln.size) > 0.1*size+0.3: // another size
		return false
	case listItem.MatchString(ln.text): // a new bullet
		return false
	case prev.x1 < right-0.2*(right-left): // the last one ended early
		return false
	case !listItem.MatchString(first.text) && ln.x0 > prev.x0+0.8*size: // an indented first line
		return false
	}
	return true
}

// makeBlock turns the lines of a paragraph into a block. Large text of a
// few lines is a heading.
func makeBlock(p []line, body float64) document.Block {
	size, allBold := 0.0, true
	var runs []document.Run
	for i, ln := range p {
		size = math.Max(size, ln.size)
		allBold = allBold && ln.bold
		if i > 0 {
			// "inter-" "national" is one word; otherwise a line break is a space.
			if prev := p[i-1].text; !(strings.HasSuffix(prev, "-") && len(prev) > 1 && startsLower(ln.text)) {
				runs = addText(runs, " ", ln.runs[0].Bold, ln.runs[0].Italic)
			}
		}
		for _, r := range ln.runs {
			runs = addText(runs, r.Text, r.Bold, r.Italic)
		}
	}
	kind := document.Paragraph
	switch n := len(p); {
	case size >= 1.6*body && n <= 3:
		kind = document.Heading1
	case size >= 1.3*body && n <= 3:
		kind = document.Heading2
	case size >= 1.12*body && allBold && n <= 2:
		kind = document.Heading3
	}
	if kind != document.Paragraph {
		for i := range runs {
			runs[i].Bold = false // headings are bold already
		}
		merged := runs[:0]
		for _, r := range runs {
			merged = addText(merged, r.Text, r.Bold, r.Italic)
		}
		runs = merged
	}
	return document.Block{Kind: kind, Runs: runs}
}

func startsLower(s string) bool {
	for _, r := range s {
		return unicode.IsLower(r)
	}
	return false
}

// placedImages lists the images worth keeping on a page: not specks and
// rules, and not a picture of the whole page behind text (a scan with a
// text layer), which would only repeat the text.
func placedImages(placed []placement, base matrix, pw, ph float64, hasText bool, name func(int) string) []pageImage {
	var out []pageImage
	type spot struct {
		num  int
		x, y int
	}
	seen := map[spot]bool{}
	for _, pl := range placed {
		m := pl.ctm.mul(base)
		minX, minY, maxX, maxY := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
		for _, c := range [][2]float64{{0, 0}, {1, 0}, {0, 1}, {1, 1}} {
			x, y := m.apply(c[0], c[1])
			minX, maxX = math.Min(minX, x), math.Max(maxX, x)
			minY, maxY = math.Min(minY, y), math.Max(maxY, y)
		}
		w, h := maxX-minX, maxY-minY
		switch {
		case w < 8 || h < 8:
			continue
		case hasText && w*h >= 0.85*pw*ph:
			continue
		}
		key := spot{pl.num, int(minX / 2), int(minY / 2)}
		if seen[key] {
			continue
		}
		seen[key] = true
		if n := name(pl.num); n != "" {
			out = append(out, pageImage{top: minY, name: n, w: w, h: h})
		}
	}
	return out
}

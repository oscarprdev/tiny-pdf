package pdf

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"
)

// A text layer is the text of a scanned page as OCR read it: a one page PDF of
// invisible text, the size of a picture of the page. Drawn over the page it came
// from, it makes the words of the picture selectable and searchable, and leaves
// what the page shows as it was.

// The names a page draws what it had, and its new text, under.
const (
	ocrPage = Name("TinyOcrPage")
	ocrText = Name("TinyOcrText")
)

// PagesWithoutText lists, from 0, the pages that write no text of their own, as a
// scanned page does. Text only in an annotation, a filled field or a stamp, does
// not count, nor does a watermark of this app: the page under it may well be a
// scan. A page that shows no text and can't be read whole is not one of them:
// those are listed as unread.
//
// When most isn't 0 it stops as soon as more pages than that are without text.
// Pages that take too much to look through are ErrTooMuchToMark.
func (d *Doc) PagesWithoutText(ctx context.Context, most int) (without, unread []int, err error) {
	type answer struct{ text, whole bool }
	known := map[Ref]answer{} // a page listed again writes what it did
	rd := d.reader(ctx)
	for i, pg := range d.pages() {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		a, ok := known[pg.ref]
		if !ok {
			content, whole := rd.page(pg)
			r := rd.render(pg, i, content)
			if rd.err != nil {
				return nil, nil, rd.err
			}
			a = answer{r.writesText(), whole && !r.unread}
			if pg.ref.Num != 0 {
				known[pg.ref] = a
			}
		}
		switch {
		case a.text:
		case !a.whole:
			unread = append(unread, i)
		default:
			if without = append(without, i); most > 0 && len(without) > most {
				return without, unread, nil
			}
		}
	}
	return without, unread, nil
}

// render draws the content of a page, without its annotations.
func (rd *reader) render(pg page, index int, content []byte) *renderer {
	r := &renderer{d: rd.d, prefix: fmt.Sprintf("p%d", index), fonts: rd.fonts, read: rd.stream}
	gs := &gstate{ctm: identity, fill: "#000", stroke: "#000", fillA: 1, strokeA: 1, lw: 1, th: 1}
	r.exec(parseContent(content), pg.resources, gs, true)
	return r
}

func (r *renderer) writesText() bool {
	for _, rn := range r.shown {
		if strings.TrimSpace(rn.text) != "" && !strings.HasPrefix(string(rn.fontName), string(markFont)) {
			return true
		}
	}
	return false
}

// ShownSize is the width and height of the i-th page, from 0, as it is shown:
// cropped and turned, in points. A page that isn't there has none.
func (d *Doc) ShownSize(i int) (w, h float64) {
	pages := d.pages()
	if i < 0 || i >= len(pages) {
		return 0, 0
	}
	_, w, h = d.shown(pages[i])
	return w, h
}

// shown is the view of the part of a page a picture of it shows. It is the view
// of the app, but for a crop box that reaches past the media box.
func (d *Doc) shown(pg page) (base matrix, w, h float64) {
	_, pg.box = d.visible(pg)
	return pg.view()
}

// blankPage is a PDF of one empty page.
const blankPage = "%PDF-1.7\n1 0 obj\n<< /Type /Catalog /Pages 2 0 R >>\nendobj\n" +
	"2 0 obj\n<< /Type /Pages /Kids [3 0 R] /Count 1 >>\nendobj\n" +
	"3 0 obj\n<< /Type /Page /Parent 2 0 R /MediaBox [0 0 1 1] >>\nendobj\n"

// CanAddTextLayers tells, before the text of pages is read, whether it can be
// laid over them, with the error AddTextLayers would give. It lays empty layers
// over them, so only the size of the text itself is left to find out.
func (d *Doc) CanAddTextLayers(ctx context.Context, pages []int, limit int) error {
	blank, err := Open([]byte(blankPage))
	if err != nil {
		return err
	}
	layers := map[int]*Doc{}
	for _, i := range pages {
		layers[i] = blank
	}
	_, err = d.AddTextLayers(ctx, layers, limit)
	return err
}

// AddTextLayers returns a new PDF in which each page listed in layers, from 0,
// has the text of its layer drawn over it, of at most limit bytes. The first
// page of a layer is stretched over the page as it is shown. The document is
// only read.
func (d *Doc) AddTextLayers(ctx context.Context, layers map[int]*Doc, limit int) ([]byte, error) {
	taken, err := d.referenced(ctx)
	if err != nil {
		return nil, err
	}
	// What keeps a page as it was, whatever it left open, is what a watermark
	// does: its content is moved into a form, and drawn from there.
	m := &watermarker{d: d, u: d.newUpdate(), limit: limit, taken: taken,
		forms: map[[sha256.Size]byte]markedForm{}, resources: map[uintptr]Ref{}}
	m.u.next = 1
	for n := range d.xref {
		m.u.next = max(m.u.next, n+1)
	}
	for n := range taken { // what is referred to and not there stays so
		m.u.next = max(m.u.next, n+1)
	}

	done := map[Ref]bool{}
	for i, pg := range d.pages() {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		layer := layers[i]
		if layer == nil || done[pg.ref] {
			continue
		}
		if pg.ref.Num == 0 {
			return nil, ErrUnmarkable
		}
		done[pg.ref] = true
		if err := m.addText(pg, layer); err != nil {
			return nil, err
		}
	}
	if m.u.next > maxObjectNum {
		return nil, ErrUnmarkable
	}
	return d.rewrite(m.u.objs, limit)
}

func (m *watermarker) addText(pg page, layer *Doc) error {
	pages := layer.pages()
	if len(pages) == 0 {
		return errors.New("pdf: the text layer has no page")
	}
	from := pages[0]
	x0, y0, x1, y1 := from.box[0], from.box[1], from.box[2], from.box[3]
	if x1 <= x0 || y1 <= y0 {
		return errors.New("pdf: the text layer has an empty page")
	}
	media, _ := m.d.visible(pg)
	old, err := m.wrap(pg, media)
	if err != nil {
		return err
	}

	// The layer's page, onto the page as shown (y down there), and from there to
	// page space.
	base, w, h := m.d.shown(pg)
	onto := matrix{1, 0, 0, 1, -x0, -y0}.mul(matrix{w / (x1 - x0), 0, 0, -h / (y1 - y0), 0, h}).mul(base.invert())
	place := make(Array, len(onto))
	for i, v := range onto {
		place[i] = v
	}
	c := &copier{u: m.u, src: layer, refs: map[int]Ref{}, limit: m.limit}
	resources := c.value(from.resources)
	c.run()
	if c.over() {
		return ErrMarkedTooLarge
	}
	text := flateStream(layer.content(from))
	text.Dict["Type"], text.Dict["Subtype"] = Name("XObject"), Name("Form")
	text.Dict["BBox"], text.Dict["Matrix"] = Array{x0, y0, x1, y1}, place
	text.Dict["Resources"] = resources

	xobjects := Dict{ocrText: m.add(text)}
	draw := ""
	if old.ref.Num != 0 {
		xobjects[ocrPage] = old.ref
		draw = fmt.Sprintf("q /%s Do Q\n%s", ocrPage, strings.Repeat("EMC\n", old.open))
	}
	draw += fmt.Sprintf("q /%s Do Q\n", ocrText)

	pd := m.u.edit(widget{pg.ref, pg.dict, true})
	pd["Contents"] = m.add(flateStream([]byte(draw)))
	pd["Resources"] = Dict{"XObject": xobjects}
	// The tags belong to the form now, and a thumbnail may be of the picture alone.
	for _, k := range []Name{"Thumb", "PieceInfo", "StructParents"} {
		delete(pd, k)
	}
	return nil
}

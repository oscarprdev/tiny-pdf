package pdf

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math"
	"reflect"
	"slices"
	"strconv"
	"strings"
)

// A watermark is one line of gray text, or one picture, drawn over every page.
//
// What a page drew before is moved as it is into a form XObject, which has its
// own resources and its own graphics state, so nothing it sets, leaves open or
// names reaches what is drawn after it. The page then draws the form and the
// mark. A page marked before keeps its form and its marks and draws one more, so
// that marking again doesn't bury what was there. The result is a new file
// holding only what is still in use, never an update appended to the original,
// which cutting off would bring back.

// Pictures a stamp may be made of. Their size is read before they are decoded.
const (
	MaxStampSide   = 4096
	MaxStampPixels = 4 << 20
)

var (
	ErrPictureKind   = errors.New("pdf: the picture is not a PNG or a JPEG")
	ErrPictureSize   = errors.New("pdf: the picture is too large")
	ErrPictureBroken = errors.New("pdf: the picture is damaged")
	ErrPictureScans  = errors.New("pdf: the picture has too many scans")

	// ErrUnmarkable is returned when a page can't be taken as a whole, or when
	// part of the document can't be read and would be lost.
	ErrUnmarkable = errors.New("pdf: the pages cannot be watermarked")
	// ErrTooMuchToMark is returned when the pages draw too much to go through.
	ErrTooMuchToMark = errors.New("pdf: the pages have too much to watermark")
	// ErrMarkedTooLarge is returned when the result would pass its limit.
	ErrMarkedTooLarge = errors.New("pdf: the watermarked document would be too large")
)

// UnwritableError names a character the font of a text stamp doesn't have.
type UnwritableError struct{ Rune rune }

func (e *UnwritableError) Error() string {
	return fmt.Sprintf("pdf: the font cannot write %q", e.Rune)
}

// Stamp is what a watermark shows: a line of text or a picture.
type Stamp struct {
	text    []byte // in WinAnsiEncoding
	picture *picture
}

// picture is the samples of an image as a PDF holds them, rows from the top.
type picture struct {
	w, h  int
	gray  bool
	color []byte // one byte a pixel when gray, else three
	alpha []byte // nil when nothing is see-through
}

// Placement says where and how a stamp is drawn, on the page as it is shown.
type Placement struct {
	Across, Down int     // the anchor: -1, 0 or 1 for left, middle, right and top, middle, bottom
	Size         float64 // width of the stamp before it is turned, as a part of the width of the page
	Opacity      float64 // from 0 to 1
	Rotation     float64 // degrees, counterclockwise
}

// TextStamp is a line of text in Helvetica. Characters it has no sign for are
// refused, never replaced.
func TextStamp(text string) (Stamp, error) {
	if text == "" {
		return Stamp{}, errors.New("pdf: there is no text to stamp")
	}
	for _, r := range text {
		if _, high := winAnsi[r]; !high && !(r >= 0x20 && r < 0x7f || r >= 0xa0 && r <= 0xff) {
			return Stamp{}, &UnwritableError{r}
		}
	}
	return Stamp{text: toWinAnsi(text)}, nil
}

// ImageStamp is a PNG or JPEG picture, told apart by its content. It is decoded
// here, so only its pixels reach the PDF.
func ImageStamp(data []byte) (Stamp, error) {
	var header func() (image.Config, error)
	var decode func() (image.Image, error)
	orientation := 1
	switch {
	case bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")):
		header = func() (image.Config, error) { return png.DecodeConfig(bytes.NewReader(data)) }
		decode = func() (image.Image, error) { return png.Decode(bytes.NewReader(data)) }
	case bytes.HasPrefix(data, []byte("\xff\xd8\xff")):
		// A scan takes a few bytes and goes over the whole picture, and the
		// decoder can't be stopped. No marker is inside what a scan holds.
		if bytes.Count(data, []byte{0xff, 0xda}) > maxJPEGScans {
			return Stamp{}, ErrPictureScans
		}
		header = func() (image.Config, error) { return jpeg.DecodeConfig(bytes.NewReader(data)) }
		decode = func() (image.Image, error) { return jpeg.Decode(bytes.NewReader(data)) }
		orientation = exifOrientation(data)
	default:
		return Stamp{}, ErrPictureKind
	}
	fits := func(w, h int) bool {
		return w > 0 && h > 0 && w <= MaxStampSide && h <= MaxStampSide && w*h <= MaxStampPixels
	}
	config, err := header()
	switch {
	case err != nil && strings.Contains(err.Error(), "dimension overflow"):
		return Stamp{}, ErrPictureSize
	case err != nil:
		return Stamp{}, ErrPictureBroken
	case !fits(config.Width, config.Height):
		return Stamp{}, ErrPictureSize
	}
	img, err := decode()
	if err != nil || !fits(img.Bounds().Dx(), img.Bounds().Dy()) {
		return Stamp{}, ErrPictureBroken
	}
	return Stamp{picture: stampPixels(img, orientation)}, nil
}

// stampPixels reads an image into samples, turned as its EXIF orientation says.
func stampPixels(img image.Image, orientation int) *picture {
	b := img.Bounds()
	sw, sh := b.Dx(), b.Dy()
	p := &picture{w: sw, h: sh}
	if orientation >= 5 {
		p.w, p.h = sh, sw
	}
	switch img.(type) {
	case *image.Gray, *image.Gray16:
		p.gray = true
	}
	channels := 3
	if p.gray {
		channels = 1
	}
	p.color = make([]byte, 0, p.w*p.h*channels)
	alpha, clear := make([]byte, 0, p.w*p.h), false
	for y := range p.h {
		for x := range p.w {
			sx, sy := x, y // where this pixel is in the image as it is stored
			switch orientation {
			case 2:
				sx = sw - 1 - x
			case 3:
				sx, sy = sw-1-x, sh-1-y
			case 4:
				sy = sh - 1 - y
			case 5:
				sx, sy = y, x
			case 6:
				sx, sy = y, sh-1-x
			case 7:
				sx, sy = sw-1-y, sh-1-x
			case 8:
				sx, sy = sw-1-y, x
			}
			c := color.NRGBAModel.Convert(img.At(b.Min.X+sx, b.Min.Y+sy)).(color.NRGBA)
			if p.color = append(p.color, c.R); !p.gray {
				p.color = append(p.color, c.G, c.B)
			}
			alpha = append(alpha, c.A)
			clear = clear || c.A != 0xff
		}
	}
	if clear {
		p.alpha = alpha
	}
	return p
}

// exifOrientation is how a JPEG says it has to be turned, from 1 to 8, and 1
// when it says nothing that can be read.
func exifOrientation(data []byte) int {
	// The segments before the picture itself.
	for i := 2; i+4 <= len(data) && data[i] == 0xff; {
		marker := data[i+1]
		if marker == 0xff { // padding
			i++
			continue
		}
		n := int(data[i+2])<<8 | int(data[i+3])
		if marker == 0xda || n < 2 || i+2+n > len(data) {
			break
		}
		if body := data[i+4 : i+2+n]; marker == 0xe1 && bytes.HasPrefix(body, []byte("Exif\x00\x00")) {
			return tiffOrientation(body[6:])
		}
		i += 2 + n
	}
	return 1
}

func tiffOrientation(t []byte) int {
	if len(t) < 8 {
		return 1
	}
	var u16 func([]byte) int
	switch string(t[:2]) {
	case "II":
		u16 = func(b []byte) int { return int(b[0]) | int(b[1])<<8 }
	case "MM":
		u16 = func(b []byte) int { return int(b[0])<<8 | int(b[1]) }
	default:
		return 1
	}
	u32 := func(b []byte) int {
		if string(t[:2]) == "II" {
			return u16(b) | u16(b[2:])<<16
		}
		return u16(b)<<16 | u16(b[2:])
	}
	at := u32(t[4:])
	if at < 8 || at > len(t)-2 {
		return 1
	}
	entries := u16(t[at:])
	for i := range entries {
		e := at + 2 + 12*i
		if e+12 > len(t) {
			break
		}
		if u16(t[e:]) == 0x0112 && u16(t[e+2:]) == 3 {
			if v := u16(t[e+8:]); v >= 1 && v <= 8 {
				return v
			}
			break
		}
	}
	return 1
}

// Helvetica advance widths for the codes 0x80-0xFF of WinAnsiEncoding (from the
// Adobe AFM). helvWidths has those of ASCII.
var helvHighWidths = [128]float64{
	556, 0, 222, 556, 333, 1000, 556, 556, 333, 1000, 667, 333, 1000, 0, 611, 0,
	0, 222, 222, 333, 333, 350, 556, 1000, 333, 1000, 500, 333, 944, 0, 500, 667,
	278, 333, 556, 556, 556, 556, 260, 556, 333, 737, 370, 556, 584, 333, 737, 333,
	400, 584, 333, 333, 333, 556, 537, 278, 333, 333, 365, 556, 834, 834, 834, 611,
	667, 667, 667, 667, 667, 667, 1000, 722, 667, 667, 667, 667, 278, 278, 278, 278,
	722, 722, 778, 778, 778, 778, 778, 584, 778, 722, 722, 722, 722, 667, 667, 611,
	556, 556, 556, 556, 556, 556, 889, 500, 556, 556, 556, 556, 278, 278, 278, 278,
	556, 556, 556, 556, 556, 556, 556, 584, 611, 556, 556, 556, 556, 500, 556, 500,
}

// helveticaWidth is how wide WinAnsi text is in Helvetica, in em.
func helveticaWidth(text []byte) float64 {
	w := 0.0
	for _, c := range text {
		switch {
		case c >= 0x80:
			w += helvHighWidths[c-0x80]
		case c >= 0x20 && c < 0x7f:
			w += helvWidths[c-0x20]
		}
	}
	return w / 1000
}

// How far the signs of Helvetica reach above and below the line they stand on,
// in em. The middle of the two is the middle of the capitals.
const (
	helvAscent  = 0.931
	helvDescent = 0.225
)

const (
	stampGray   = 128.0 / 255 // #808080, the gray the page draws its pictures of text in
	stampMargin = 0.04        // of the shorter side of the page

	// What may be inflated to look through the pages, all together.
	maxMarkedContent = 512 << 20
	maxOpenMarks     = 1024     // marked-content sequences a page may leave open
	maxJPEGScans     = 100      // far more than a progressive picture has
	maxPageStreams   = 8192     // content streams one page may list
	maxMarkedTail    = 64 << 10 // bytes of marks a page is read back with
)

// Names the pages refer to the mark by, numbered for the marks after the first.
// The pages get new resources holding only these, so they can't meet the names
// of the document.
const (
	markPage  = Name("TinyWmPage")
	markImage = Name("TinyWmImage")
	markFont  = Name("TinyWmFont")
	markState = Name("TinyWmGS")
)

// visible is the media box of a page and the part of it that is shown: its crop
// box, within the media box. A box that says nothing usable is left out.
func (d *Doc) visible(pg page) (media, seen [4]float64) {
	box := func(k Name) ([4]float64, bool) {
		a := d.array(pg.inh[k])
		if len(a) != 4 {
			return [4]float64{}, false
		}
		x0, y0, x1, y1 := d.num(a[0]), d.num(a[1]), d.num(a[2]), d.num(a[3])
		b := [4]float64{min(x0, x1), min(y0, y1), max(x0, x1), max(y0, y1)}
		for _, v := range b {
			if math.IsNaN(v) || math.Abs(v) > 1e7 {
				return b, false
			}
		}
		return b, b[2]-b[0] > 0 && b[3]-b[1] > 0
	}
	media, ok := box("MediaBox")
	if !ok {
		media = [4]float64{0, 0, 612, 792}
	}
	seen = media
	if crop, ok := box("CropBox"); ok {
		both := [4]float64{max(media[0], crop[0]), max(media[1], crop[1]), min(media[2], crop[2]), min(media[3], crop[3])}
		if both[2] > both[0] && both[3] > both[1] {
			seen = both
		}
	}
	return media, seen
}

// place puts a mark of p.Size whose height is aspect times its width on a page
// that shows box turned by rotate. m takes the mark, centered on 0, 0 and w by
// h, to page space. A mark that would not fit once turned is made smaller.
func place(box [4]float64, rotate int, aspect float64, p Placement) (m matrix, w, h float64) {
	x0, y0, x1, y1 := box[0], box[1], box[2], box[3]
	// The page as shown, y up, and the way back from there to page space.
	pw, ph := x1-x0, y1-y0
	back := matrix{1, 0, 0, 1, x0, y0}
	switch rotate {
	case 90:
		pw, ph, back = ph, pw, matrix{0, 1, -1, 0, x1, y0}
	case 180:
		back = matrix{-1, 0, 0, -1, x1, y1}
	case 270:
		pw, ph, back = ph, pw, matrix{0, -1, 1, 0, x0, y1}
	}

	sin, cos := math.Sincos(p.Rotation * math.Pi / 180)
	w = p.Size * pw
	h = w * aspect
	bw, bh := w*math.Abs(cos)+h*math.Abs(sin), w*math.Abs(sin)+h*math.Abs(cos)
	margin := stampMargin * min(pw, ph)
	if scale := min(1, (pw-2*margin)/bw, (ph-2*margin)/bh); scale < 1 {
		w, h, bw, bh = w*scale, h*scale, bw*scale, bh*scale
	}
	// Where the middle of the mark goes.
	cx := pw/2 + float64(p.Across)*(pw/2-margin-bw/2)
	cy := ph/2 - float64(p.Down)*(ph/2-margin-bh/2)
	turn := matrix{cos, sin, -sin, cos, cx, cy}
	return turn.mul(back), w, h
}

// watermarker builds the watermarked copy of one document.
type watermarker struct {
	d     *Doc
	u     *update
	stamp Stamp
	p     Placement
	limit int

	image     Ref
	font      Ref
	state     Ref
	taken     map[int]bool // numbers the document refers to, defined or not
	forms     map[[sha256.Size]byte]markedForm
	opens     map[Ref]int               // marked content left open by forms of pages marked before
	resources map[uintptr]Ref           // resources written in the page tree, given a number
	tails     map[[sha256.Size]byte]Ref // what pages draw themselves, shared when the same
	copied    int                       // bytes of page content held by the forms
	inflated  int                       // bytes inflated so far
}

type markedForm struct {
	ref  Ref // zero when the page draws nothing
	open int // marked-content sequences it leaves open
}

// Watermark returns a new PDF with the stamp on every page, of at most limit
// bytes. The document is only read.
func (d *Doc) Watermark(ctx context.Context, stamp Stamp, p Placement, limit int) ([]byte, error) {
	taken, err := d.referenced(ctx)
	if err != nil {
		return nil, err
	}
	m := &watermarker{d: d, u: d.newUpdate(), stamp: stamp, p: p, limit: limit, taken: taken,
		forms: map[[sha256.Size]byte]markedForm{}, opens: map[Ref]int{},
		resources: map[uintptr]Ref{}, tails: map[[sha256.Size]byte]Ref{}}
	// New objects go right after the ones there are, whatever /Size claims.
	m.u.next = 1
	for n := range d.xref {
		m.u.next = max(m.u.next, n+1)
	}
	m.addShared()

	done := map[Ref]bool{}
	for _, pg := range d.pages() {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if pg.ref.Num == 0 {
			return nil, ErrUnmarkable
		}
		if done[pg.ref] {
			continue
		}
		done[pg.ref] = true
		if err := m.page(pg); err != nil {
			return nil, err
		}
	}
	if m.u.next > maxObjectNum || m.u.inUse != nil {
		return nil, ErrUnmarkable
	}
	m.dropXFA()
	return d.rewrite(m.u.objs, limit)
}

// referenced lists every number the document refers to. An object the file
// lists and can't give would be missing from a new file, so a document that has
// one in use is refused. Its information dictionary is no part of any page, and
// neither is what page() drops.
func (d *Doc) referenced(ctx context.Context) (map[int]bool, error) {
	pages := map[int]Object{}
	for _, pg := range d.pages() {
		dict := pg.dict.clone()
		delete(dict, "Thumb")
		delete(dict, "PieceInfo")
		pages[pg.ref.Num] = dict
	}
	seen := d.reachableWith(pages)
	info, _ := d.trailer["Info"].(Ref)
	for n := range seen {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if n != info.Num && d.unreadable(n) {
			return nil, ErrUnmarkable
		}
	}
	return seen, nil
}

// unreadable tells whether the file lists an object as num and can't give it.
// One that is free, not listed or null is not there to be read.
func (d *Doc) unreadable(num int) bool {
	if d.object(num) != nil {
		return false
	}
	switch e := d.xref[num]; e.typ {
	case 1:
		if e.off == 0 { // written by some for an object they never made
			return false
		}
		n, _, o, err := d.parseIndirect(e.off)
		return err != nil || n != num || o != nil
	case 2:
		s := d.loadObjStm(e.stm)
		if s == nil {
			return true
		}
		i := slices.Index(s.nums, num)
		if i < 0 {
			return true
		}
		o, err := (&parser{b: s.data, pos: s.offs[i]}).parse()
		return err != nil || o != nil
	}
	return false
}

// add puts a new object in the file under a number nothing in the document
// refers to, so that a reference to nothing stays one.
func (m *watermarker) add(o Object) Ref {
	for m.taken[m.u.next] {
		m.u.next++
	}
	return m.u.add(o)
}

// addShared puts in the file what every page's mark shares.
func (m *watermarker) addShared() {
	alpha := tjNum(m.p.Opacity)
	m.state = m.add(Dict{"Type": Name("ExtGState"), "ca": alpha, "CA": alpha,
		"BM": Name("Normal"), "SMask": Name("None"), "AIS": false})
	pic := m.stamp.picture
	if pic == nil {
		m.font = m.add(Dict{"Type": Name("Font"), "Subtype": Name("Type1"), "BaseFont": Name("Helvetica"), "Encoding": Name("WinAnsiEncoding")})
		return
	}
	object := func(space Name, samples []byte) *Stream {
		s := flateStream(samples)
		s.Dict["Type"], s.Dict["Subtype"] = Name("XObject"), Name("Image")
		s.Dict["Width"], s.Dict["Height"] = pic.w, pic.h
		s.Dict["ColorSpace"], s.Dict["BitsPerComponent"] = space, 8
		return s
	}
	space := Name("DeviceRGB")
	if pic.gray {
		space = "DeviceGray"
	}
	img := object(space, pic.color)
	if pic.alpha != nil {
		img.Dict["SMask"] = m.add(object("DeviceGray", pic.alpha))
	}
	m.image = m.add(img)
}

func (m *watermarker) page(pg page) error {
	d := m.d
	media, seen := d.visible(pg)
	drawn, res, err := m.earlier(pg)
	if err != nil {
		return err
	}
	var draw bytes.Buffer
	draw.Write(drawn)
	if drawn == nil {
		form, err := m.wrap(pg, media)
		if err != nil {
			return err
		}
		res = Dict{}
		if form.ref.Num != 0 {
			res["XObject"] = Dict{markPage: form.ref}
			fmt.Fprintf(&draw, "q /%s Do Q\n", markPage)
			draw.WriteString(strings.Repeat("EMC\n", form.open))
		}
	}
	pd := m.u.edit(widget{pg.ref, pg.dict, true})

	// The names of this mark: the first ones no earlier mark has.
	states, xobjects, fonts := subDict(res, "ExtGState"), subDict(res, "XObject"), subDict(res, "Font")
	state, img, font := markState, markImage, markFont
	for n := 2; states[state] != nil || xobjects[img] != nil || fonts[font] != nil; n++ {
		number := Name(strconv.Itoa(n))
		state, img, font = markState+number, markImage+number, markFont+number
	}
	states[state] = m.state
	res["ExtGState"] = states

	rotate := pg.rotate
	if pic := m.stamp.picture; pic != nil {
		at, w, h := place(seen, rotate, float64(pic.h)/float64(pic.w), m.p)
		unit := matrix{w, 0, 0, h, -w / 2, -h / 2}.mul(at)
		xobjects[img] = m.image
		fmt.Fprintf(&draw, "q /%s gs %s cm /%s Do Q\n", state, unit, img)
	} else {
		width := helveticaWidth(m.stamp.text)
		at, w, h := place(seen, rotate, (helvAscent+helvDescent)/width, m.p)
		fonts[font] = m.font
		res["Font"] = fonts
		// The text state is set in full, whatever a reader let through.
		fmt.Fprintf(&draw, "q /%s gs %s cm %s g BT /%s %s Tf 0 Tc 0 Tw 100 Tz 0 Ts 0 Tr %s %s Td ",
			state, at, fnum(stampGray), font, fnum(w/width), fnum(-w/2), fnum(-h/2+h*helvDescent/(helvAscent+helvDescent)))
		writeString(&draw, m.stamp.text)
		draw.WriteString(" Tj ET Q\n")
	}
	if len(xobjects) > 0 {
		res["XObject"] = xobjects
	}

	key := sha256.Sum256(draw.Bytes())
	tail, ok := m.tails[key]
	if !ok {
		tail = m.add(flateStream(draw.Bytes()))
		m.tails[key] = tail
	}
	pd["Contents"], pd["Resources"] = tail, res
	// Both may still show the page without its mark; the tags now belong to
	// the form.
	for _, k := range []Name{"Thumb", "PieceInfo", "StructParents"} {
		delete(pd, k)
	}
	return nil
}

// subDict is the dictionary res has under k, or a new one.
func subDict(res Dict, k Name) Dict {
	if d, ok := res[k].(Dict); ok {
		return d
	}
	return Dict{}
}

// wrap moves what a page draws into a form, shared with the pages that draw the
// same with the same resources.
func (m *watermarker) wrap(pg page, media [4]float64) (markedForm, error) {
	d := m.d
	items := d.array(pg.dict["Contents"])
	if items == nil {
		items = Array{pg.dict["Contents"]}
	}
	if len(items) > maxPageStreams {
		return markedForm{}, ErrTooMuchToMark
	}
	var refs []Ref
	var streams []*Stream
	for _, o := range items {
		switch s := d.Resolve(o).(type) {
		case *Stream:
			r, _ := o.(Ref)
			refs, streams = append(refs, r), append(streams, s)
		case nil: // undefined or null, which draws nothing
		case keyword:
			if s != "endobj" { // an empty object draws nothing either
				return markedForm{}, ErrUnmarkable
			}
		default:
			return markedForm{}, ErrUnmarkable
		}
	}
	if len(streams) == 0 {
		return markedForm{}, nil
	}

	var resources Object = Dict{}
	if r, ok := pg.inh["Resources"].(Ref); ok {
		resources = r
	} else if res, ok := pg.inh["Resources"].(Dict); ok {
		at := reflect.ValueOf(res).Pointer() // pages may share it from the tree
		ref, ok := m.resources[at]
		if !ok {
			ref = m.add(res)
			m.resources[at] = ref
		}
		resources = ref
	}
	// Large enough for any page, and the same for most, so they can share it.
	bbox := Array{tjNum(min(media[0], -32767)), tjNum(min(media[1], -32767)), tjNum(max(media[2], 32767)), tjNum(max(media[3], 32767))}
	tags, tagged := d.int(pg.dict["StructParents"])
	// Hashed, as many pages may share a long list of streams.
	key := sha256.Sum256(fmt.Append(nil, refs, resources, bbox, tags, tagged))
	if f, ok := m.forms[key]; ok {
		return f, nil
	}

	// One stream is taken as it is packed. More have to be joined, which takes
	// unpacking all of them.
	var content []byte // unpacked, when it can be
	var readErr error
	var parts [][]byte
	size := 0 // of this page
	for _, s := range streams {
		data, cost, err := d.decodeCost(s)
		size += cost
		if m.inflated += cost; m.inflated > maxMarkedContent || size > maxContent {
			return markedForm{}, ErrTooMuchToMark
		}
		if err != nil {
			readErr = err
			break
		}
		parts = append(parts, data)
	}
	if errors.Is(readErr, errTooBig) {
		return markedForm{}, ErrTooMuchToMark
	}
	var copied *Stream
	switch {
	case len(streams) == 1:
		copied = &Stream{Dict: Dict{}, Data: streams[0].Data}
		for _, k := range []Name{"Filter", "DecodeParms"} {
			if v, ok := streams[0].Dict[k]; ok {
				copied.Dict[k] = v
			}
		}
		if readErr == nil {
			content = parts[0]
		}
	case readErr != nil:
		return markedForm{}, ErrUnmarkable
	default:
		content = bytes.Join(parts, []byte("\n"))
		copied = flateStream(content)
	}
	if m.copied += len(copied.Data); m.copied > m.limit {
		return markedForm{}, ErrMarkedTooLarge
	}

	open := openMarks(content)
	if open > maxOpenMarks {
		return markedForm{}, ErrUnmarkable
	}
	copied.Dict["Type"], copied.Dict["Subtype"] = Name("XObject"), Name("Form")
	copied.Dict["BBox"], copied.Dict["Resources"] = bbox, resources
	if tagged {
		copied.Dict["StructParents"] = tags
	}
	f := markedForm{ref: m.add(copied), open: open}
	m.forms[key] = f
	return f, nil
}

// openMarks counts the marked-content sequences content leaves open. It only
// tells operators apart from what strings, comments and pictures hold, so it
// takes no memory.
func openMarks(content []byte) int {
	open := 0
	p := &parser{b: content}
	for p.pos < len(content) {
		switch c := content[p.pos]; {
		case c == '%':
			for p.pos < len(content) && content[p.pos] != '\n' && content[p.pos] != '\r' {
				p.pos++
			}
		case c == '(':
			for depth := 0; p.pos < len(content); p.pos++ {
				switch content[p.pos] {
				case '\\':
					p.pos++
				case '(':
					depth++
				case ')':
					depth--
				}
				if depth == 0 {
					break
				}
			}
			p.pos++
		case c == '<' && p.pos+1 < len(content) && content[p.pos+1] == '<':
			p.pos += 2
		case c == '<':
			for p.pos < len(content) && content[p.pos] != '>' {
				p.pos++
			}
		case c == '/': // a name, which may spell an operator
			p.pos++
			for p.pos < len(content) && !isWhite(content[p.pos]) && !isDelim(content[p.pos]) {
				p.pos++
			}
		case isWhite(c) || isDelim(c):
			p.pos++
		default:
			start := p.pos
			for p.pos < len(content) && !isWhite(content[p.pos]) && !isDelim(content[p.pos]) {
				p.pos++
			}
			switch string(content[start:p.pos]) {
			case "BDC", "BMC":
				open++
			case "EMC":
				open = max(0, open-1)
			case "BI":
				inlineImage(p, start)
			}
		}
	}
	return open
}

// dropXFA removes the form that viewers which know it show instead of the pages.
func (m *watermarker) dropXFA() {
	root, ok := m.d.trailer["Root"].(Ref)
	catalog := m.d.dict(root)
	if !ok || catalog == nil {
		return
	}
	if r, ok := catalog["AcroForm"].(Ref); ok && m.d.dict(r)["XFA"] != nil {
		delete(m.u.edit(widget{r, m.d.dict(r), true}), "XFA")
	}
	inline, _ := catalog["AcroForm"].(Dict)
	if inline["XFA"] == nil && catalog["NeedsRendering"] == nil {
		return
	}
	cat := m.u.edit(widget{root, catalog, true})
	delete(cat, "NeedsRendering")
	if inline["XFA"] != nil {
		form := inline.clone()
		delete(form, "XFA")
		cat["AcroForm"] = form
	}
}

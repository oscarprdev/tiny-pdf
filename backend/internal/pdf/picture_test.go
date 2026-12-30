package pdf

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math"
	"runtime"
	"strings"
	"testing"
)

func pngOf(img image.Image) []byte {
	var b bytes.Buffer
	png.Encode(&b, img)
	return b.Bytes()
}

func photoOf(img image.Image) []byte {
	var b bytes.Buffer
	jpeg.Encode(&b, img, nil)
	return b.Bytes()
}

// turned is a JPEG that says its camera was held that way.
func turned(data []byte, orientation uint16, order binary.AppendByteOrder) []byte {
	exif := []byte("II*\x00")
	if order == binary.AppendByteOrder(binary.BigEndian) {
		exif = []byte("MM\x00*")
	}
	exif = order.AppendUint32(exif, 8)
	exif = order.AppendUint16(exif, 2)
	for _, entry := range [][2]uint16{{0x010f, 9}, {0x0112, orientation}} {
		exif = order.AppendUint16(exif, entry[0])
		exif = order.AppendUint16(exif, 3)
		exif = order.AppendUint32(exif, 1)
		exif = order.AppendUint16(exif, entry[1])
		exif = order.AppendUint16(exif, 0)
	}
	segment := append([]byte("Exif\x00\x00"), exif...)
	out := append([]byte{}, data[:2]...)
	out = append(out, 0xff, 0xe1)
	out = binary.BigEndian.AppendUint16(out, uint16(len(segment)+2))
	return append(append(out, segment...), data[2:]...)
}

func fromPicture(t *testing.T, data []byte) *Doc {
	t.Helper()
	out, err := FromPicture(data)
	if err != nil {
		t.Fatal(err)
	}
	d, err := Open(out)
	if err != nil {
		t.Fatal(err)
	}
	if d.PageCount() != 1 {
		t.Fatalf("%d pages", d.PageCount())
	}
	return d
}

func TestAPNGBecomesAPageOfItsShape(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, 200, 100))
	for y := range 100 {
		for x := range 200 {
			src.Set(x, y, color.NRGBA{uint8(x), uint8(2 * y), 90, 255})
		}
	}
	src.Set(3, 70, color.NRGBA{255, 0, 0, 0}) // clear: the paper shows
	d := fromPicture(t, pngOf(src))
	pages, _ := d.Pages(func(int) string { return "PICTURE" })
	if pages[0].Width != 150 || pages[0].Height != 75 || !strings.Contains(pages[0].SVG, "PICTURE") {
		t.Errorf("page = %v x %v, %s", pages[0].Width, pages[0].Height, pages[0].SVG)
	}
	data, mime, err := d.Image(5)
	if err != nil || mime != "image/png" {
		t.Fatalf("%s, %v", mime, err)
	}
	got, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []image.Point{{0, 0}, {199, 99}, {120, 63}, {120, 64}} {
		if a, b := color.NRGBAModel.Convert(got.At(p.X, p.Y)), src.At(p.X, p.Y); a != b {
			t.Errorf("%v = %v, want %v", p, a, b)
		}
	}
	if r, g, b, _ := got.At(3, 70).RGBA(); r != 0xffff || g != 0xffff || b != 0xffff {
		t.Error("a clear pixel is not white")
	}
}

func TestALargePictureFitsThePage(t *testing.T) {
	d := fromPicture(t, photoOf(image.NewGray(image.Rect(0, 0, 2000, 4000))))
	if pages, _ := d.Pages(func(int) string { return "" }); pages[0].Height != 842 || pages[0].Width != 421 {
		t.Errorf("page = %v x %v", pages[0].Width, pages[0].Height)
	}
	if got := d.dict(d.object(5).(*Stream).Dict)["ColorSpace"]; got != Name("DeviceGray") {
		t.Errorf("colors = %v", got)
	}
}

func TestAJPEGIsKeptAsItIsAndTurnedUpright(t *testing.T) {
	src := photoOf(image.NewRGBA(image.Rect(0, 0, 200, 100)))
	// Where the top left and the top right corner of the stored picture have to
	// show, in a page of 1 by 1 with y down.
	want := [9][2][2]float64{
		1: {{0, 0}, {1, 0}}, 2: {{1, 0}, {0, 0}}, 3: {{1, 1}, {0, 1}}, 4: {{0, 1}, {1, 1}},
		5: {{0, 0}, {0, 1}}, 6: {{1, 0}, {1, 1}}, 7: {{1, 1}, {1, 0}}, 8: {{0, 1}, {0, 0}},
	}
	for o := 1; o <= 8; o++ {
		for _, order := range []binary.AppendByteOrder{binary.LittleEndian, binary.BigEndian} {
			data := turned(src, uint16(o), order)
			d := fromPicture(t, data)
			if got, mime, err := d.Image(5); err != nil || mime != "image/jpeg" || !bytes.Equal(got, data) {
				t.Errorf("%d: the picture changed (%s, %v)", o, mime, err)
			}
			pg := d.pages()[0]
			base, w, h := pg.view()
			if wide := w > h; wide != (o < 5) || math.Max(w, h) != 150 {
				t.Errorf("%d: page = %v x %v", o, w, h)
			}
			r, _ := d.renderPage(pg, 0, func(int) string { return "" })
			m := r.placed[0].ctm.mul(base)
			for i, corner := range [][2]float64{{0, 1}, {1, 1}} { // a picture is drawn with y up
				x, y := m.apply(corner[0], corner[1])
				if math.Abs(x/w-want[o][i][0]) > 0.01 || math.Abs(y/h-want[o][i][1]) > 0.01 {
					t.Errorf("%d: corner %d at %.2f, %.2f; want %v", o, i, x/w, y/h, want[o][i])
				}
			}
		}
	}
	for _, broken := range [][]byte{turned(src, 9, binary.LittleEndian), turned(src, 0, binary.BigEndian), append(append([]byte{}, src[:2]...), append([]byte("\xff\xe1\x00\x0aExif\x00\x00II"), src[2:]...)...)} {
		if d := fromPicture(t, broken); d.LongestSide() != 150 {
			t.Error("a broken orientation is not ignored")
		}
	}
}

func TestInkIsReadTheWayAdobeWritesIt(t *testing.T) {
	// A CMYK JPEG as far as its header, which is all that is read of one.
	header := "\xff\xd8%s\xff\xc0\x00\x14\x08\x00\x10\x00\x20\x04\x01\x11\x00\x02\x11\x00\x03\x11\x00\x04\x11\x00\xff\xda\x00\x02"
	for marks, inverted := range map[string]bool{"": false, "\xff\xee\x00\x0eAdobe\x00\x64\x00\x00\x00\x00\x00": true} {
		d := fromPicture(t, []byte(strings.Replace(header, "%s", marks, 1)))
		dict := d.object(5).(*Stream).Dict
		if _, has := dict["Decode"]; dict["ColorSpace"] != Name("DeviceCMYK") || has != inverted {
			t.Errorf("%q: %v", marks, dict)
		}
	}
}

func TestOnlyPicturesOfAReasonableSizeBecomePages(t *testing.T) {
	huge := pngOf(image.NewGray(image.Rect(0, 0, 8, 8)))
	binary.BigEndian.PutUint32(huge[16:], 8001)
	binary.BigEndian.PutUint32(huge[20:], 5001)
	fixCRC(huge[12:33])
	long := pngOf(image.NewGray(image.Rect(0, 0, 8, 8)))
	binary.BigEndian.PutUint32(long[20:], maxPNGSide+1)
	fixCRC(long[12:33])
	wide := photoOf(image.NewGray(image.Rect(0, 0, 8, 8)))
	at := bytes.Index(wide, []byte("\xff\xc0"))
	binary.BigEndian.PutUint16(wide[at+5:], 60000)
	binary.BigEndian.PutUint16(wide[at+7:], 60000)
	good := pngOf(image.NewGray(image.Rect(0, 0, 8, 8)))
	for name, tt := range map[string]struct {
		data []byte
		want error
	}{
		"a huge PNG": {huge, ErrPictureTooLarge}, "a long PNG": {long, ErrPictureTooLarge}, "a huge JPEG": {wide, ErrPictureTooLarge},
		"text": {[]byte("hello"), ErrNotPicture}, "nothing": {nil, ErrNotPicture}, "a GIF": {[]byte("GIF89a\x01\x00\x01\x00\x00\x00\x00;"), ErrNotPicture},
		"half a PNG": {good[:len(good)-20], ErrNotPicture},
	} {
		if _, err := FromPicture(tt.data); err != tt.want {
			t.Errorf("%s: %v, want %v", name, err, tt.want)
		}
	}
}

// The room a picture takes goes with its pixels, whatever its shape.
func TestAThinPictureTakesLittleRoom(t *testing.T) {
	data := pngOf(image.NewGray(image.Rect(0, 0, maxPNGSide, 1)))
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	if _, err := FromPicture(data); err != nil {
		t.Fatal(err)
	}
	runtime.ReadMemStats(&after)
	if used := after.TotalAlloc - before.TotalAlloc; used > 4<<20 {
		t.Errorf("%d bytes for %d pixels", used, maxPNGSide)
	}
}

// fixCRC makes a chunk of a PNG valid again: its name, its data and the sum.
func fixCRC(chunk []byte) {
	n := len(chunk) - 4
	binary.BigEndian.PutUint32(chunk[n:], crc32.ChecksumIEEE(chunk[:n]))
}

package pdf

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"math"
	"math/rand"
	"testing"
)

// photo is a smooth picture, the kind a camera takes: lower quality costs it little.
func photo(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			wave := 40 * math.Sin(float64(x)/17) * math.Cos(float64(y)/23)
			img.SetRGBA(x, y, color.RGBA{uint8(100 + wave), uint8(60 + 120*x/w), uint8(60 + 120*y/h), 255})
		}
	}
	return img
}

func gray(w, h int) *image.Gray {
	img := image.NewGray(image.Rect(0, 0, w, h))
	src := photo(w, h)
	for y := range h {
		for x := range w {
			img.Set(x, y, src.At(x, y))
		}
	}
	return img
}

// noise is what lower quality ruins.
func noise(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	r := rand.New(rand.NewSource(1))
	for i := range img.Pix {
		img.Pix[i] = uint8(r.Intn(256))
	}
	return img
}

func jpegOf(t *testing.T, img image.Image, quality int) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, &jpeg.Options{Quality: quality}); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func imageObj(dict string, data []byte) string {
	return streamObj("/Type /XObject /Subtype /Image "+dict, string(data))
}

func rgbDict(w, h int, more string) string {
	return fmt.Sprintf("/Width %d /Height %d /BitsPerComponent 8 /ColorSpace /DeviceRGB /Filter /DCTDecode %s", w, h, more)
}

// picturesPDF is a page with a line of text that draws the images, which are
// objects 6 and up. extra are objects they refer to, from 100 up.
func picturesPDF(extra []string, images ...string) []byte {
	var xobjects, draws string
	for i := range images {
		xobjects += fmt.Sprintf("/Im%d %d 0 R ", i, 6+i)
		draws += fmt.Sprintf(" q 200 0 0 200 72 400 cm /Im%d Do Q", i)
	}
	objs := map[int]string{
		1: "<< /Type /Catalog /Pages 2 0 R >>",
		2: "<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		3: "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Contents 4 0 R /Resources << /Font << /Helv 5 0 R >> /XObject << " + xobjects + ">> >> >>",
		4: streamObj("", "BT /Helv 22 Tf 72 730 Td (Text that stays) Tj ET"+draws),
		5: "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>",
	}
	for i, o := range images {
		objs[6+i] = o
	}
	for i, o := range extra {
		objs[100+i] = o
	}
	return classicPDF(objs)
}

func classicPDF(objs map[int]string) []byte {
	var b bytes.Buffer
	b.WriteString("%PDF-1.7\n")
	offsets := map[int]int{}
	last := 0
	for n := range objs {
		last = max(last, n)
	}
	for n := 1; n <= last; n++ {
		if o, ok := objs[n]; ok {
			offsets[n] = b.Len()
			fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", n, o)
		}
	}
	xref := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f\r\n", last+1)
	for n := 1; n <= last; n++ {
		if off, ok := offsets[n]; ok {
			fmt.Fprintf(&b, "%010d 00000 n\r\n", off)
		} else {
			b.WriteString("0000000000 00001 f\r\n")
		}
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", last+1, xref)
	return b.Bytes()
}

func recompress(t *testing.T, data []byte) ([]byte, int) {
	t.Helper()
	out, n, err := mustOpen(t, data).RecompressImages(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return out, n
}

func stream(t *testing.T, data []byte, num int) *Stream {
	t.Helper()
	s, ok := mustOpen(t, data).object(num).(*Stream)
	if !ok {
		t.Fatalf("object %d is not a stream", num)
	}
	return s
}

func decoded(t *testing.T, data []byte) image.Image {
	t.Helper()
	img, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	return img
}

// worstBlock measures how close two pictures are in the 16 by 16 block where
// they differ most, from scratch so it does not share a mistake with the code
// under test.
func worstBlock(a, b image.Image) float64 {
	bounds := a.Bounds()
	worst := math.Inf(1)
	for top := 0; top < bounds.Dy(); top += 16 {
		for left := 0; left < bounds.Dx(); left += 16 {
			var sum, count float64
			for y := top; y < min(top+16, bounds.Dy()); y++ {
				for x := left; x < min(left+16, bounds.Dx()); x++ {
					r1, g1, b1, _ := a.At(x, y).RGBA()
					r2, g2, b2, _ := b.At(x, y).RGBA()
					for _, d := range []float64{float64(r1>>8) - float64(r2>>8), float64(g1>>8) - float64(g2>>8), float64(b1>>8) - float64(b2>>8)} {
						sum += d * d
						count++
					}
				}
			}
			if sum > 0 {
				worst = min(worst, 10*math.Log10(255*255*count/sum))
			}
		}
	}
	return worst
}

// detailed is a white page with a small patch of one pixel squares of two colors.
func detailed(w, h int, at image.Point, cell int, one, other color.RGBA) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	patch := image.Rect(at.X, at.Y, at.X+64, at.Y+32)
	for y := range h {
		for x := range w {
			switch {
			case !image.Pt(x, y).In(patch):
				img.SetRGBA(x, y, color.RGBA{255, 255, 255, 255})
			case (x/cell+y/cell)%2 == 0:
				img.SetRGBA(x, y, one)
			default:
				img.SetRGBA(x, y, other)
			}
		}
	}
	return img
}

func TestRecompressImagesShrinksWithinTheQualityBound(t *testing.T) {
	const w, h = 320, 240
	profile := streamObj("/N 3", "profile")
	tests := []struct {
		name  string
		image image.Image
		dict  string
		extra []string
	}{
		{"rgb", photo(w, h), rgbDict(w, h, ""), nil},
		{"gray", gray(w, h), fmt.Sprintf("/Width %d /Height %d /BitsPerComponent 8 /ColorSpace /DeviceGray /Filter /DCTDecode", w, h), nil},
		{"icc profile", photo(w, h), fmt.Sprintf("/Width %d /Height %d /BitsPerComponent 8 /ColorSpace [/ICCBased 100 0 R] /Filter [/DCTDecode]", w, h), []string{profile}},
		{"identity decode", photo(w, h), rgbDict(w, h, "/Decode [0 1 0 1 0 1]"), nil},
		{"soft mask", photo(w, h), rgbDict(w, h, "/SMask 100 0 R"), []string{imageObj("/Width 1 /Height 1 /BitsPerComponent 8 /ColorSpace /DeviceGray", []byte{128})}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			original := jpegOf(t, tt.image, 98)
			data := picturesPDF(tt.extra, imageObj(tt.dict, original))
			out, n := recompress(t, data)
			if n != 1 {
				t.Fatalf("recompressed %d images", n)
			}
			before, after := stream(t, data, 6), stream(t, out, 6)
			if len(after.Data) >= len(before.Data)*9/10 {
				t.Errorf("image went from %d to %d bytes", len(before.Data), len(after.Data))
			}
			for _, k := range []Name{"Width", "Height", "ColorSpace", "SMask", "Decode", "BitsPerComponent"} {
				if fmt.Sprint(before.Dict[k]) != fmt.Sprint(after.Dict[k]) {
					t.Errorf("%s changed from %v to %v", k, before.Dict[k], after.Dict[k])
				}
			}
			a, b := decoded(t, before.Data), decoded(t, after.Data)
			if a.Bounds() != b.Bounds() || a.ColorModel() != b.ColorModel() && tt.name == "gray" {
				t.Errorf("shape changed: %v to %v", a.Bounds(), b.Bounds())
			}
			if got := worstBlock(a, b); got < minPSNR {
				t.Errorf("worst block = %.1f dB, want at least %v", got, minPSNR)
			}
		})
	}
}

// Most of a scanned page is paper: the little on it must not pay for the rest.
func TestRecompressImagesKeepsSmallDetailOfAFlatPage(t *testing.T) {
	const w, h = 327, 245 // neither is a whole number of blocks
	white, black := color.RGBA{255, 255, 255, 255}, color.RGBA{0, 0, 0, 255}
	red, blue := color.RGBA{200, 0, 0, 255}, color.RGBA{0, 0, 200, 255}
	tests := []struct {
		name       string
		at         image.Point
		cell       int
		one, other color.RGBA
	}{
		{"fine red", image.Pt(96, 96), 1, red, white},
		{"red on white", image.Pt(96, 96), 2, red, white},
		{"red and blue", image.Pt(96, 96), 1, red, blue},
		{"in the last blocks", image.Pt(w-64, h-32), 2, red, white},
		{"black", image.Pt(96, 96), 1, black, white},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data := picturesPDF(nil, imageObj(rgbDict(w, h, ""), jpegOf(t, detailed(w, h, tt.at, tt.cell, tt.one, tt.other), 98)))
			out, n := recompress(t, data)
			if n == 0 {
				if !bytes.Equal(out, data) {
					t.Error("the file changed without a recompressed image")
				}
				return
			}
			if got := worstBlock(decoded(t, stream(t, data, 6).Data), decoded(t, stream(t, out, 6).Data)); got < minPSNR {
				t.Errorf("worst block = %.1f dB, want at least %v", got, minPSNR)
			}
		})
	}
}

func TestRecompressImagesTriesAHigherQuality(t *testing.T) {
	const w, h = 320, 240
	black, white := color.RGBA{0, 0, 0, 255}, color.RGBA{255, 255, 255, 255}
	original := jpegOf(t, detailed(w, h, image.Pt(100, 100), 1, black, white), 98)
	if got := worstBlock(decoded(t, original), decoded(t, jpegOf(t, decoded(t, original), 75))); got >= minPSNR {
		t.Fatalf("quality 75 keeps %.1f dB, so this tests nothing", got)
	}
	data := picturesPDF(nil, imageObj(rgbDict(w, h, ""), original))
	out, n := recompress(t, data)
	if n != 1 || !bytes.Equal(stream(t, out, 6).Data, jpegOf(t, decoded(t, original), 85)) {
		t.Errorf("recompressed %d images, want one at quality 85", n)
	}
}

func TestClosenessIsThatOfTheWorstBlock(t *testing.T) {
	// off differs from a gray picture by 10 levels inside r.
	off := func(w, h int, r image.Rectangle) (a, b *image.Gray) {
		a, b = image.NewGray(image.Rect(0, 0, w, h)), image.NewGray(image.Rect(0, 0, w, h))
		for y := range h {
			for x := range w {
				if image.Pt(x, y).In(r) {
					b.SetGray(x, y, color.Gray{10})
				}
			}
		}
		return a, b
	}
	const tenLevels = 28.13 // dB
	tests := []struct {
		name string
		w, h int
		off  image.Rectangle
		want float64
	}{
		{"the same", 40, 40, image.Rectangle{}, math.Inf(1)},
		{"one whole block", 40, 40, image.Rect(16, 16, 32, 32), tenLevels},
		{"the partial block at the corner", 40, 40, image.Rect(32, 32, 40, 40), tenLevels},
		{"smaller than a block", 4, 3, image.Rect(0, 0, 4, 3), tenLevels},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a, b := off(tt.w, tt.h, tt.off)
			if got := closeness(a, b, tt.w, tt.h, 1); got != tt.want && math.Abs(got-tt.want) > 0.01 {
				t.Errorf("closeness = %.2f, want %.2f", got, tt.want)
			}
		})
	}
}

func TestRecompressImagesKeepsTheText(t *testing.T) {
	data := picturesPDF(nil, imageObj(rgbDict(320, 240, ""), jpegOf(t, photo(320, 240), 98)))
	out, n := recompress(t, data)
	if n != 1 {
		t.Fatalf("recompressed %d images", n)
	}
	before, _ := extract(t, data)
	after, _ := extract(t, out)
	text := func(d []byte) string { return texts(mustRuns(t, d)) }
	if text(data) != text(out) || len(before.Blocks) != len(after.Blocks) {
		t.Errorf("text went from %q to %q", text(data), text(out))
	}
}

func TestRecompressImagesLeavesAloneWhatItCannotKeepSafe(t *testing.T) {
	const w, h = 320, 240
	good := jpegOf(t, photo(w, h), 98)
	mask := func(more string) string {
		return imageObj("/Width 1 /Height 1 /BitsPerComponent 8 /ColorSpace /DeviceGray "+more, []byte{128})
	}
	space := func(cs string) string {
		return fmt.Sprintf("/Width %d /Height %d /BitsPerComponent 8 /ColorSpace %s /Filter /DCTDecode", w, h, cs)
	}
	tests := []struct {
		name  string
		dict  string
		data  []byte
		extra []string
	}{
		{"cmyk", space("/DeviceCMYK"), good, nil},
		{"indexed", space("[/Indexed /DeviceRGB 1 <000000ffffff>]"), good, nil},
		{"spot color", space("[/Separation /Spot /DeviceGray 100 0 R]"), good, []string{"<< >>"}},
		{"unknown color space", space("/CS0"), good, nil},
		{"no color space", fmt.Sprintf("/Width %d /Height %d /BitsPerComponent 8 /Filter /DCTDecode", w, h), good, nil},
		{"components differ from the color space", space("/DeviceGray"), good, nil},
		{"decode parameters", rgbDict(w, h, "/DecodeParms << /ColorTransform 0 >>"), good, nil},
		{"inverted samples", rgbDict(w, h, "/Decode [1 0 1 0 1 0]"), good, nil},
		{"stencil", rgbDict(w, h, "/ImageMask true"), good, nil},
		{"color key mask", rgbDict(w, h, "/Mask [0 10 0 10 0 10]"), good, nil},
		{"preblended soft mask", rgbDict(w, h, "/SMask 100 0 R"), good, []string{mask("/Matte [0 0 0]")}},
		{"another filter around it", fmt.Sprintf("/Width %d /Height %d /BitsPerComponent 8 /ColorSpace /DeviceRGB /Filter [/FlateDecode /DCTDecode]", w, h), deflate(good), nil},
		{"lossless", fmt.Sprintf("/Width 4 /Height 4 /BitsPerComponent 8 /ColorSpace /DeviceGray /Filter /FlateDecode"), deflate(make([]byte, 16)), nil},
		{"not eight bits", fmt.Sprintf("/Width %d /Height %d /BitsPerComponent 12 /ColorSpace /DeviceRGB /Filter /DCTDecode", w, h), good, nil},
		{"size that is not the picture's", rgbDict(w*2, h, ""), good, nil},
		{"broken", rgbDict(w, h, ""), good[:len(good)/2], nil},
		{"not a picture", rgbDict(w, h, ""), []byte("nothing to see"), nil},
		{"lower quality would show", rgbDict(w, h, ""), jpegOf(t, noise(w, h), 100), nil},
		{"nothing to gain", rgbDict(w, h, ""), jpegOf(t, photo(w, h), 60), nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data := picturesPDF(tt.extra, imageObj(tt.dict, tt.data))
			out, n := recompress(t, data)
			if n != 0 || !bytes.Equal(out, data) {
				t.Errorf("recompressed %d images", n)
			}
		})
	}
}

func TestRecompressImagesLeavesMasksAlone(t *testing.T) {
	const w, h = 320, 240
	dict := fmt.Sprintf("/Width %d /Height %d /BitsPerComponent 8 /ColorSpace /DeviceGray /Filter /DCTDecode", w, h)
	alpha := imageObj(dict, jpegOf(t, gray(w, h), 98))
	for _, key := range []string{"SMask", "Mask"} {
		t.Run(key, func(t *testing.T) {
			data := picturesPDF([]string{alpha}, imageObj("/Width 1 /Height 1 /BitsPerComponent 8 /ColorSpace /DeviceGray /"+key+" 100 0 R", []byte{0}))
			if _, n := recompress(t, data); n != 0 {
				t.Errorf("recompressed %d images", n)
			}
		})
	}
}

func TestRecompressImagesLeavesSoftMaskGroupsAlone(t *testing.T) {
	const w, h = 320, 240
	dict := fmt.Sprintf("/Width %d /Height %d /BitsPerComponent 8 /ColorSpace /DeviceGray /Filter /DCTDecode", w, h)
	img := imageObj(dict, jpegOf(t, gray(w, h), 98))
	form := func(resources string) string {
		return streamObj("/Type /XObject /Subtype /Form /BBox [0 0 1 1] /Group << /S /Transparency >> /Resources << "+resources+" >>", "")
	}
	state := "<< /Type /ExtGState /SMask << /S /Luminosity /G 100 0 R >> >>"
	// The page draws the image, object 6, and a form, object 7.
	tests := []struct {
		name  string
		form  string
		extra []string
		want  int
	}{
		{"drawn by the group", form("/ExtGState << /GS " + state + " >>"),
			[]string{form("/XObject << /Im 6 0 R >>")}, 0},
		{"state of its own", form("/ExtGState << /GS 101 0 R >>"),
			[]string{form("/XObject << /Im 6 0 R >>"), state}, 0},
		{"drawn by a form inside the group", form("/ExtGState << /GS " + state + " >>"),
			[]string{form("/XObject << /Inner 101 0 R >>"), form("/XObject << /Im 6 0 R >>")}, 0},
		{"drawn by a plain form", form("/XObject << /Im 6 0 R >>"), nil, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, n := recompress(t, picturesPDF(tt.extra, img, tt.form)); n != tt.want {
				t.Errorf("recompressed %d images, want %d", n, tt.want)
			}
		})
	}
}

// An update points back at the table before it, which such a file doesn't have.
func TestRecompressImagesLeavesAFileWithABrokenTableAlone(t *testing.T) {
	good := picturesPDF(nil, imageObj(rgbDict(320, 240, ""), jpegOf(t, photo(320, 240), 98)))
	at := bytes.LastIndex(good, []byte("startxref"))
	tests := []struct {
		name string
		end  string
	}{
		{"offset past the end", "startxref\n99999999\n%%EOF\n"},
		{"offset of no table", "startxref\n3\n%%EOF\n"},
		{"no offset", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data := append(bytes.Clone(good[:at]), tt.end...)
			out, n := recompress(t, data)
			if n != 0 || !bytes.Equal(out, data) {
				t.Errorf("recompressed %d images", n)
			}
		})
	}
}

func TestRecompressImagesBoundsItsWork(t *testing.T) {
	const w, h = 320, 240
	img := imageObj(rgbDict(w, h, ""), jpegOf(t, photo(w, h), 98))
	data := picturesPDF(nil, img, img)
	tests := []struct {
		name                string
		image, total, count int
		want                int
	}{
		{"both fit", w * h, 2 * w * h, 2, 2},
		{"each too large", w*h - 1, 2 * w * h, 2, 0},
		{"only one fits the total", w * h, 2*w*h - 1, 2, 1},
		{"only one is looked at", w * h, 2 * w * h, 1, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			defer func(i, p, c int) { maxImagePixels, maxTotalPixels, maxImages = i, p, c }(maxImagePixels, maxTotalPixels, maxImages)
			maxImagePixels, maxTotalPixels, maxImages = tt.image, tt.total, tt.count
			if _, n := recompress(t, data); n != tt.want {
				t.Errorf("recompressed %d images, want %d", n, tt.want)
			}
		})
	}
	t.Run("stops when canceled", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if _, _, err := mustOpen(t, data).RecompressImages(ctx); !errors.Is(err, context.Canceled) {
			t.Errorf("err = %v", err)
		}
	})
}

func TestSigned(t *testing.T) {
	form := func(value string, more ...string) []byte {
		objs := map[int]string{
			1: "<< /Type /Catalog /Pages 2 0 R /AcroForm << /Fields [3 0 R] >> >>",
			2: "<< /Type /Pages /Kids [] /Count 0 >>",
			3: "<< /FT /Sig /T (signature) " + value + " >>",
		}
		for i, o := range more {
			objs[4+i] = o
		}
		return classicPDF(objs)
	}
	sig := "<< /Type /Sig /Filter /Adobe.PPKLite /ByteRange [0 10 20 30] /Contents <00> >>"
	tests := []struct {
		name string
		data []byte
		want bool
	}{
		{"signed", form("/V 4 0 R", sig), true},
		{"signature inside the field", form("/V " + sig), true},
		{"field waiting to be signed", form(""), false},
		{"a form without signatures", Sample(false), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := mustOpen(t, tt.data).Signed(); got != tt.want {
				t.Errorf("Signed() = %v, want %v", got, tt.want)
			}
		})
	}
}

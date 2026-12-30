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

// psnr measures how close two pictures are, from scratch so it does not share
// a mistake with the code under test.
func psnr(a, b image.Image) float64 {
	var sum float64
	bounds := a.Bounds()
	for y := range bounds.Dy() {
		for x := range bounds.Dx() {
			r1, g1, b1, _ := a.At(x, y).RGBA()
			r2, g2, b2, _ := b.At(x, y).RGBA()
			for _, d := range []float64{float64(r1>>8) - float64(r2>>8), float64(g1>>8) - float64(g2>>8), float64(b1>>8) - float64(b2>>8)} {
				sum += d * d
			}
		}
	}
	return 10 * math.Log10(255*255/(sum/float64(3*bounds.Dx()*bounds.Dy())))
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
			if got := psnr(a, b); got < minPSNR {
				t.Errorf("PSNR = %.1f dB, want at least %v", got, minPSNR)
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

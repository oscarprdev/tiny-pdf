package pdf

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	_ "image/jpeg" // for image.DecodeConfig
	"image/png"
	"io"
)

var (
	ErrNotPicture      = errors.New("pdf: not a JPEG or PNG picture")
	ErrPictureTooLarge = errors.New("pdf: the picture has too many pixels")
)

// How many pixels a picture may have. A JPEG goes in as it is, and a PNG has to
// be decoded, at up to 8 bytes a pixel, here and by whoever looks at the page.
const (
	maxJPEGPixels = 100_000_000
	maxPNGPixels  = 40_000_000
	maxPNGSide    = 30_000
)

const (
	pointsPerPixel = 0.75 // a pixel of the web, 96 to an inch
	longestPage    = 842  // points, as an A4 page
)

// upright turns a picture the way its camera was held, by its EXIF orientation:
// the first four numbers of the matrix that draws it on a page of 1 by 1, which
// also say where it has to start.
var upright = [9][4]float64{
	1: {1, 0, 0, 1}, 2: {-1, 0, 0, 1}, 3: {-1, 0, 0, -1}, 4: {1, 0, 0, -1},
	5: {0, -1, -1, 0}, 6: {0, -1, 1, 0}, 7: {0, 1, 1, 0}, 8: {0, 1, -1, 0},
}

// FromPicture makes a PDF of one page out of a JPEG or a PNG, and the page has
// the shape of the picture.
func FromPicture(data []byte) ([]byte, error) {
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || format != "jpeg" && format != "png" || cfg.Width <= 0 || cfg.Height <= 0 {
		return nil, ErrNotPicture
	}
	w, h, orientation := cfg.Width, cfg.Height, 1
	dict := fmt.Sprintf("/Type /XObject /Subtype /Image /Width %d /Height %d /BitsPerComponent 8 ", w, h)
	pixels := data
	if format == "jpeg" {
		if w*h > maxJPEGPixels {
			return nil, ErrPictureTooLarge
		}
		var adobe bool
		orientation, adobe = jpegMarks(data)
		space := "/ColorSpace /DeviceRGB"
		switch cfg.ColorModel {
		case color.GrayModel:
			space = "/ColorSpace /DeviceGray"
		case color.CMYKModel:
			space = "/ColorSpace /DeviceCMYK"
			if adobe { // which writes ink the other way round
				space += " /Decode [1 0 1 0 1 0 1 0]"
			}
		}
		dict += space + " /Filter /DCTDecode"
	} else {
		if w > maxPNGSide || h > maxPNGSide || w*h > maxPNGPixels {
			return nil, ErrPictureTooLarge
		}
		img, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			return nil, ErrNotPicture
		}
		if pixels, err = packPixels(img); err != nil {
			return nil, err
		}
		dict += fmt.Sprintf("/ColorSpace /DeviceRGB /Filter /FlateDecode /DecodeParms << /Predictor 12 /Colors 3 /Columns %d >>", w)
	}

	if orientation >= 5 { // it lies on its side
		w, h = h, w
	}
	scale := min(pointsPerPixel, longestPage/float64(max(w, h)))
	pw, ph := max(float64(w)*scale, 1), max(float64(h)*scale, 1)
	m := upright[orientation]
	a, b, c, d := m[0]*pw, m[1]*ph, m[2]*pw, m[3]*ph
	content := fmt.Sprintf("q %.3f %.3f %.3f %.3f %.3f %.3f cm /Im0 Do Q", a, b, c, d, max(-a, -c, 0), max(-b, -d, 0))

	var out bytes.Buffer
	out.WriteString("%PDF-1.7\n%\xe2\xe3\xcf\xd3\n")
	var offsets []int
	add := func(dict string, stream []byte) {
		offsets = append(offsets, out.Len())
		fmt.Fprintf(&out, "%d 0 obj\n<< %s", len(offsets), dict)
		if stream != nil {
			fmt.Fprintf(&out, " /Length %d >>\nstream\n", len(stream))
			out.Write(stream)
			out.WriteString("\nendstream\nendobj\n")
			return
		}
		out.WriteString(" >>\nendobj\n")
	}
	add("/Type /Catalog /Pages 2 0 R", nil)
	add("/Type /Pages /Kids [3 0 R] /Count 1", nil)
	add(fmt.Sprintf("/Type /Page /Parent 2 0 R /MediaBox [0 0 %.3f %.3f] /Contents 4 0 R /Resources << /XObject << /Im0 5 0 R >> >>", pw, ph), nil)
	add("", []byte(content))
	add(dict, pixels)
	xref := out.Len()
	fmt.Fprintf(&out, "xref\n0 %d\n0000000000 65535 f\r\n", len(offsets)+1)
	for _, at := range offsets {
		fmt.Fprintf(&out, "%010d 00000 n\r\n", at)
	}
	fmt.Fprintf(&out, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(offsets)+1, xref)
	return out.Bytes(), nil
}

// packPixels is the picture on white paper, as compressed RGB. Each row is
// written as what changed from the one above, which makes photos much smaller.
func packPixels(img image.Image) ([]byte, error) {
	box := img.Bounds()
	strip := min(64, box.Dy()) // rows at a time, so there is no second copy of all of it
	w := box.Dx()
	paper := image.NewRGBA(image.Rect(0, 0, w, strip))
	above, row := make([]byte, 3*w), make([]byte, 3*w)
	line := make([]byte, 1+3*w)
	line[0] = 2 // the filter: up
	var out bytes.Buffer
	zw := zlib.NewWriter(&out)
	for y := 0; y < box.Dy(); y += strip {
		draw.Draw(paper, paper.Rect, image.White, image.Point{}, draw.Src)
		draw.Draw(paper, paper.Rect, img, image.Pt(box.Min.X, box.Min.Y+y), draw.Over)
		for i := range min(strip, box.Dy()-y) {
			pix := paper.Pix[i*paper.Stride:]
			for x := range w {
				copy(row[3*x:3*x+3], pix[4*x:])
			}
			for j := range row {
				line[1+j] = row[j] - above[j]
			}
			if _, err := zw.Write(line); err != nil {
				return nil, err
			}
			above, row = row, above
		}
	}
	err := zw.Close()
	return out.Bytes(), err
}

// jpegMarks reads what a JPEG says next to its pixels: its EXIF orientation (1
// when it says none), and whether Adobe wrote it.
func jpegMarks(data []byte) (orientation int, adobe bool) {
	orientation = 1
	for i := 2; i+4 <= len(data) && data[i] == 0xff; {
		marker, size := data[i+1], int(binary.BigEndian.Uint16(data[i+2:]))
		if marker == 0xff { // padding
			i++
			continue
		}
		if marker == 0xda || size < 2 || i+2+size > len(data) { // the pixels start
			break
		}
		segment := data[i+4 : i+2+size]
		if exif, ok := bytes.CutPrefix(segment, []byte("Exif\x00\x00")); ok && marker == 0xe1 {
			if n := exifOrientation(exif); n > 0 {
				orientation = n
			}
		}
		adobe = adobe || marker == 0xee && bytes.HasPrefix(segment, []byte("Adobe"))
		i += 2 + size
	}
	return orientation, adobe
}

// exifOrientation is what the first directory of an EXIF block says of the
// orientation, or 0.
func exifOrientation(exif []byte) int {
	var order binary.ByteOrder = binary.LittleEndian
	if bytes.HasPrefix(exif, []byte("MM")) {
		order = binary.BigEndian
	}
	r := bytes.NewReader(exif)
	var head struct {
		Order, Magic uint16
		Directory    uint32
	}
	var count uint16
	if binary.Read(r, order, &head) != nil {
		return 0
	}
	if _, err := r.Seek(int64(head.Directory), io.SeekStart); err != nil || binary.Read(r, order, &count) != nil {
		return 0
	}
	for range count {
		var entry struct {
			Tag, Type uint16
			Count     uint32
			Value, _  uint16
		}
		if binary.Read(r, order, &entry) != nil {
			return 0
		}
		if entry.Tag == 0x0112 && entry.Type == 3 && entry.Value >= 1 && entry.Value <= 8 {
			return int(entry.Value)
		}
	}
	return 0
}

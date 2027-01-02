package pdf

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/png"
)

// ErrUnsupportedImage is returned for image formats the browser cannot be
// given directly (JPEG 2000, CCITT, JBIG2, odd color spaces).
var ErrUnsupportedImage = errors.New("pdf: unsupported image")

// Image returns an image XObject as JPEG (passed through) or PNG.
func (d *Doc) Image(num int) ([]byte, string, error) {
	s, ok := d.object(num).(*Stream)
	if !ok || d.name(s.Dict["Subtype"]) != "Image" {
		return nil, "", ErrUnsupportedImage
	}
	var filters Array
	switch f := d.Resolve(s.Dict["Filter"]).(type) {
	case Name:
		filters = Array{f}
	case Array:
		filters = f
	}
	if n := len(filters); n > 0 {
		if last := d.name(filters[n-1]); last == "DCTDecode" || last == "DCT" {
			// What is left once the filters before it are undone is the JPEG.
			packed := Dict{"Filter": filters[:n-1], "DecodeParms": s.Dict["DecodeParms"]}
			data, err := d.decode(&Stream{Dict: packed, Data: s.Data})
			if err != nil {
				return nil, "", ErrUnsupportedImage
			}
			return data, "image/jpeg", nil
		}
	}
	img, err := d.raster(s)
	if err != nil {
		return nil, "", err
	}
	if mask, ok := d.Resolve(s.Dict["SMask"]).(*Stream); ok {
		if alpha, err := d.raster(mask); err == nil {
			ab, ib := alpha.Bounds(), img.Bounds()
			for y := 0; y < ib.Dy(); y++ {
				for x := 0; x < ib.Dx(); x++ {
					a := alpha.NRGBAAt(x*ab.Dx()/ib.Dx(), y*ab.Dy()/ib.Dy()).R
					img.Pix[img.PixOffset(x, y)+3] = a
				}
			}
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		return nil, "", err
	}
	return b.Bytes(), "image/png", nil
}

func (d *Doc) raster(s *Stream) (*image.NRGBA, error) {
	data, err := d.decode(s)
	if err != nil {
		return nil, ErrUnsupportedImage
	}
	w, _ := d.int(s.Dict["Width"])
	h, _ := d.int(s.Dict["Height"])
	bpc, ok := d.int(s.Dict["BitsPerComponent"])
	if !ok {
		bpc = 8
	}
	if s.Dict["ImageMask"] == true {
		bpc = 1
	}
	r := &renderer{d: d}
	cs := r.colorSpace(s.Dict["ColorSpace"], nil, 0)
	if cs == nil {
		cs = &colorSpace{kind: "gray"}
	}
	comps := map[string]int{"gray": 1, "rgb": 3, "cmyk": 4, "sep": 1, "indexed": 1}[cs.kind]
	if comps == 0 || w <= 0 || h <= 0 || w > 50e6 || h > 50e6 || w*h > 50e6 || (bpc != 1 && bpc != 2 && bpc != 4 && bpc != 8 && bpc != 16) {
		return nil, ErrUnsupportedImage
	}
	rowLen := (w*comps*bpc + 7) / 8
	if len(data) < rowLen*h {
		data = append(data, make([]byte, rowLen*h-len(data))...)
	}
	maxv := float64(int(1)<<min(bpc, 8) - 1)
	invert := false
	if dec := nums(d.array(s.Dict["Decode"])); len(dec) >= 2 && dec[0] > dec[1] {
		invert = true
	}
	sample := func(row []byte, i int) int {
		switch bpc {
		case 8:
			return int(row[i])
		case 16:
			return int(row[2*i])
		}
		bit := i * bpc
		return int(row[bit/8]) >> (8 - bpc - bit%8) & (1<<bpc - 1)
	}
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	vals := make([]float64, comps)
	for y := 0; y < h; y++ {
		row := data[y*rowLen : (y+1)*rowLen]
		for x := 0; x < w; x++ {
			for c := range vals {
				vals[c] = float64(sample(row, x*comps+c))
				if cs.kind != "indexed" {
					vals[c] /= maxv
					if invert {
						vals[c] = 1 - vals[c]
					}
				}
			}
			cr, cg, cb := rgbOf(cs, vals)
			img.SetNRGBA(x, y, color.NRGBA{cr, cg, cb, 255})
		}
	}
	return img, nil
}

func rgbOf(cs *colorSpace, v []float64) (uint8, uint8, uint8) {
	c := func(f float64) uint8 { return uint8(max(0, min(1, f))*255 + 0.5) }
	switch cs.kind {
	case "rgb":
		return c(v[0]), c(v[1]), c(v[2])
	case "cmyk":
		return c((1 - v[0]) * (1 - v[3])), c((1 - v[1]) * (1 - v[3])), c((1 - v[2]) * (1 - v[3]))
	case "sep":
		return c(1 - v[0]), c(1 - v[0]), c(1 - v[0])
	case "indexed":
		if cs.base == nil {
			break
		}
		n := map[string]int{"gray": 1, "rgb": 3, "cmyk": 4}[cs.base.kind]
		i := int(v[0]) * n
		if n == 0 || i+n > len(cs.lookup) {
			break
		}
		bv := make([]float64, n)
		for j := range bv {
			bv[j] = float64(cs.lookup[i+j]) / 255
		}
		return rgbOf(cs.base, bv)
	default:
		return c(v[0]), c(v[0]), c(v[0])
	}
	return 0, 0, 0
}

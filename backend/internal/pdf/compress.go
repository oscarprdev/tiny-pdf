package pdf

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/jpeg"
	"math"
	"slices"
)

// The quality an image recompressed here keeps: its pixel size, and at least
// this peak signal-to-noise ratio, in dB, against the image as it was. One that
// can't be made smaller within it stays as it is.
const minPSNR = 35

// The JPEG qualities tried, smallest first. The first that stays within minPSNR
// is used.
var jpegQualities = [...]int{75, 85}

// What recompressing may cost. Images beyond these stay as they are. Variables,
// so tests can lower them.
var (
	maxImagePixels = 20_000_000  // one image: an A3 page scanned at 300 DPI fits
	maxTotalPixels = 200_000_000 // all the images of a document
	maxImages      = 2000        // images looked at
)

// RecompressImages re-encodes the JPEG images that can be made at least a tenth
// smaller within minPSNR, and says how many it did. Only plain 8-bit gray and
// RGB ones are touched; see recompressible.
//
// The new images are appended as an incremental update, so the old ones are
// still in the file: it is meant to be written out again by something that
// drops them, like qpdf. Without a change it returns the file as it was.
func (d *Doc) RecompressImages(ctx context.Context) ([]byte, int, error) {
	live := d.reachable()
	nums := make([]int, 0, len(live))
	for n := range live {
		nums = append(nums, n)
	}
	slices.Sort(nums)

	masks := map[int]bool{} // images that shape another one: they stay exact
	var images []int
	for _, n := range nums {
		s, ok := d.object(n).(*Stream)
		if !ok || d.name(s.Dict["Subtype"]) != "Image" {
			continue
		}
		images = append(images, n)
		for _, k := range []Name{"SMask", "Mask"} {
			if r, ok := s.Dict[k].(Ref); ok {
				masks[r.Num] = true
			}
		}
	}

	u := d.newUpdate()
	looked, pixels := 0, 0
	for _, n := range images {
		if err := ctx.Err(); err != nil {
			return nil, 0, err
		}
		s := d.object(n).(*Stream)
		if masks[n] {
			continue
		}
		width, height, comps, ok := d.recompressible(s)
		if !ok {
			continue
		}
		if looked >= maxImages || width*height > maxTotalPixels-pixels {
			continue
		}
		looked, pixels = looked+1, pixels+width*height
		data, ok := smallerJPEG(s.Data, width, height, comps)
		if !ok {
			continue
		}
		dict := s.Dict.clone()
		dict["Filter"] = Name("DCTDecode")
		u.objs[n] = &Stream{Dict: dict, Data: data}
		if e := d.xref[n]; e.typ == 1 {
			u.gens[n] = e.gen
		}
	}
	if len(u.objs) == 0 {
		return d.data, 0, nil
	}
	return u.bytes(), len(u.objs), nil
}

// recompressible says whether an image can be re-encoded without changing what
// it means: an 8-bit JPEG, in a color space with the same number of components,
// with nothing that depends on the exact value of a sample. JPEG itself is only
// read by its header here.
func (d *Doc) recompressible(s *Stream) (width, height, comps int, ok bool) {
	filter := d.Resolve(s.Dict["Filter"])
	if a, isArray := filter.(Array); isArray && len(a) == 1 {
		filter = d.Resolve(a[0])
	}
	if filter != Name("DCTDecode") && filter != Name("DCT") {
		return 0, 0, 0, false
	}
	if d.Resolve(s.Dict["DecodeParms"]) != nil || d.Resolve(s.Dict["ImageMask"]) == true {
		return 0, 0, 0, false
	}
	if bits, _ := d.int(s.Dict["BitsPerComponent"]); bits != 8 {
		return 0, 0, 0, false
	}
	// A color key mask picks out exact values.
	if _, keyed := d.Resolve(s.Dict["Mask"]).(Array); keyed {
		return 0, 0, 0, false
	}
	// With a matte the colors were blended with it, and undoing that would
	// magnify any difference.
	if smask := d.dict(s.Dict["SMask"]); smask != nil && smask["Matte"] != nil {
		return 0, 0, 0, false
	}
	comps = d.components(s.Dict["ColorSpace"])
	if comps == 0 {
		return 0, 0, 0, false
	}
	if decode := d.Resolve(s.Dict["Decode"]); decode != nil {
		a, _ := decode.(Array)
		if len(a) != 2*comps {
			return 0, 0, 0, false
		}
		for i, v := range a {
			if d.num(v) != float64(i%2) {
				return 0, 0, 0, false
			}
		}
	}
	width, _ = d.int(s.Dict["Width"])
	height, _ = d.int(s.Dict["Height"])
	if width <= 0 || height <= 0 || width > maxImagePixels/height {
		return 0, 0, 0, false
	}
	config, err := jpeg.DecodeConfig(bytes.NewReader(s.Data))
	if err != nil || config.Width != width || config.Height != height {
		return 0, 0, 0, false
	}
	switch config.ColorModel {
	case color.GrayModel:
		ok = comps == 1
	case color.YCbCrModel, color.RGBAModel:
		ok = comps == 3
	}
	return width, height, comps, ok
}

// components is how many numbers a color takes in a color space whose JPEG
// samples mean the same after a new encoding: 1 for gray, 3 for RGB, 0 for any
// other.
func (d *Doc) components(o Object) int {
	switch v := d.Resolve(o).(type) {
	case Name:
		switch v {
		case "DeviceGray":
			return 1
		case "DeviceRGB":
			return 3
		}
	case Array:
		if len(v) != 2 {
			return 0
		}
		switch d.name(v[0]) {
		case "CalGray":
			return 1
		case "CalRGB":
			return 3
		case "ICCBased":
			if n, _ := d.int(d.dict(v[1])["N"]); n == 1 || n == 3 {
				return n
			}
		}
	}
	return 0
}

// smallerJPEG re-encodes a JPEG at least a tenth smaller, within minPSNR.
func smallerJPEG(data []byte, width, height, comps int) ([]byte, bool) {
	original, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, false
	}
	for _, quality := range jpegQualities {
		var b bytes.Buffer
		if jpeg.Encode(&b, original, &jpeg.Options{Quality: quality}) != nil {
			return nil, false
		}
		if b.Len() >= len(data)*9/10 {
			return nil, false // a higher quality would be larger still
		}
		made, err := jpeg.Decode(bytes.NewReader(b.Bytes()))
		if err == nil && closeness(original, made, width, height, comps) >= minPSNR {
			return b.Bytes(), true
		}
	}
	return nil, false
}

// closeness is the peak signal-to-noise ratio of b against a, in dB.
func closeness(a, b image.Image, width, height, comps int) float64 {
	rowA, rowB := make([]byte, width*comps), make([]byte, width*comps)
	var sum int
	for y := range height {
		if !samples(a, y, rowA) || !samples(b, y, rowB) {
			return 0
		}
		for i, v := range rowA {
			diff := int(v) - int(rowB[i])
			sum += diff * diff
		}
	}
	if sum == 0 {
		return math.Inf(1)
	}
	return 10 * math.Log10(255*255*float64(width*height*comps)/float64(sum))
}

// samples writes one row of a decoded JPEG into row, as gray or RGB bytes.
func samples(img image.Image, y int, row []byte) bool {
	switch m := img.(type) {
	case *image.Gray:
		copy(row, m.Pix[m.PixOffset(0, y):])
		return true
	case *image.YCbCr:
		for x := range len(row) / 3 {
			yi, ci := m.YOffset(x, y), m.COffset(x, y)
			row[3*x], row[3*x+1], row[3*x+2] = color.YCbCrToRGB(m.Y[yi], m.Cb[ci], m.Cr[ci])
		}
		return true
	case *image.RGBA:
		for x := range len(row) / 3 {
			copy(row[3*x:3*x+3], m.Pix[m.PixOffset(x, y):])
		}
		return true
	}
	return false
}

// Signed says whether the document carries a digital signature, which covers
// the exact bytes of the file, so writing it again breaks it.
func (d *Doc) Signed() bool {
	var signed func(o Object) bool
	signed = func(o Object) bool {
		switch v := o.(type) {
		case Dict:
			if v["ByteRange"] != nil && v["Contents"] != nil {
				return true
			}
			for _, e := range v {
				if signed(e) {
					return true
				}
			}
		case Array:
			return slices.ContainsFunc(v, signed)
		case *Stream:
			return signed(v.Dict)
		}
		return false // a reference is one of the objects looked at anyway
	}
	for n := range d.reachable() {
		if signed(d.object(n)) {
			return true
		}
	}
	return false
}

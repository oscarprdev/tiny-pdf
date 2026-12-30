package pdf

import (
	"bytes"
	"context"
	"encoding/ascii85"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
)

// inASCII85 is data as ASCII85Decode reads it.
func inASCII85(data []byte) string {
	out := make([]byte, ascii85.MaxEncodedLen(len(data)))
	return string(out[:ascii85.Encode(out, data)]) + "~>"
}

// writtenPDF is a page with a font and a picture that draws the content streams,
// each given as the entries of its dictionary and its data, and the form Fm0.
func writtenPDF(form [2]string, streams ...[2]string) []byte {
	objs := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"",
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>",
		streamObj("/Type /XObject /Subtype /Form /BBox [0 0 612 792] /Resources << /Font << /F1 4 0 R >> >> "+form[0], form[1]),
		streamObj("/Type /XObject /Subtype /Image /Width 2 /Height 2 /ColorSpace /DeviceRGB /BitsPerComponent 8", "abcdefghijkl"),
	}
	var contents []string
	for _, s := range streams {
		objs = append(objs, streamObj(s[0], s[1]))
		contents = append(contents, fmt.Sprintf("%d 0 R", len(objs)))
	}
	objs[2] = "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Contents [" + strings.Join(contents, " ") +
		"] /Resources << /Font << /F1 4 0 R >> /XObject << /Fm0 5 0 R /Im0 6 0 R >> >> >>"
	return buildPDF("", objs...)
}

// surveyed is which pages of data are without text, and which couldn't be read.
func surveyed(t *testing.T, data []byte) (without, unread []int) {
	t.Helper()
	without, unread, err := opened(t, data).PagesWithoutText(t.Context(), 0)
	if err != nil {
		t.Fatal(err)
	}
	return without, unread
}

const (
	printedText = "BT /F1 24 Tf 72 700 Td (printed) Tj ET"
	secretText  = "BT /F1 24 Tf 3 Tr 72 600 Td (secret) Tj ET"
	justImage   = "q 612 0 0 792 0 0 cm /Im0 Do Q"
)

func TestPagesAreReadThroughTheFiltersThatSpellBytes(t *testing.T) {
	spelled := func(content string) [][2]string {
		return [][2]string{
			{"/Filter /ASCII85Decode", inASCII85([]byte(content))},
			{"/Filter /A85", inASCII85([]byte(content))},
			{"/Filter /ASCIIHexDecode", hex.EncodeToString([]byte(content)) + ">"},
			{"/Filter /AHx", strings.ToUpper(hex.EncodeToString([]byte(content)))},
			{"/Filter [/ASCII85Decode /FlateDecode]", inASCII85(flateStream([]byte(content)).Data)},
			{"/Filter [/ASCII85Decode /FlateDecode] /DecodeParms [null null]", inASCII85(flateStream([]byte(content)).Data)},
		}
	}
	for _, s := range spelled(printedText) {
		for name, data := range map[string][]byte{"in the page": writtenPDF([2]string{}, s), "in a form": writtenPDF(s, [2]string{"", "/Fm0 Do"})} {
			if got, unread := surveyed(t, data); len(got)+len(unread) != 0 {
				t.Errorf("%s %s: without text %v, unread %v", s[0], name, got, unread)
			}
		}
	}
	for _, s := range spelled(justImage) {
		if got, _ := surveyed(t, writtenPDF([2]string{}, s)); !slices.Equal(got, []int{0}) {
			t.Errorf("%s: a scan is not without text: %v", s[0], got)
		}
	}
}

// Of a page that can't be read whole nobody can say that it writes no text.
func TestAPageReadInPartIsNotWithoutText(t *testing.T) {
	lzw := [2]string{"/Filter /LZWDecode", "packed some other way"}
	image := [2]string{"", justImage}
	quarter := flateStream(bytes.Repeat([]byte{'\n'}, maxContent/4+1))
	large := [2]string{"/Filter /FlateDecode", string(quarter.Data)}
	for name, data := range map[string][]byte{
		"a filter that isn't read":     writtenPDF([2]string{}, lzw),
		"one stream of two":            writtenPDF([2]string{}, image, lzw),
		"a form":                       writtenPDF(lzw, [2]string{"", "/Fm0 Do"}),
		"spelled wrong":                writtenPDF([2]string{}, [2]string{"/Filter /ASCII85Decode", "{{{{"}),
		"more content than a page has": writtenPDF([2]string{}, large, large, large, large),
		"a form that draws itself":     writtenPDF([2]string{"/Resources << /XObject << /Fm0 5 0 R >> >>", "/Fm0 Do"}, [2]string{"", "/Fm0 Do"}),
	} {
		if got, unread := surveyed(t, data); len(got) != 0 || !slices.Equal(unread, []int{0}) {
			t.Errorf("%s: without text %v, unread %v", name, got, unread)
		}
	}
}

func TestAPageReadInPartIsNotRewritten(t *testing.T) {
	lzw := [2]string{"/Filter /LZWDecode", "packed some other way"}
	secret := [2]string{"", secretText}
	quarter := flateStream(bytes.Repeat([]byte{'\n'}, maxContent/4+1))
	large := [2]string{"/Filter /FlateDecode", string(quarter.Data)}
	for name, data := range map[string][]byte{
		"a filter that isn't read":     writtenPDF([2]string{}, secret, lzw),
		"more content than a page has": writtenPDF([2]string{}, secret, large, large, large, large),
	} {
		out, err := opened(t, data).WithoutHiddenText(t.Context(), 1<<20)
		if err != nil || out != nil {
			t.Errorf("%s: the document was rewritten (%v)", name, err)
		}
	}

	data := writtenPDF([2]string{}, [2]string{"/Filter /ASCII85Decode", inASCII85([]byte(printedText))}, secret)
	out, err := opened(t, data).WithoutHiddenText(t.Context(), 1<<20)
	if err != nil || out == nil {
		t.Fatalf("nothing was taken out (%v)", err)
	}
	// The page is one stream now, packed as the engine writes them.
	if got := written(t, out); !slices.Equal(got, []string{"printed"}) {
		t.Errorf("text = %q", got)
	}
}

// pagesOf is a PDF whose page tree lists kids leaves: the same page over and over,
// or as many pages that draw the same stream.
func pagesOf(kids int, same bool, content string) []byte {
	objs := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"",
		streamObj("/Filter /FlateDecode", string(flateStream([]byte(content)).Data)),
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>",
	}
	const leaf = "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Contents 3 0 R /Resources << /Font << /F1 4 0 R >> >> >>"
	objs = append(objs, leaf)
	var list []string
	for range kids {
		if !same {
			objs = append(objs, leaf)
		}
		list = append(list, fmt.Sprintf("%d 0 R", len(objs)))
	}
	objs[1] = fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", strings.Join(list, " "), kids)
	return buildPDF("", objs...)
}

// searching lowers what pages may be looked through for while a test runs.
func searching(t *testing.T, most int) {
	old := maxSearched
	maxSearched = most
	t.Cleanup(func() { maxSearched = old })
}

func TestLookingThroughPagesIsBounded(t *testing.T) {
	heavy := secretText + strings.Repeat("\n", 1<<20)

	t.Run("a page listed again is read once", func(t *testing.T) {
		searching(t, 2<<20)
		data := pagesOf(200, true, heavy)
		if without, unread := surveyed(t, data); len(without)+len(unread) != 0 {
			t.Errorf("without %v, unread %v", without, unread)
		}
		out, err := opened(t, data).WithoutHiddenText(t.Context(), 1<<22)
		if err != nil || out == nil {
			t.Fatalf("nothing was taken out (%v)", err)
		}
	})
	t.Run("all pages together", func(t *testing.T) {
		searching(t, 4<<20)
		d := opened(t, pagesOf(8, false, heavy))
		if _, _, err := d.PagesWithoutText(t.Context(), 0); !errors.Is(err, ErrTooMuchToMark) {
			t.Errorf("looking for text: err = %v", err)
		}
		if _, err := d.WithoutHiddenText(t.Context(), 1<<22); !errors.Is(err, ErrTooMuchToMark) {
			t.Errorf("leaving hidden text out: err = %v", err)
		}
	})
	t.Run("streams that fail count too", func(t *testing.T) {
		searching(t, 4<<20)
		d := opened(t, writtenPDF([2]string{}, [2]string{"/Filter /ASCII85Decode", "{{{{"}))
		if _, _, err := d.PagesWithoutText(t.Context(), 0); !errors.Is(err, ErrTooMuchToMark) {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("past the limit of the caller it stops", func(t *testing.T) {
		searching(t, 4<<20)
		without, _, err := opened(t, pagesOf(50, false, strings.Repeat("\n", 1<<19))).PagesWithoutText(t.Context(), 3)
		if err != nil || len(without) != 4 {
			t.Errorf("without = %v, err %v", without, err)
		}
	})
	t.Run("canceled", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		d := opened(t, pagesOf(2, false, secretText))
		if _, _, err := d.PagesWithoutText(ctx, 0); !errors.Is(err, context.Canceled) {
			t.Errorf("looking for text: err = %v", err)
		}
		if _, err := d.WithoutHiddenText(ctx, 1<<20); !errors.Is(err, context.Canceled) {
			t.Errorf("leaving hidden text out: err = %v", err)
		}
	})
}

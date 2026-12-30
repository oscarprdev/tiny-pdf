package pdf

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// written is the text a page writes, run by run.
func written(t *testing.T, data []byte) []string {
	t.Helper()
	d := opened(t, data)
	var out []string
	for i, pg := range d.pages() {
		rd := d.reader(t.Context())
		content, _ := rd.page(pg)
		for _, rn := range rd.render(pg, i, content).shown {
			out = append(out, rn.text)
		}
	}
	return out
}

func TestWithoutHiddenText(t *testing.T) {
	font := "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>"
	page := func(content, form string) []byte {
		return buildPDF("",
			"<< /Type /Catalog /Pages 2 0 R >>",
			"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
			"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Contents 4 0 R /Resources << /Font << /F1 5 0 R >> /XObject << /Fm0 6 0 R >> >> >>",
			streamObj("", content),
			font,
			streamObj("/Type /XObject /Subtype /Form /BBox [0 0 612 792] /Resources << /Font << /F1 5 0 R >> >>", form),
		)
	}
	for name, tt := range map[string]struct {
		content, form string
		want          []string // nil: there is nothing to take out
		left          []string
	}{
		"nothing hidden": {content: "BT /F1 24 Tf 72 700 Td (plain) Tj ET"},
		"hidden and shown": {
			content: "BT /F1 24 Tf 3 Tr 72 700 Td (secret) Tj ET BT 0 Tr 72 600 Td (plain) Tj ET",
			left:    []string{"plain"},
		},
		"the font set with the hidden text still holds": {
			content: "BT /F1 24 Tf 3 Tr (secret) ' ET BT 0 Tr 72 600 Td [(plain)] TJ ET",
			left:    []string{"plain"},
		},
		"the mode is restored with the state": {
			content: "BT /F1 24 Tf ET q 3 Tr BT 72 700 Td (secret) Tj ET Q BT 72 600 Td (plain) Tj ET",
			left:    []string{"plain"},
		},
		"inside a form": {
			content: "/Fm0 Do", form: "BT /F1 24 Tf 3 Tr 72 700 Td (secret) Tj ET",
			left: []string{},
		},
	} {
		data := page(tt.content, tt.form)
		out, err := opened(t, data).WithoutHiddenText(t.Context(), 1<<20)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if tt.left == nil {
			if out != nil {
				t.Errorf("%s: the document was rewritten", name)
			}
			continue
		}
		if out == nil {
			t.Errorf("%s: nothing was taken out", name)
			continue
		}
		if got := written(t, out); !slices.Equal(got, tt.left) {
			t.Errorf("%s: text = %q, want %q", name, got, tt.left)
		}
	}
}

// A text object that shows some of its text keeps all of it: what is shown is
// placed after what is not.
func TestUnhiddenKeepsMixedTextObjects(t *testing.T) {
	if out := unhidden([]byte("BT /F1 12 Tf 3 Tr (a) Tj 0 Tr (b) Tj ET"), false, nil); out != nil {
		t.Errorf("content = %s", out)
	}
	out := string(unhidden([]byte(`BT /F1 12 Tf 3 Tr 1 2 (x) " ET`), false, nil))
	if strings.Contains(out, "(x)") || !strings.Contains(out, "1 Tw") || !strings.Contains(out, "2 Tc") {
		t.Errorf("content = %s", out)
	}
}

func TestWithoutHiddenTextOfALayeredScan(t *testing.T) {
	scan := pictureOnly("/MediaBox [0 0 600 800]", wholePage)
	made := layered(t, scan, map[int][]byte{0: recognized(1200, 1600, word{100, 1400, 48, 200, "Hello"})})
	if got := written(t, made); !slices.Equal(got, []string{"Hello"}) {
		t.Fatalf("text = %q", got)
	}
	out, err := opened(t, made).WithoutHiddenText(t.Context(), 1<<20)
	if err != nil || out == nil {
		t.Fatalf("out = %d bytes, %v", len(out), err)
	}
	if got := written(t, out); len(got) != 0 {
		t.Errorf("text = %q", got)
	}
	d := opened(t, out)
	if r, _ := d.renderPage(d.pages()[0], 0, func(int) string { return "picture" }); len(r.placed) != 1 {
		t.Error("the picture is gone")
	}
}

// A form takes over the mode of whoever draws it.
func TestWithoutHiddenTextFollowsTheModeIntoForms(t *testing.T) {
	font := "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>"
	form := func(resources, content string) string {
		return streamObj("/Type /XObject /Subtype /Form /BBox [0 0 612 792] "+resources, content)
	}
	const own = "/Resources << /Font << /F1 4 0 R >> /XObject << /Fm1 6 0 R >> >>"
	const shows = "BT /F1 24 Tf 72 700 Td (inside) Tj ET"
	// Two pages, the second listing the forms as the first does.
	doc := func(first, second, outer, outerResources string) []byte {
		page := "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Contents %d 0 R /Resources << /Font << /F1 4 0 R >> /XObject << /Fm0 5 0 R /Fm1 6 0 R >> >> >>"
		return buildPDF("",
			"<< /Type /Catalog /Pages 2 0 R >>",
			"<< /Type /Pages /Kids [3 0 R 7 0 R] /Count 2 >>",
			fmt.Sprintf(page, 8),
			font,
			form(outerResources, outer),
			form(own, shows),
			fmt.Sprintf(page, 9),
			streamObj("", first),
			streamObj(second[:strings.Index(second, "|")], second[strings.Index(second, "|")+1:]),
		)
	}
	for name, tt := range map[string]struct {
		first, second, outer, resources string
		left                            []string // nil: there is nothing to take out
	}{
		"hidden where it is drawn":       {first: "3 Tr /Fm0 Do", outer: shows, resources: own, left: []string{}},
		"hidden by the form around it":   {first: "/Fm0 Do", outer: "3 Tr /Fm1 Do", resources: own, left: []string{}},
		"hidden two forms up":            {first: "3 Tr /Fm0 Do", outer: "/Fm1 Do", resources: own, left: []string{}},
		"in a form without resources":    {first: "3 Tr /Fm0 Do", outer: "/Fm1 Do", left: []string{}},
		"seen again on the same page":    {first: "q 3 Tr /Fm0 Do Q /Fm0 Do", outer: shows, resources: own},
		"seen on another page":           {first: "3 Tr /Fm0 Do", second: "|/Fm0 Do", outer: shows, resources: own},
		"drawn by a page not read whole": {first: "3 Tr /Fm0 Do", second: "/Filter /LZWDecode|xx", outer: shows, resources: own},
		"the mode ends with its state":   {first: "q 3 Tr Q /Fm0 Do", outer: shows, resources: own},
	} {
		if tt.second == "" {
			tt.second = "|"
		}
		out, err := opened(t, doc(tt.first, tt.second, tt.outer, tt.resources)).WithoutHiddenText(t.Context(), 1<<20)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if tt.left == nil {
			if out != nil {
				t.Errorf("%s: the document was rewritten", name)
			}
			continue
		}
		if out == nil {
			t.Errorf("%s: nothing was taken out", name)
			continue
		}
		if got := written(t, out); !slices.Equal(got, tt.left) {
			t.Errorf("%s: text = %q, want %q", name, got, tt.left)
		}
	}
}

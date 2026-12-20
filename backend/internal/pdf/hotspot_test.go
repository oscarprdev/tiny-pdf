package pdf

import (
	"bytes"
	"html"
	"regexp"
	"testing"
)

var (
	hotspotRe = regexp.MustCompile(`<rect class="ff"([^>]*)/>`)
	attrRe    = regexp.MustCompile(`([\w-]+)="([^"]*)"`)
)

// hotspots lists the clickable field rectangles of a rendered page, each as
// its attributes with the XML escaping undone.
func hotspots(svg string) []map[string]string {
	var out []map[string]string
	for _, m := range hotspotRe.FindAllStringSubmatch(svg, -1) {
		attrs := map[string]string{}
		for _, a := range attrRe.FindAllStringSubmatch(m[1], -1) {
			attrs[a[1]] = html.UnescapeString(a[2])
		}
		out = append(out, attrs)
	}
	return out
}

func hotspotsOf(t *testing.T, data []byte, page int) []map[string]string {
	t.Helper()
	pages, _ := mustOpen(t, data).Pages(nil)
	return hotspots(pages[page].SVG)
}

// Every fillable widget of the page is drawn with a rectangle that says
// which field it is and what it holds, so the page can be filled in place.
func TestPagesMarkTheFillableFields(t *testing.T) {
	for _, compressed := range []bool{false, true} {
		spots := hotspotsOf(t, Sample(compressed), 0)
		if len(spots) != 7 { // name, email, notes, newsletter, two radio buttons, country
			t.Fatalf("compressed=%v: %d hotspots: %+v", compressed, len(spots), spots)
		}
		byName := map[string][]map[string]string{}
		for _, s := range spots {
			byName[s["data-f"]] = append(byName[s["data-f"]], s)
		}

		name := byName["name"][0]
		if name["data-t"] != "text" || name["data-v"] != "Ada Lovelace" || name["data-fs"] != "12" {
			t.Errorf("name = %+v", name)
		}
		if name["x"] != "150" || name["y"] != "680" || name["width"] != "300" || name["height"] != "20" {
			t.Errorf("name box = %+v", name)
		}
		if notes := byName["notes"][0]; notes["data-ml"] != "1" || notes["data-fs"] != "10" {
			t.Errorf("notes = %+v", notes)
		}
		if box := byName["newsletter"][0]; box["data-t"] != "checkbox" || box["data-s"] != "Yes" || box["data-v"] != "Off" {
			t.Errorf("newsletter = %+v", box)
		}
		radios := byName["plan"]
		if len(radios) != 2 || radios[0]["data-s"] != "basic" || radios[1]["data-s"] != "pro" || radios[1]["data-v"] != "basic" {
			t.Errorf("plan = %+v", radios)
		}
		if c := byName["country"][0]; c["data-t"] != "choice" || c["data-o"] != `["Spain","France","Portugal","Italy"]` {
			t.Errorf("country = %+v", c)
		}
	}
}

// What was filled in is what the next render says the field holds.
func TestHotspotsFollowTheFilledValues(t *testing.T) {
	d := mustOpen(t, Sample(false))
	out, err := d.Fill(map[string]string{"name": `Grace "Amazing" <Hopper> & co`, "newsletter": "true", "plan": "pro"})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, s := range hotspotsOf(t, out, 0) {
		if s["data-f"] != "plan" || s["data-s"] == "pro" {
			got[s["data-f"]] = s["data-v"]
		}
	}
	want := map[string]string{"name": `Grace "Amazing" <Hopper> & co`, "email": "", "notes": "Edit me on the right (and watch the PDF)", "newsletter": "Yes", "plan": "pro", "country": "Spain"}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %q, want %q", k, got[k], v)
		}
	}
}

// Read-only and hidden widgets are not for filling, so they get no rectangle.
func TestHotspotsSkipReadOnlyAndHiddenFields(t *testing.T) {
	src := Sample(false)
	for _, c := range []struct{ name, from, to string }{
		{"read only", "/FT /Tx /T (email)", "/FT /Tx /Ff 1 /T (email)"},
		{"hidden", "/T (email) /V () /Rect [150 645 450 665] /P 3 0 R /F 4", "/T (email) /V () /Rect [150 645 450 665] /P 3 0 R /F 2"},
	} {
		changed := bytes.Replace(src, []byte(c.from), []byte(c.to), 1)
		if bytes.Equal(changed, src) {
			t.Fatalf("%s: the sample no longer contains %q", c.name, c.from)
		}
		spots := hotspotsOf(t, changed, 0)
		for _, s := range spots {
			if s["data-f"] == "email" {
				t.Errorf("%s: email still has a hotspot", c.name)
			}
		}
		if len(spots) != 6 {
			t.Errorf("%s: %d hotspots, want 6", c.name, len(spots))
		}
	}
}

// Signatures and other field types the app cannot fill get no rectangle.
func TestHotspotsSkipFieldsThatCannotBeFilled(t *testing.T) {
	src := Sample(false)
	src = bytes.ReplaceAll(src, []byte("/FT /Tx"), []byte("/FT /Sig"))
	src = bytes.ReplaceAll(src, []byte("/FT /Ch"), []byte("/FT /Sig"))
	spots := hotspotsOf(t, src, 0)
	if len(spots) != 3 { // the checkbox and the two radio buttons stay
		t.Fatalf("%d hotspots: %+v", len(spots), spots)
	}
}

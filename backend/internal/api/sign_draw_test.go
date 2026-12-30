package api

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"tinypdf/internal/pdf"
	"tinypdf/internal/storage"
)

// drawing is a PNG of that size, with a stroke unless it is blank.
func drawing(w, h int, blank bool) []byte {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for x := 0; !blank && x < w; x++ {
		img.SetNRGBA(x, x*h/w, color.NRGBA{0, 0, 0, 255})
	}
	var b bytes.Buffer
	png.Encode(&b, img)
	return b.Bytes()
}

func drawn(image []byte) signDrawOptions {
	return signDrawOptions{Page: 1, X: 0.5, Y: 0.8, Width: 0.3, Image: image}
}

const protectedRefusal = "This PDF is protected, so it can’t be signed here. Remove its password first."

func TestSignDrawMakesANewPDFWithTheSignature(t *testing.T) {
	c := as(t, New(testStore(t), "", signIn(t)), "dee-sign")
	id := uploaded(t, c)
	before := c.call("GET", "/api/pdfs/"+id, nil, http.StatusOK)

	out := c.tool(id, "sign-draw", drawn(drawing(200, 80, false)), http.StatusCreated)
	if len(out.Files) != 1 || out.Files[0].Name != "a-signed.pdf" {
		t.Fatalf("files = %+v", out.Files)
	}
	made := c.call("GET", "/api/pdfs/"+out.Files[0].ID, nil, http.StatusOK)
	if !bytes.HasPrefix(made, before) || !bytes.Contains(made, []byte("/TinySign1")) {
		t.Error("the signature was not added to the PDF")
	}
	if pages := c.call("GET", "/api/pdfs/"+out.Files[0].ID+"/pages", nil, http.StatusOK); !strings.Contains(string(pages), "/images/") {
		t.Error("the page does not show it")
	}
	if after := c.call("GET", "/api/pdfs/"+id, nil, http.StatusOK); !bytes.Equal(before, after) || kinds(c.history(id)) != "upload" {
		t.Error("the original changed")
	}
	if got := kinds(c.history(out.Files[0].ID)); got != "upload" {
		t.Errorf("history = %s", got)
	}

	// Another one can go on top, as there is no digital signature.
	c.tool(out.Files[0].ID, "sign-draw", drawn(drawing(200, 80, false)), http.StatusCreated)
}

func TestSignDrawRefusesWhatItCannotDraw(t *testing.T) {
	c := as(t, New(testStore(t), "", signIn(t)), "don-sign")
	id := uploaded(t, c)
	good := drawing(200, 80, false)
	at := func(page int, x, y, width float64) signDrawOptions {
		return signDrawOptions{Page: page, X: x, Y: y, Width: width, Image: good}
	}
	// Says it is huge, which is only read from the header.
	huge := drawing(2401, 1, false)
	for name, tt := range map[string]struct {
		options signDrawOptions
		want    string
	}{
		"no picture":      {drawn(nil), "Draw your signature first."},
		"a blank one":     {drawn(drawing(200, 80, true)), "Draw your signature first."},
		"not a PNG":       {drawn([]byte("GIF89a")), "has to be a PNG"},
		"cut short":       {drawn(good[:len(good)/2]), "has to be a PNG"},
		"over 1 MB":       {drawn(append(bytes.Clone(good), make([]byte, 1<<20)...)), "up to 1 MB"},
		"too wide":        {drawn(huge), "up to 2400 by 2400"},
		"too tall":        {drawn(drawing(1, 2401, false)), "up to 2400 by 2400"},
		"page 0":          {at(0, 0, 0, 0.5), "no page 0"},
		"page 2":          {at(2, 0, 0, 0.5), "no page 2"},
		"off to the left": {at(1, -0.1, 0, 0.5), "inside the page"},
		"off the bottom":  {at(1, 0, 0.99, 0.5), "inside the page"},
		"too big":         {at(1, 0, 0, 1.5), "inside the page"},
		"no width":        {at(1, 0, 0, 0), "inside the page"},
	} {
		t.Run(name, func(t *testing.T) {
			body := client{t, c.url}.call("POST", "/api/pdfs/"+id+"/tools/sign-draw", tt.options, http.StatusUnprocessableEntity)
			if !strings.Contains(string(body), tt.want) {
				t.Errorf("answer = %s", body)
			}
		})
	}
	if got := listed(c); got != 1 {
		t.Errorf("%d files", got)
	}
}

func TestSignDrawAsksBeforeBreakingASignatureAndRefusesAProtectedPDF(t *testing.T) {
	store := testStore(t)
	c := as(t, New(store, "", signIn(t)), "dot-sign")
	signed := uploadPDF(t, c, signedSample())
	options := drawn(drawing(200, 80, false))
	c.tool(signed, "sign-draw", options, http.StatusPreconditionRequired)
	c.call("POST", "/api/pdfs/"+signed+"/tools/sign-draw?signed=break", options, http.StatusCreated)

	if err := storage.PerOwner(store).Put(storage.WithOwner(t.Context(), "dot-sign"), "1-locked.pdf", protectedSample()); err != nil {
		t.Fatal(err)
	}
	if body := c.call("POST", "/api/pdfs/1-locked.pdf/tools/sign-draw", options, http.StatusUnprocessableEntity); !strings.Contains(string(body), protectedRefusal) {
		t.Errorf("answer = %s", body)
	}
}

func TestSignDrawIsOpenToGuests(t *testing.T) {
	srv := httptest.NewServer(New(testStore(t), "", signIn(t)))
	t.Cleanup(srv.Close)
	body, _ := json.Marshal(drawn(drawing(20, 10, false)))
	out := asGuest(t, srv.URL, "POST", "/api/pdfs/1-a.pdf/tools/sign-draw", body, map[string][]byte{"1-a.pdf": pdf.Sample(false)}, http.StatusOK)
	if len(out.files) == 0 {
		t.Fatalf("no file: %s", out.result)
	}
}

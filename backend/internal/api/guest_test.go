package api

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"tinypdf/internal/storage"
)

// guestAnswer is what a guest request gives back.
type guestAnswer struct {
	result  []byte
	files   map[string][]byte // made or changed, by key
	deleted []string
}

// asGuest sends one request with its files to /api/guest, without a token.
func asGuest(t *testing.T, url, method, path string, body []byte, files map[string][]byte, want int) guestAnswer {
	t.Helper()
	var b bytes.Buffer
	form := multipart.NewWriter(&b)
	form.WriteField("method", method)
	form.WriteField("path", path)
	if body != nil {
		part, _ := form.CreateFormFile("body", "blob")
		part.Write(body)
	}
	for key, data := range files {
		part, _ := form.CreateFormFile("file:"+key, "blob")
		part.Write(data)
	}
	form.Close()

	res, err := http.Post(url+"/api/guest", form.FormDataContentType(), &b)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	out := guestAnswer{files: map[string][]byte{}}
	if res.StatusCode != want {
		msg, _ := io.ReadAll(res.Body)
		t.Fatalf("guest %s %s = %d %s", method, path, res.StatusCode, msg)
	}
	if want != http.StatusOK {
		return out
	}
	_, params, _ := mime.ParseMediaType(res.Header.Get("Content-Type"))
	reader := multipart.NewReader(res.Body, params["boundary"])
	for {
		part, err := reader.NextPart()
		if err == io.EOF {
			return out
		}
		if err != nil {
			t.Fatal(err)
		}
		data, _ := io.ReadAll(part)
		switch name := part.FormName(); name {
		case "result":
			out.result = data
		case "deleted":
			json.Unmarshal(data, &out.deleted)
		default:
			out.files[strings.TrimPrefix(name, "file:")] = data
		}
	}
}

// only is the single key of files that ends in suffix.
func only(t *testing.T, files map[string][]byte, suffix string) string {
	t.Helper()
	var found []string
	for key := range files {
		if strings.HasSuffix(key, suffix) {
			found = append(found, key)
		}
	}
	if len(found) != 1 {
		t.Fatalf("want one %s file, got %q", suffix, found)
	}
	return found[0]
}

// picturePDF is a one-page PDF that draws a one pixel picture.
func picturePDF() []byte {
	var b bytes.Buffer
	objs := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 200 200] /Contents 4 0 R /Resources << /XObject << /Im0 5 0 R >> >> >>",
		"<< /Length 30 >>\nstream\nq 80 0 0 80 10 10 cm /Im0 Do Q\nendstream",
		"<< /Type /XObject /Subtype /Image /Width 1 /Height 1 /ColorSpace /DeviceGray /BitsPerComponent 8 /Length 1 >>\nstream\nA\nendstream",
	}
	b.WriteString("%PDF-1.4\n")
	var offsets []int
	for i, o := range objs {
		offsets = append(offsets, b.Len())
		b.WriteString(itoa(i+1) + " 0 obj\n" + o + "\nendobj\n")
	}
	xref := b.Len()
	b.WriteString("xref\n0 6\n0000000000 65535 f\r\n")
	for _, o := range offsets {
		b.WriteString(pad10(o) + " 00000 n\r\n")
	}
	b.WriteString("trailer\n<< /Size 6 /Root 1 0 R >>\nstartxref\n" + itoa(xref) + "\n%%EOF\n")
	return b.Bytes()
}

func TestGuestWorksOnTheirFilesAndNothingIsStored(t *testing.T) {
	store, _ := storage.NewLocal(t.TempDir())
	srv := httptest.NewServer(New(store, "", signIn(t)))
	defer srv.Close()

	up := asGuest(t, srv.URL, "POST", "/api/pdfs?name=Photo.pdf", picturePDF(), nil, http.StatusOK)
	id := only(t, up.files, ".pdf")
	if len(up.files) != 1 || !bytes.Equal(up.files[id], picturePDF()) {
		t.Fatalf("upload left %d files", len(up.files))
	}
	mine := map[string][]byte{id: up.files[id]}

	pages := asGuest(t, srv.URL, "GET", "/api/pdfs/"+id+"/pages", nil, mine, http.StatusOK)
	if body := string(pages.result); !strings.Contains(body, "data:image/png;base64,") || strings.Contains(body, "/api/") {
		t.Fatalf("pages = %s", body)
	}
	if len(pages.files) != 0 || len(pages.deleted) != 0 {
		t.Fatalf("looking at a PDF changed %d files", len(pages.files))
	}

	conv := asGuest(t, srv.URL, "POST", "/api/pdfs/"+id+"/convert?to=docx", nil, mine, http.StatusOK)
	text := only(t, conv.files, ".json")
	docID := strings.TrimSuffix(strings.TrimPrefix(text, "docs/"), ".json")
	if len(conv.files) != 2 {
		t.Fatalf("convert made %d files, want the text and the picture", len(conv.files))
	}

	exported := asGuest(t, srv.URL, "GET", "/api/docs/"+docID+"/download", nil, conv.files, http.StatusOK)
	if _, err := zip.NewReader(bytes.NewReader(exported.result), int64(len(exported.result))); err != nil {
		t.Fatalf("not a Word file: %v", err)
	}

	renamed := asGuest(t, srv.URL, "PATCH", "/api/docs/"+docID, []byte(`{"name":"Trip"}`), conv.files, http.StatusOK)
	if to := only(t, renamed.files, ".json"); !strings.HasSuffix(to, "-Trip.docx.json") || len(renamed.files) != 2 || len(renamed.deleted) != 2 {
		t.Fatalf("rename left %d files, deleted %q", len(renamed.files), renamed.deleted)
	}

	split := asGuest(t, srv.URL, "POST", "/api/pdfs/1-two.pdf/split", []byte(`{"mode":"pages"}`),
		map[string][]byte{"1-two.pdf": pagesFixture(2)}, http.StatusOK)
	if len(split.files) != 2 || len(split.deleted) != 0 {
		t.Fatalf("split made %d files", len(split.files))
	}
	split.files["1-two.pdf"] = pagesFixture(2)
	var names []string
	for key := range split.files {
		if key != "1-two.pdf" {
			names = append(names, key)
		}
	}
	sources, _ := json.Marshal(map[string][]string{"sources": names})
	merged := asGuest(t, srv.URL, "POST", "/api/pdfs/1-two.pdf/combine", sources, split.files, http.StatusOK)
	only(t, merged.files, "-merged.pdf")

	objs, err := store.List(context.Background(), "")
	if err != nil || len(objs) != 0 {
		t.Fatalf("the server stored %+v (%v)", objs, err)
	}
}

func TestGuestCannotReachTheServer(t *testing.T) {
	store, _ := storage.NewLocal(t.TempDir())
	if err := store.Put(context.Background(), "1-theirs.pdf", picturePDF()); err != nil {
		t.Fatal(err)
	}
	saver := &fakeSaver{files: map[string][]byte{}, types: map[string]string{}}
	s := New(store, "", signIn(t)).WithSaver(saver)
	srv := httptest.NewServer(s)
	defer srv.Close()

	// A stored file is not there for a guest.
	asGuest(t, srv.URL, "GET", "/api/pdfs/1-theirs.pdf", nil, nil, http.StatusNotFound)
	// Saving to the bucket is refused.
	mine := map[string][]byte{"1-a.pdf": picturePDF()}
	asGuest(t, srv.URL, "POST", "/api/pdfs/1-a.pdf/save", nil, mine, http.StatusForbidden)
	if len(saver.files) != 0 {
		t.Fatalf("reached the bucket: %v", saver.types)
	}
	// Only the file routes can be asked for.
	for _, path := range []string{"/api/me", "/api/health", "/api/guest", "/api/pdfsx", "/api/demo-login"} {
		asGuest(t, srv.URL, "GET", path, nil, nil, http.StatusBadRequest)
	}
	// A request and the slots are bounded.
	asGuest(t, srv.URL, "POST", "/api/pdfs?name=big.pdf", make([]byte, maxGuestRequest), nil, http.StatusRequestEntityTooLarge)
	for i := range guestSlots {
		s.guests.enter(fmt.Sprint(i))
	}
	asGuest(t, srv.URL, "GET", "/api/pdfs", nil, nil, http.StatusServiceUnavailable)
}

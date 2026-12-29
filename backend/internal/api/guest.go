package api

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"regexp"
	"strings"
	"time"

	"tinypdf/internal/auth"
	"tinypdf/internal/document"
	"tinypdf/internal/pdf"
	"tinypdf/internal/save"
	"tinypdf/internal/storage"
)

// A guest's files live in their browser. To work on them, the page sends the
// files a request needs along with that request, and the server runs it
// against a store in memory holding only those files (in a process of its own,
// see guestrun.go), then answers with the result and whatever changed. Nothing
// is persisted or logged, and the real storage is out of reach.
//
// POST /api/guest, multipart/form-data:
//   method, path   the request to run, under /api/pdfs or /api/docs
//   body           its body, if it has one
//   file:<key>     the stored files it reads, by their storage keys
//
// A request that fails answers its own status and error. Otherwise the answer
// is multipart/form-data: "result" (the response), a "file:<key>" for every
// file made or changed, and "deleted" (a JSON array of the keys gone).

const (
	maxGuestRequest = 64 << 20  // files and body of one request
	maxGuestMemory  = 256 << 20 // those plus everything the request makes
	maxGuestImages  = 64 << 20  // pictures written into the pages of one view
	maxGuestParts   = 10_000    // parts of one request, mostly pictures of a document
	guestSlots      = 4         // guest requests held at once
	guestDeadline   = 2 * time.Minute
)

const (
	guestTooBig = "That’s more than can be worked on without an account. Try smaller files."
	guestBusy   = "The server is busy with other files. Try again in a moment."
	guestBroken = "This file couldn’t be processed."
)

var validGuestKey = regexp.MustCompile(`^[A-Za-z0-9._/-]+$`)

type guestInput struct {
	method, path string
	body         []byte
	files        map[string][]byte
}

// guest answers POST /api/guest. It needs no sign-in. The request is only
// read here; what is in it is looked at by the runner.
func (s *Server) guest(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		fail(w, http.StatusMethodNotAllowed, "use POST")
		return
	}
	// The slot comes first, so the memory held by requests stays bounded.
	select {
	case s.guestQueue <- struct{}{}:
		defer func() { <-s.guestQueue }()
	default:
		fail(w, http.StatusServiceUnavailable, guestBusy)
		return
	}
	// A slow sender or reader must not keep the slot. Errors only mean the
	// writer has no deadlines, as in some tests.
	conn := http.NewResponseController(w)
	conn.SetReadDeadline(time.Now().Add(guestDeadline))
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxGuestRequest))
	conn.SetReadDeadline(time.Time{})
	var tooBig *http.MaxBytesError
	switch {
	case errors.As(err, &tooBig):
		fail(w, http.StatusRequestEntityTooLarge, guestTooBig)
		return
	case err != nil:
		fail(w, http.StatusBadRequest, "the request was cut short")
		return
	}

	res, err := s.guestRunner.Run(r.Context(), r.Header.Get("Content-Type"), body)
	conn.SetWriteDeadline(time.Now().Add(guestDeadline))
	w.Header().Set("Cache-Control", "no-store")
	switch {
	case errors.Is(err, errGuestBusy):
		fail(w, http.StatusServiceUnavailable, guestBusy)
	case errors.Is(err, errGuestTimeout):
		fail(w, http.StatusUnprocessableEntity, "This file took too long to work on.")
	case errors.Is(err, errGuestTooComplex):
		fail(w, http.StatusUnprocessableEntity, "This file is too complex to work on without an account.")
	case err != nil:
		fail(w, http.StatusUnprocessableEntity, guestBroken)
	default:
		w.Header().Set("Content-Type", res.ContentType)
		w.WriteHeader(res.Status)
		w.Write(res.Body)
	}
}

// runGuestJob works on one guest request, wherever it runs.
func runGuestJob(ctx context.Context, contentType string, body []byte, exporters map[string]document.Exporter) GuestReply {
	res := &buffer{header: http.Header{}, status: http.StatusOK}
	guestJob(ctx, res, contentType, body, exporters)
	return GuestReply{res.status, res.header.Get("Content-Type"), res.body.Bytes()}
}

func guestJob(ctx context.Context, w *buffer, contentType string, body []byte, exporters map[string]document.Exporter) {
	in, status, msg := readGuestInput(contentType, body)
	if status != 0 {
		fail(w, status, msg)
		return
	}
	mem := storage.NewMemory(maxGuestMemory)
	ctx = storage.WithOwner(ctx, "")
	for key, data := range in.files {
		if err := mem.Put(ctx, key, data); err != nil {
			fail(w, http.StatusRequestEntityTooLarge, guestTooBig)
			return
		}
	}
	inner, err := http.NewRequestWithContext(ctx, in.method, in.path, bytes.NewReader(in.body))
	if err != nil || !(under(inner.URL.Path, "/api/pdfs") || under(inner.URL.Path, "/api/docs")) {
		fail(w, http.StatusBadRequest, "invalid request")
		return
	}
	// A server of its own: its own locks, no real storage, no bucket, and no
	// admin mark on the request.
	throwaway := &Server{store: storage.PerOwner(mem), auth: auth.Open{}, exporters: exporters, saver: save.Off{},
		recent: map[string]recentUpload{}, isGuest: true}
	res := &buffer{header: http.Header{}, status: http.StatusOK}
	throwaway.runGuest(res, inner)

	switch {
	case mem.Full():
		fail(w, http.StatusRequestEntityTooLarge, guestTooBig)
	case res.status >= 400:
		w.Header().Set("Content-Type", res.header.Get("Content-Type"))
		w.WriteHeader(res.status)
		w.Write(res.body.Bytes())
	default:
		writeGuestResult(ctx, w, mem, in.files, res)
	}
}

// runGuest dispatches the request. A panic on a broken file answers like any
// other bad file, and is not logged: its message could quote the file.
func (s *Server) runGuest(w http.ResponseWriter, r *http.Request) {
	defer func() {
		if recover() != nil {
			fail(w, http.StatusUnprocessableEntity, guestBroken)
		}
	}()
	s.files(w, r)
}

func under(path, base string) bool { return path == base || strings.HasPrefix(path, base+"/") }

// readGuestInput reads the multipart body into memory.
func readGuestInput(contentType string, body []byte) (guestInput, int, string) {
	in := guestInput{files: map[string][]byte{}}
	kind, params, err := mime.ParseMediaType(contentType)
	if err != nil || kind != "multipart/form-data" || params["boundary"] == "" {
		return in, http.StatusBadRequest, "body must be multipart/form-data"
	}
	form := multipart.NewReader(bytes.NewReader(body), params["boundary"])
	for parts := 0; ; parts++ {
		part, err := form.NextPart()
		if err == io.EOF {
			return in, 0, ""
		}
		var data []byte
		if err == nil {
			data, err = io.ReadAll(part)
		}
		switch {
		case parts >= maxGuestParts:
			return in, http.StatusRequestEntityTooLarge, guestTooBig
		case err != nil:
			return in, http.StatusBadRequest, "the request was cut short"
		}
		switch name := part.FormName(); {
		case name == "method":
			in.method = string(data)
		case name == "path":
			in.path = string(data)
		case name == "body":
			in.body = data
		default:
			key, ok := strings.CutPrefix(name, "file:")
			if !ok || !validGuestKey.MatchString(key) {
				return in, http.StatusBadRequest, "invalid part"
			}
			in.files[key] = data
		}
	}
}

// writeGuestResult answers with the response and the difference between the
// files sent and the files the request left behind.
func writeGuestResult(ctx context.Context, w http.ResponseWriter, mem *storage.Memory, sent map[string][]byte, res *buffer) {
	objs, err := mem.List(ctx, "")
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	out := multipart.NewWriter(w)
	w.Header().Set("Content-Type", out.FormDataContentType())
	write := func(name, contentType string, data []byte) {
		h := textproto.MIMEHeader{}
		h.Set("Content-Disposition", `form-data; name="`+name+`"; filename="file"`)
		h.Set("Content-Type", contentType)
		if part, err := out.CreatePart(h); err == nil {
			part.Write(data) // an error means the guest has gone
		}
	}
	contentType := res.header.Get("Content-Type")
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	write("result", contentType, res.body.Bytes())
	left := map[string]bool{}
	for _, o := range objs {
		left[o.Key] = true
		data, err := mem.Get(ctx, o.Key)
		if before, ok := sent[o.Key]; err == nil && !(ok && bytes.Equal(before, data)) {
			write("file:"+o.Key, "application/octet-stream", data)
		}
	}
	deleted := []string{}
	for key := range sent {
		if !left[key] {
			deleted = append(deleted, key)
		}
	}
	list, _ := json.Marshal(deleted)
	out.WriteField("deleted", string(list))
	out.Close()
}

// inlineImages writes the pictures into the page itself, as a guest's PDF is
// not stored anywhere an image address could point to. Past maxGuestImages
// the rest are left blank.
func inlineImages(doc *pdf.Doc) func(int) string {
	made := map[int]string{}
	left := maxGuestImages
	return func(n int) string {
		uri, ok := made[n]
		if !ok {
			if img, mime, err := doc.Image(n); err == nil {
				uri = "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(img)
			}
			if len(uri) > left {
				uri = ""
			}
			made[n] = uri
		}
		if len(uri) > left {
			return ""
		}
		left -= len(uri)
		return uri
	}
}

// buffer collects the response of a guest request.
type buffer struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func (b *buffer) Header() http.Header         { return b.header }
func (b *buffer) Write(p []byte) (int, error) { return b.body.Write(p) }
func (b *buffer) WriteHeader(status int)      { b.status = status }

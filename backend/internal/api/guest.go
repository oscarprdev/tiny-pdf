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

	"tinypdf/internal/auth"
	"tinypdf/internal/document"
	"tinypdf/internal/native"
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
// A request to a tool that runs programs also names it in the address,
// ?tool=<id>, so it is let in and queued as what it is before it is read.
//
// A request that fails answers its own status and error. Otherwise the answer
// is multipart/form-data: "result" (the response), a "file:<key>" for every
// file made or changed, and "deleted" (a JSON array of the keys gone).

const (
	guestTooBig = "That’s more than can be worked on without an account. Try smaller files."
	guestBusy   = busy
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
	tool, runner, slots := r.URL.Query().Get("tool"), s.guestRunner, s.guests
	if tool != "" {
		t := s.toolFor(w, r.Method, tool, true)
		if t == nil {
			return
		}
		if t.native() {
			runner, slots = s.guestTools, s.guestToolIn
		}
	}
	// The slot comes first, so the memory held by requests stays bounded.
	leave, err := slots.enter(s.client(r))
	switch {
	case errors.Is(err, errCallerFull):
		fail(w, http.StatusTooManyRequests, "You already have requests running. Wait for one to finish.")
		return
	case err != nil:
		fail(w, http.StatusServiceUnavailable, guestBusy)
		return
	}
	defer leave()
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxGuestRequest))
	var tooBig *http.MaxBytesError
	switch {
	case errors.As(err, &tooBig):
		fail(w, http.StatusRequestEntityTooLarge, guestTooBig)
		return
	case err != nil:
		fail(w, http.StatusBadRequest, "the request was cut short")
		return
	}

	res, err := runner.Run(r.Context(), GuestRequest{r.Header.Get("Content-Type"), tool, body})
	switch {
	case errors.Is(err, errWorkerBusy):
		fail(w, http.StatusServiceUnavailable, guestBusy)
	case errors.Is(err, errWorkerReply):
		fail(w, http.StatusRequestEntityTooLarge, guestTooBig)
	case errors.Is(err, errWorkerTimeout):
		fail(w, http.StatusUnprocessableEntity, "This file took too long to work on.")
	case errors.Is(err, errWorkerMemory):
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
func runGuestJob(ctx context.Context, req GuestRequest, exporters map[string]document.Exporter, runner native.Runner) GuestReply {
	res := &buffer{header: http.Header{}, status: http.StatusOK}
	guestJob(ctx, res, req, exporters, runner)
	return GuestReply{res.status, res.header.Get("Content-Type"), res.body.Bytes()}
}

func guestJob(ctx context.Context, w *buffer, req GuestRequest, exporters map[string]document.Exporter, runner native.Runner) {
	in, status, msg := readGuestInput(req.ContentType, req.Body)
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
	if err != nil || !(under(inner.URL.Path, "/api/pdfs") || under(inner.URL.Path, "/api/docs") || under(inner.URL.Path, "/api/tools")) {
		fail(w, http.StatusBadRequest, "invalid request")
		return
	}
	// A server of its own: its own locks, no real storage, no bucket, and no
	// admin mark on the request.
	throwaway := &Server{store: storage.PerOwner(mem), auth: auth.Open{}, exporters: exporters, saver: save.Off{},
		recent: map[string]recentUpload{}, runner: runner, isGuest: true}
	throwaway.pdfWorker = inProcessPDF{throwaway} // this is the worker already
	throwaway.toolWorker = throwaway.pdfWorker
	// It has to be the tool it was let in for, or none that needs letting in.
	_, tool, _ := toolPath(inner)
	if t := registry[tool]; req.Tool != "" && req.Tool != tool || req.Tool == "" && t.native() && t.Access == Guests {
		fail(w, http.StatusBadRequest, "invalid request")
		return
	}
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
	s.serve(w, r)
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
	// Nothing is written before it is known that all of it fits.
	size := res.body.Len()
	left, changed := map[string]bool{}, map[string][]byte{}
	for _, o := range objs {
		left[o.Key] = true
		data, err := mem.Get(ctx, o.Key)
		if before, ok := sent[o.Key]; err == nil && !(ok && bytes.Equal(before, data)) {
			changed[o.Key] = data
			size += len(data)
		}
	}
	if size > maxGuestReply {
		fail(w, http.StatusRequestEntityTooLarge, guestTooBig)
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
	for _, o := range objs {
		if data, ok := changed[o.Key]; ok {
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

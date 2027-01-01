// Package api exposes the PDF store over a small JSON/HTTP API.
package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"tinypdf/internal/auth"
	"tinypdf/internal/document"
	"tinypdf/internal/native"
	"tinypdf/internal/pdf"
	"tinypdf/internal/save"
	"tinypdf/internal/storage"
)

const (
	busy           = "The server is busy with other files. Try again in a moment."
	uploadTooLarge = "That file is too large. The limit is 25 MB."
	cutShort       = "The upload was cut short. Try again."
)

// Version is bumped whenever the frontend needs new endpoints, so the UI
// can tell when it is talking to an older backend that is still running.
const Version = 29

var (
	validID = regexp.MustCompile(`^[0-9]+-[A-Za-z0-9._-]+\.pdf$`)
	unsafe  = regexp.MustCompile(`[^A-Za-z0-9._-]+`)
)

// File is a stored PDF as the frontend sees it.
type File struct {
	ID      string    `json:"id"`
	Name    string    `json:"name"`
	Size    int64     `json:"size"`
	Updated time.Time `json:"updated"`
}

// Server handles /api/* and optionally serves the built frontend.
type Server struct {
	store     storage.Storage
	staticDir string
	auth      auth.Verifier                // who may call /api/pdfs
	exporters map[string]document.Exporter // the formats a PDF converts to, by extension
	saver     save.Target                  // where Save puts a copy of a file
	edits     turns                        // each user's changes run one at a time
	pdfWorker PDFWorker                    // where signed-in PDF work is done

	upMu   sync.Mutex // guards recent
	recent map[string]recentUpload

	runner     native.Runner // runs the programs of the tools, see tools.go
	toolWorker PDFWorker     // where signed-in requests to tools that need one are worked on
	guestTools GuestRunner   // the same for guests

	guests      *gate       // the guest requests being held
	guestToolIn *gate       // and those to tools that need a program
	guestRunner GuestRunner // where guest requests are worked on
	isGuest     bool        // the throwaway server of a guest request, see guest.go

	guestPace    pace   // how fast a guest must send
	replyPace    pace   // how fast a reply must be read
	bodyPace     pace   // how fast a signed-in body must be sent
	bodies       *gate  // the signed-in request bodies being held
	clientHeader string // where a proxy says who is calling
}

// A file sent twice within duplicateWindow (a double click, a retried
// request) is stored once: the second upload gets the first one's id.
const duplicateWindow = 10 * time.Second

type recentUpload struct {
	owner string
	id    string
	at    time.Time
}

// New wires the server to a storage provider and a sign-in check. A nil
// verifier lets everyone in.
func New(store storage.Storage, staticDir string, verifier auth.Verifier) *Server {
	if verifier == nil {
		verifier = auth.Open{}
	}
	s := &Server{store: storage.PerOwner(store), staticDir: staticDir, auth: verifier, saver: save.Off{}, recent: map[string]recentUpload{},
		guests: newGate(guestSlots, guestSlotsPerClient), guestToolIn: newGate(guestToolSlots, guestToolSlotsPerClient), guestPace: guestBodyPace, replyPace: replyPace,
		bodyPace: bodyPace, bodies: newGate(bodySlots, bodySlotsPerUser)}
	s.guestRunner = inProcess{s}
	s.pdfWorker = inProcessPDF{s}
	s.WithTools(native.Off{}, s.pdfWorker, s.guestRunner)
	return s.WithExporters(document.Docx{})
}

// WithPDFWorker sets where the requests that open a signed-in user's PDF are
// worked on. The default is inside the server itself.
func (s *Server) WithPDFWorker(p PDFWorker) *Server {
	s.pdfWorker = p
	return s
}

// WithQuota sets how many bytes each user may keep.
func (s *Server) WithQuota(limit int64) *Server {
	s.store = storage.Limited(s.store, limit)
	return s
}

// room tells whether extra more bytes fit what the caller may keep.
func (s *Server) room(ctx context.Context, extra int) error {
	if b, ok := s.store.(storage.Budget); ok {
		return b.Room(ctx, int64(extra))
	}
	return nil
}

var errPDFTooLarge = errors.New("the PDF would be too large")

// storeFail answers for a file that could not be read or written.
func storeFail(w http.ResponseWriter, err error) {
	var full *storage.QuotaError
	switch {
	case errors.As(err, &full):
		fail(w, http.StatusInsufficientStorage, fmt.Sprintf("You’re out of storage space: each account keeps up to %d MB. Delete some files to make room.", full.Limit>>20))
	case errors.Is(err, errPDFTooLarge):
		tooLarge(w)
	default:
		failCause(w, http.StatusBadGateway, "Your files can’t be reached right now. Try again in a moment.", err)
	}
}

// failCause answers msg and keeps what went wrong for the server's log.
func failCause(w http.ResponseWriter, status int, msg string, err error) {
	if _, guest := w.(*buffer); !guest { // nothing about a guest's files is logged
		log.Printf("cause: %v", err)
	}
	fail(w, status, msg)
}

func tooLarge(w http.ResponseWriter) {
	fail(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("That would make a PDF larger than %d MB.", maxPDFSize>>20))
}

// WithGuestRunner sets where guest requests are worked on. The default is
// inside the server itself.
func (s *Server) WithGuestRunner(r GuestRunner) *Server {
	s.guestRunner = r
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	rec := &statusRecorder{ResponseWriter: w, status: 200}
	// A sender or reader that stalls is cut, see pace.go. The write deadline
	// replaces what an earlier request may have left on the connection.
	http.NewResponseController(w).SetWriteDeadline(start.Add(s.replyPace.max))
	body := s.bodyPace
	if r.URL.Path == "/api/guest" {
		body = s.guestPace
	}
	pacedRead(w, r, body)
	s.route(pacedWrite(rec, s.replyPace), r)
	if strings.HasPrefix(r.URL.Path, "/api/") {
		log.Printf("%s %s %d %s", r.Method, r.URL.Path, rec.status, time.Since(start).Round(time.Millisecond))
	}
}

func (s *Server) route(w http.ResponseWriter, r *http.Request) {
	if !strings.HasPrefix(r.URL.Path, "/api/") {
		s.static(w, r)
		return
	}
	// Every user asks for the same addresses, so no answer may stay in the
	// browser, where the next one to sign in would be given it.
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if r.URL.Path == "/api/health" {
		// auth is null when no sign-in is needed; otherwise where the UI signs in.
		reply(w, http.StatusOK, map[string]any{"version": Version, "storage": s.store.Name(), "auth": s.auth.Config(), "tools": s.offered()})
		return
	}
	if r.URL.Path == "/api/guest" {
		s.guest(w, r)
		return
	}
	docs := r.URL.Path == "/api/docs" || strings.HasPrefix(r.URL.Path, "/api/docs/")
	deleting := r.URL.Path == deleteAccountPath
	me := r.URL.Path == "/api/me" || deleting
	files := under(r.URL.Path, "/api/files")
	tools := under(r.URL.Path, "/api/tools")
	if !docs && !me && !files && !tools && !strings.HasPrefix(r.URL.Path, "/api/pdfs") {
		fail(w, http.StatusNotFound, "not found")
		return
	}
	authenticate := auth.Authenticate
	if deleting {
		authenticate = auth.AuthenticateFresh // what can't be undone takes no remembered session
	}
	sess, status, msg := authenticate(s.auth, r)
	// After a deletion neither a remembered session nor an answer from before it
	// proves anything: ask again, and only a live session opens the account's
	// files, see account.go.
	if status == 0 {
		if closing := s.edits.closing(sess.UserID); closing != 0 {
			sess, status, msg = auth.AuthenticateFresh(s.auth, r)
			if status == 0 {
				s.edits.reopen(sess.UserID, closing)
			}
		}
	}
	if status != 0 {
		fail(w, status, msg)
		return
	}
	// From here on, storage only reaches the files of this user.
	r = r.WithContext(withSession(storage.WithOwner(r.Context(), sess.UserID), sess))
	if me {
		s.me(w, r)
		return
	}
	s.serve(w, r)
}

// serve runs a request on the caller's files. A change waits its turn behind
// the caller's other changes, never behind another user's. The body is read,
// and a PDF sent in it checked, before waiting, so a slow sender or a bad file
// holds nothing up.
func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	// A body sent where none is taken is never read, as it would be held
	// without counting against any limit.
	if r.Method != http.MethodPost && r.Method != http.MethodPut && r.Method != http.MethodPatch {
		r.Body, r.ContentLength = http.NoBody, 0
	}
	// Who may not use a tool is told so before anything is read.
	var t *Tool
	if _, id, ok := toolPath(r); ok {
		if t = s.toolFor(w, r.Method, id, s.isGuest); t == nil {
			return
		}
	}
	if r.Method == http.MethodGet {
		s.run(w, r)
		return
	}
	owner, _ := storage.Owner(r.Context())
	// A body is held until the change is done, so only so many large ones, or
	// ones of unknown length, are taken.
	if s.bodies != nil && (r.ContentLength < 0 || r.ContentLength > smallBody) {
		leave, err := s.bodies.enter(owner)
		switch {
		case errors.Is(err, errCallerFull):
			fail(w, http.StatusServiceUnavailable, "You already have uploads or changes running. Wait for one to finish.")
			return
		case err != nil:
			fail(w, http.StatusServiceUnavailable, busy)
			return
		}
		defer leave()
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxUpload))
	var tooBig *http.MaxBytesError
	switch {
	case errors.As(err, &tooBig):
		fail(w, http.StatusRequestEntityTooLarge, uploadTooLarge)
		return
	case err != nil:
		fail(w, http.StatusBadRequest, cutShort)
		return
	}
	if t == nil && !s.checkSentPDF(w, r, body) {
		return
	}
	r.Body = io.NopCloser(bytes.NewReader(body))
	if t.native() {
		// It changes no file, so it doesn't hold up the caller's changes either.
		files := &inTurn{Storage: s.store, turns: &s.edits, owner: owner}
		defer files.release()
		s.toolWorker.Work(w, r, files)
		return
	}
	done, ok := s.edits.take(r.Context(), owner)
	if !ok {
		fail(w, http.StatusServiceUnavailable, busy)
		return
	}
	defer done()
	s.run(w, r)
}

// run answers a request, in a worker when it has to open a PDF.
func (s *Server) run(w http.ResponseWriter, r *http.Request) {
	if opensPDF(r) {
		s.pdfWorker.Work(w, r, s.store)
		return
	}
	s.files(w, r)
}

// opensPDF tells whether a request has a PDF to work on. The others only move
// bytes around.
func opensPDF(r *http.Request) bool {
	if under(r.URL.Path, "/api/docs") || under(r.URL.Path, "/api/files") {
		return false
	}
	if _, _, ok := toolPath(r); ok {
		return true
	}
	_, sub := pdfPath(r.URL.Path)
	parts := strings.Split(sub, "/")
	switch parts[0] {
	case "fields", "pages", "text", "cut", "merge", "combine", "split", "parts", "images":
		return true
	case "history": // history/{version}/pages, images/{n} and changes
		return len(parts) > 2 && parts[2] != "restore"
	}
	return false
}

// checkSentPDF opens the PDF an upload or a merge sends as its body.
func (s *Server) checkSentPDF(w http.ResponseWriter, r *http.Request, body []byte) bool {
	if r.Method != http.MethodPost {
		return true
	}
	path, prefix := strings.Trim(r.URL.Path, "/"), ""
	switch {
	case path == "api/pdfs":
	case strings.HasPrefix(path, "api/pdfs/") && strings.HasSuffix(path, "/merge") && r.URL.Query().Get("source") == "":
		prefix = "the PDF to add: "
	default:
		return true
	}
	if err := s.pdfWorker.Check(r.Context(), body); err != nil {
		failWork(w, prefix, err)
		return false
	}
	return true
}

// files serves /api/pdfs, /api/docs, /api/files and the tools out of the store of s.
func (s *Server) files(w http.ResponseWriter, r *http.Request) {
	if under(r.URL.Path, "/api/docs") {
		s.docs(w, r)
		return
	}
	if under(r.URL.Path, "/api/files") {
		s.madeFiles(w, r)
		return
	}
	if id, tool, ok := toolPath(r); ok {
		s.tool(w, r, id, tool)
		return
	}
	id, sub := pdfPath(r.URL.Path)
	if id != "" && !validID.MatchString(id) {
		fail(w, http.StatusBadRequest, "invalid id")
		return
	}
	switch {
	case id == "" && r.Method == http.MethodGet:
		s.list(w, r)
	case id == "" && r.Method == http.MethodPost:
		s.upload(w, r)
	case sub == "" && r.Method == http.MethodGet:
		s.download(w, r, id)
	case sub == "" && r.Method == http.MethodDelete:
		s.delete(w, r, id)
	case sub == "" && r.Method == http.MethodPatch:
		s.rename(w, r, id)
	case sub == "split" && r.Method == http.MethodPost:
		s.split(w, r, id)
	case sub == "save" && r.Method == http.MethodPost:
		if !adminOnly(w, r) {
			return
		}
		if data, ok := s.get(w, r, id); ok {
			s.saveCopy(w, r, displayName(id), "application/pdf", data)
		}
	case sub == "fields" && r.Method == http.MethodGet:
		s.fields(w, r, id)
	case sub == "fields" && r.Method == http.MethodPut:
		s.fill(w, r, id)
	case sub == "pages" && r.Method == http.MethodGet:
		s.pages(w, r, id)
	case sub == "text" && r.Method == http.MethodPost:
		s.text(w, r, id)
	case sub == "merge" && r.Method == http.MethodPost:
		s.merge(w, r, id)
	case sub == "combine" && r.Method == http.MethodPost:
		s.combine(w, r, id)
	case sub == "cut" && r.Method == http.MethodPost:
		s.cut(w, r, id)
	case strings.HasPrefix(sub, "parts/"):
		s.part(w, r, id, strings.TrimPrefix(sub, "parts/"))
	case strings.HasPrefix(sub, "images/") && r.Method == http.MethodGet:
		s.image(w, r, id, strings.TrimPrefix(sub, "images/"))
	case sub == "history" && r.Method == http.MethodGet:
		s.history(w, r, id)
	case strings.HasPrefix(sub, "history/"):
		s.historyItem(w, r, id, strings.TrimPrefix(sub, "history/"))
	default:
		fail(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *Server) list(w http.ResponseWriter, r *http.Request) {
	objs, err := s.store.List(r.Context(), "")
	if err != nil {
		storeFail(w, err)
		return
	}
	files := []File{}
	for i := len(objs) - 1; i >= 0; i-- { // newest first (ids start with a timestamp)
		if o := objs[i]; validID.MatchString(o.Key) {
			files = append(files, File{ID: o.Key, Name: displayName(o.Key), Size: o.Size, Updated: o.Updated})
		}
	}
	reply(w, http.StatusOK, files)
}

func (s *Server) upload(w http.ResponseWriter, r *http.Request) {
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxUpload))
	if err != nil {
		fail(w, http.StatusRequestEntityTooLarge, uploadTooLarge)
		return
	}
	name := cleanName(r.URL.Query().Get("name"), ".pdf")
	// The owner is part of the hash: one user is never answered with another's file.
	owner, _ := storage.Owner(r.Context())
	sum := sha256.Sum256(append([]byte(owner+"\x00"+name+"\x00"), data...))
	s.upMu.Lock()
	for k, u := range s.recent {
		if time.Since(u.at) > duplicateWindow {
			delete(s.recent, k)
		}
	}
	u, again := s.recent[string(sum[:])]
	s.upMu.Unlock()
	if again {
		reply(w, http.StatusCreated, File{ID: u.id, Name: displayName(u.id), Size: int64(len(data)), Updated: u.at})
		return
	}
	id := fmt.Sprintf("%d-%s.pdf", time.Now().UnixMilli(), name)
	// Room for the file and its first version.
	if err := s.room(r.Context(), 2*len(data)); err != nil {
		storeFail(w, err)
		return
	}
	if err := s.store.Put(r.Context(), id, data); err != nil {
		storeFail(w, err)
		return
	}
	s.upMu.Lock()
	s.recent[string(sum[:])] = recentUpload{owner, id, time.Now()}
	s.upMu.Unlock()
	s.record(r.Context(), id, nil, data, "upload", time.Now())
	reply(w, http.StatusCreated, File{ID: id, Name: displayName(id), Size: int64(len(data)), Updated: time.Now()})
}

func (s *Server) download(w http.ResponseWriter, r *http.Request, id string) {
	if data, ok := s.get(w, r, id); ok {
		servePDF(w, r, data, displayName(id))
	}
}

func servePDF(w http.ResponseWriter, r *http.Request, data []byte, filename string) {
	disposition := "inline"
	if r.URL.Query().Has("download") {
		disposition = "attachment"
	}
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", fmt.Sprintf("%s; filename=%q", disposition, filename))
	w.Write(data)
}

func (s *Server) delete(w http.ResponseWriter, r *http.Request, id string) {
	if err := s.store.Delete(r.Context(), id); err != nil && !errors.Is(err, storage.ErrNotFound) {
		storeFail(w, err)
		return
	}
	s.deleteHistory(r.Context(), id)
	owner, _ := storage.Owner(r.Context())
	s.upMu.Lock()
	for k, u := range s.recent {
		if u.owner == owner && u.id == id {
			delete(s.recent, k) // uploading the same file again is a new file
		}
	}
	s.upMu.Unlock()
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) fields(w http.ResponseWriter, r *http.Request, id string) {
	data, ok := s.get(w, r, id)
	if !ok {
		return
	}
	doc, err := pdf.Open(data)
	if err != nil {
		fail(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	reply(w, http.StatusOK, doc.Fields())
}

// fill applies {"field name": "value"} and stores the updated PDF.
func (s *Server) fill(w http.ResponseWriter, r *http.Request, id string) {
	var values map[string]string
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&values); err != nil {
		fail(w, http.StatusBadRequest, "body must be a JSON object of field name to value")
		return
	}
	data, ok := s.get(w, r, id)
	if !ok {
		return
	}
	doc, err := pdf.Open(data)
	if err != nil {
		fail(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	out, err := doc.Fill(values)
	if err != nil {
		fail(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	if len(out) != len(data) {
		if !signedOK(w, r, doc) {
			return
		}
		if err := s.commit(r.Context(), id, data, out, "edit"); err != nil {
			storeFail(w, err)
			return
		}
		if doc, err = pdf.Open(out); err != nil {
			fail(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	reply(w, http.StatusOK, doc.Fields())
}

// pages renders every page as SVG and lists the text edits made so far.
func (s *Server) pages(w http.ResponseWriter, r *http.Request, id string) {
	data, ok := s.get(w, r, id)
	if !ok {
		return
	}
	images := linkedImages("/api/pdfs/" + id)
	if s.isGuest {
		images = inlineImages
	}
	renderPages(w, data, images)
}

// linkedImages points the pictures of a page at their route under base.
func linkedImages(base string) func(*pdf.Doc) func(int) string {
	return func(*pdf.Doc) func(int) string {
		return func(n int) string { return fmt.Sprintf("%s/images/%d", base, n) }
	}
}

// renderPages replies with the pages of data; images says where each picture
// of the document is.
func renderPages(w http.ResponseWriter, data []byte, images func(*pdf.Doc) func(int) string) {
	doc, err := pdf.Open(data)
	if err != nil {
		status := http.StatusUnprocessableEntity
		if errors.Is(err, pdf.ErrEncrypted) {
			status = http.StatusLocked // the UI says so instead of showing an error
		}
		fail(w, status, err.Error())
		return
	}
	pages, edits := doc.Pages(images(doc))
	reply(w, http.StatusOK, map[string]any{"pages": pages, "edits": edits, "parts": doc.Parts()})
}

// text starts a text edit from a selection, or changes an existing one.
func (s *Server) text(w http.ResponseWriter, r *http.Request, id string) {
	var req pdf.TextRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		fail(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	data, ok := s.get(w, r, id)
	if !ok {
		return
	}
	doc, err := pdf.Open(data)
	if err != nil {
		fail(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	if !signedOK(w, r, doc) {
		return
	}
	out, edit, err := doc.EditText(req)
	if errors.Is(err, pdf.ErrStale) {
		fail(w, http.StatusConflict, err.Error())
		return
	}
	if err != nil {
		fail(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	kind := "edit"
	if req.Edit == 0 {
		kind = "" // a new edit only marks the selection; nothing visible changed
	}
	if err := s.commit(r.Context(), id, data, out, kind); err != nil {
		storeFail(w, err)
		return
	}
	reply(w, http.StatusOK, edit)
}

// cut moves a piece of a page to another place on the same page: the body
// is a pdf.PieceMove, in fractions of the page.
func (s *Server) cut(w http.ResponseWriter, r *http.Request, id string) {
	var req pdf.PieceMove
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		fail(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	s.change(w, r, id, "cut", func(d *pdf.Doc) ([]byte, error) { return d.MovePiece(req) })
}

// merge appends the pages of another PDF to the end of this one. The other
// PDF is either a stored file (?source=<id>), which stays as it is, or the
// PDF sent as the request body.
func (s *Server) merge(w http.ResponseWriter, r *http.Request, id string) {
	source := r.URL.Query().Get("source")
	if source != "" && !validID.MatchString(source) {
		fail(w, http.StatusBadRequest, "invalid source")
		return
	}
	if source == id {
		fail(w, http.StatusBadRequest, "A PDF can’t be added to itself.")
		return
	}
	var other []byte
	if source == "" {
		var err error
		if other, err = io.ReadAll(http.MaxBytesReader(w, r.Body, maxUpload)); err != nil {
			fail(w, http.StatusRequestEntityTooLarge, uploadTooLarge)
			return
		}
	}
	data, ok := s.get(w, r, id)
	if !ok {
		return
	}
	if source != "" {
		if other, ok = s.get(w, r, source); !ok {
			return
		}
	}
	doc, err := pdf.Open(data)
	if err != nil {
		fail(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	add, err := pdf.Open(other)
	if err != nil {
		fail(w, http.StatusUnprocessableEntity, "the PDF to add: "+err.Error())
		return
	}
	if !signedOK(w, r, doc, add) {
		return
	}
	otherName := displayName(source)
	if source == "" {
		otherName = strings.TrimSpace(filepath.Base(r.URL.Query().Get("name")))
		if otherName == "" || otherName == "." {
			otherName = "PDF"
		}
	}
	out, err := doc.Merge(add, displayName(id), otherName)
	if err != nil {
		fail(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	if err := s.commit(r.Context(), id, data, out, "merge"); err != nil {
		storeFail(w, err)
		return
	}
	reply(w, http.StatusOK, File{ID: id, Name: displayName(id), Size: int64(len(out)), Updated: time.Now()})
}

// part serves /api/pdfs/{id}/parts/{n}: DELETE takes the n-th PDF out of a
// merged document, POST .../move?to=k moves it to position k.
func (s *Server) part(w http.ResponseWriter, r *http.Request, id, path string) {
	num, rest, _ := strings.Cut(path, "/")
	n, err := strconv.Atoi(num)
	if err != nil || n < 0 {
		fail(w, http.StatusBadRequest, "invalid part")
		return
	}
	switch {
	case rest == "" && r.Method == http.MethodDelete:
		s.change(w, r, id, "remove", func(d *pdf.Doc) ([]byte, error) { return d.RemovePart(n) })
	case rest == "split" && r.Method == http.MethodPost:
		s.change(w, r, id, "split", func(d *pdf.Doc) ([]byte, error) { return d.SplitPart(n, displayName(id)) })
	case rest == "move" && r.Method == http.MethodPost:
		to, err := strconv.Atoi(r.URL.Query().Get("to"))
		if err != nil {
			fail(w, http.StatusBadRequest, "invalid position")
			return
		}
		s.change(w, r, id, "move", func(d *pdf.Doc) ([]byte, error) { return d.MovePart(n, to) })
	default:
		fail(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

// change applies a change to the structure of a PDF and stores the result
// as a new version of kind.
func (s *Server) change(w http.ResponseWriter, r *http.Request, id, kind string, apply func(*pdf.Doc) ([]byte, error)) {
	data, ok := s.get(w, r, id)
	if !ok {
		return
	}
	doc, err := pdf.Open(data)
	if err != nil {
		fail(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	out, err := apply(doc)
	if err != nil {
		fail(w, http.StatusUnprocessableEntity, pageFailure(err))
		return
	}
	if !bytes.Equal(out, data) {
		if !signedOK(w, r, doc) {
			return
		}
		if err := s.commit(r.Context(), id, data, out, kind); err != nil {
			storeFail(w, err)
			return
		}
	}
	reply(w, http.StatusOK, File{ID: id, Name: displayName(id), Size: int64(len(out)), Updated: time.Now()})
}

func (s *Server) image(w http.ResponseWriter, r *http.Request, id, num string) {
	if data, ok := s.get(w, r, id); ok {
		serveImage(w, data, num)
	}
}

func serveImage(w http.ResponseWriter, data []byte, num string) {
	n, err := strconv.Atoi(num)
	if err != nil {
		fail(w, http.StatusBadRequest, "invalid image")
		return
	}
	doc, err := pdf.Open(data)
	if err != nil {
		fail(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	img, mime, err := doc.Image(n)
	if err != nil {
		fail(w, http.StatusNotFound, err.Error())
		return
	}
	w.Header().Set("Content-Type", mime)
	w.Write(img)
}

// compact rewrites a file once incremental updates have piled up, so
// editing as you type does not keep growing it.
func compact(data []byte) []byte {
	if pdf.Updates(data) <= 12 {
		return data
	}
	if doc, err := pdf.Open(data); err == nil {
		return doc.Rewrite()
	}
	return data
}

// commit stores a new state of the file and records it in its history,
// unless kind is empty.
func (s *Server) commit(ctx context.Context, id string, before, after []byte, kind string) error {
	after = compact(after)
	if len(after) > maxPDFSize && len(after) > len(before) {
		return errPDFTooLarge
	}
	// Room is asked once for the new state and what history adds, so a change
	// is never saved while its version is dropped.
	now := time.Now()
	need := len(after) - len(before)
	if kind != "" {
		vers, err := s.versions(ctx, id)
		if err != nil {
			return err
		}
		switch {
		case len(vers) == 0:
			need += len(before) + len(after)
		case joinsLast(vers, kind, now):
			need += len(after) - int(vers[len(vers)-1].Size)
		default:
			need += len(after)
		}
	}
	if err := s.room(ctx, need); err != nil {
		return err
	}
	ctx = storage.Approved(ctx)
	if err := s.store.Put(ctx, id, after); err != nil {
		return err
	}
	if kind != "" {
		s.record(ctx, id, before, after, kind, now)
	}
	return nil
}

func (s *Server) get(w http.ResponseWriter, r *http.Request, key string) ([]byte, bool) {
	data, err := s.store.Get(r.Context(), key)
	if errors.Is(err, storage.ErrNotFound) {
		fail(w, http.StatusNotFound, "not found")
		return nil, false
	}
	if err != nil {
		storeFail(w, err)
		return nil, false
	}
	return data, true
}

// static serves the built frontend (a static Next.js export) when configured.
func (s *Server) static(w http.ResponseWriter, r *http.Request) {
	if s.staticDir == "" {
		http.NotFound(w, r)
		return
	}
	p := filepath.Join(s.staticDir, filepath.Clean("/"+r.URL.Path))
	// A file, or a page of the static export (/pdf is written as pdf.html,
	// a folder has its index.html).
	for _, candidate := range []string{p, p + ".html", filepath.Join(p, "index.html")} {
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			http.ServeFile(w, r, candidate)
			return
		}
	}
	// Anything else is the export's "page not found", with its status. An
	// export without one falls back to the overview.
	if page, err := os.ReadFile(filepath.Join(s.staticDir, "404.html")); err == nil {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusNotFound)
		w.Write(page)
		return
	}
	http.ServeFile(w, r, filepath.Join(s.staticDir, "index.html"))
}

func displayName(id string) string {
	if _, rest, ok := strings.Cut(id, "-"); ok {
		return rest
	}
	return id
}

func reply(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, status int, msg string) {
	_, guest := w.(*buffer) // nothing about a guest's files is logged
	if status >= 500 && !guest {
		log.Printf("error %d: %s", status, msg) // the cause shows in the server logs too
	}
	reply(w, status, map[string]string{"error": msg})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

// Unwrap lets http.ResponseController reach the connection.
func (r *statusRecorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

// WithSaver sets where Save puts a copy of a file. The default saves nothing.
func (s *Server) WithSaver(t save.Target) *Server {
	s.saver = t
	return s
}

// saveCopy saves data as name through the saver: POST .../save[?replace=1].
// A name that is taken answers 409 unless replace is asked for.
func (s *Server) saveCopy(w http.ResponseWriter, r *http.Request, name, contentType string, data []byte) {
	if !s.saver.Available() {
		fail(w, http.StatusServiceUnavailable, "Saving to the bucket isn’t set up on this server.")
		return
	}
	err := s.saver.Save(r.Context(), name, contentType, data, r.URL.Query().Has("replace"))
	switch {
	case errors.Is(err, save.ErrExists):
		fail(w, http.StatusConflict, fmt.Sprintf("“%s” is already in your bucket.", name))
	case err != nil:
		failCause(w, http.StatusBadGateway, "The copy couldn’t be saved to the bucket. Try again in a moment.", err)
	default:
		reply(w, http.StatusOK, map[string]string{"name": name})
	}
}

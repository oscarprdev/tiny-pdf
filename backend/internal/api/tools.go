package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"tinypdf/internal/native"
	"tinypdf/internal/pdf"
	"tinypdf/internal/storage"
)

// A tool makes something new out of a file: a smaller PDF, a protected one, a
// Word document. Each one lives in a file of its own and is added with
//
//	var _ = registerTool(Tool{ID: "compress", ...})
//
// so a new tool touches no shared file. What is here is the same for all of
// them: who may use it, whether its programs are installed, its limits, the
// process it runs in and where its results go. The tool only gets the bytes of
// the file, never the store, so the file it was made from stays as it is.
//
//	POST /api/pdfs/{id}/tools/{tool}    a tool, on a PDF; the body is its options as JSON
//	POST /api/pdfs/{id}/convert?to=ext  the tool "convert/ext"
//	POST /api/tools/{tool}?name=a.docx  an Upload tool; the body is its options on
//	                                    the first line ({} for none), then the file

// Access is who may use a tool. The zero value is the strict one: a tool that
// says nothing is not open to guests.
type Access int

const (
	SignedIn Access = iota // only someone signed in, or the one user of an app without sign-in
	Guests                 // everyone
)

// Tool is one tool.
type Tool struct {
	ID     string // in its address: "compress", or "convert/xlsx" for a format of Convert
	Access Access
	// Needs is the programs it runs. Without one of them the tool is not
	// available. A tool with needs has workers and time of its own, so it can't
	// hold up those that only view and edit; one without shares theirs, and has
	// to be quick.
	Needs  []native.Tool
	Limits ToolLimits
	Upload bool // it works on a file sent with the request, of any kind, instead of a stored PDF
	Raw    bool // it gets the PDF without it being opened first, because it may be encrypted
	// KeepsSigned says it deals with signed PDFs itself. Any other tool that
	// opens one is only run on it when asked to, see signed.go.
	KeepsSigned bool
	// Protected is what is said of an encrypted PDF, which the tool can't open,
	// instead of that its pages can't be read.
	Protected string
	Run       func(ctx context.Context, in *ToolInput) (*ToolResult, error)

	// serve does the whole request instead of Run. Only Word has it, from before
	// there were tools, as it makes a document and not a file: nothing here limits
	// it. Any other tool uses Run.
	serve func(s *Server, w http.ResponseWriter, r *http.Request, id string)
}

// ToolLimits is what one request to a tool may take. Zero means the usual. What
// each program may use is in native.Limits.
type ToolLimits struct {
	Time   time.Duration // the whole of Run, up to maxToolTime, or lightToolTime without Needs
	Input  int           // bytes of the file
	Pages  int           // of the PDF, unless Raw
	Files  int           // new files
	Output int           // bytes of the new files together
}

// ToolInput is what a tool works on.
type ToolInput struct {
	Name   string        // of the file, safe for a path: "report.pdf"
	Data   []byte        // the file. Don't change it in place
	Doc    *pdf.Doc      // the same, opened. nil for Upload and Raw
	Body   []byte        // the options. Not logged, so a password may be in it
	Query  url.Values    // the address is logged by others: never put a password here
	Runner native.Runner // runs the programs in Needs
}

// Options reads the options into v, a pointer to a struct. Without a body, v
// stays as it is. A small attachment, like a picture, is a []byte field, sent
// as base64.
func (in *ToolInput) Options(v any) error {
	if len(in.Body) == 0 {
		return nil
	}
	dec := json.NewDecoder(bytes.NewReader(in.Body))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return &refusal{http.StatusBadRequest, "invalid options"} // not err, which quotes them
	}
	return nil
}

// Base is the name of the file without its extension, to name new ones after.
func (in *ToolInput) Base() string { return strings.TrimSuffix(in.Name, filepath.Ext(in.Name)) }

// ToolResult is what a tool made: new files, something to tell, or both.
type ToolResult struct {
	Files []NewFile
	Ext   string // the kind of the Files when they aren't PDFs, one of fileKinds: "xlsx"
	Info  any    // sent to the page as JSON
}

// NewFile is a file to add to the caller's. Its name may leave out the extension.
type NewFile struct {
	Name string
	Data []byte
}

type refusal struct {
	status int
	msg    string
}

func (r *refusal) Error() string { return r.msg }

// Refuse is the error for something the person who asked can do differently. They
// are shown the message; of any other error they only learn that it failed.
func Refuse(format string, args ...any) error {
	return &refusal{http.StatusUnprocessableEntity, fmt.Sprintf(format, args...)}
}

var (
	registry    = map[string]*Tool{}
	validToolID = regexp.MustCompile(`^(convert/)?[a-z0-9]+(-[a-z0-9]+)*$`)
)

// registerTool adds a tool when the program starts. A mistake in it stops the
// program, and the tests, right there.
func registerTool(t Tool) bool {
	format := strings.HasPrefix(t.ID, "convert/")
	usual, most := usualToolTime, maxToolTime
	if !t.native() {
		usual, most = lightToolTime, lightToolTime
	}
	switch {
	case !validToolID.MatchString(t.ID):
		panic("tool " + t.ID + ": invalid id")
	case registry[t.ID] != nil:
		panic("tool " + t.ID + ": registered twice")
	case (t.Run == nil) == (t.serve == nil):
		panic("tool " + t.ID + ": needs one way to run")
	case t.Limits.Time > most:
		panic("tool " + t.ID + ": asks for too much time")
	case t.Upload && format:
		panic("tool " + t.ID + ": a format is made from a stored PDF")
	}
	def := func(v *int, usual int) {
		if *v <= 0 {
			*v = usual
		}
	}
	if t.Limits.Time <= 0 {
		t.Limits.Time = usual
	}
	def(&t.Limits.Input, maxPDFSize)
	def(&t.Limits.Pages, usualToolPages)
	def(&t.Limits.Files, maxSplitFiles)
	def(&t.Limits.Output, maxSplitTotal)
	registry[t.ID] = &t
	return true
}

// native tells whether the tool runs programs, and so has workers of its own.
func (t *Tool) native() bool { return t != nil && len(t.Needs) > 0 }

// time is what Run gets for the caller.
func (t *Tool) time(guest bool) time.Duration {
	switch {
	case !guest:
		return t.Limits.Time
	case t.native():
		return min(t.Limits.Time, guestToolTime)
	}
	return min(t.Limits.Time, guestLightToolTime)
}

// pdfPath reads an address under /api/pdfs: the PDF, and what is asked of it.
func pdfPath(path string) (id, sub string) {
	id, sub, _ = strings.Cut(strings.Trim(strings.TrimPrefix(path, "/api/pdfs"), "/"), "/")
	return id, sub
}

// toolPath reads which tool a request asks for, and on which PDF. It is the only
// place that does, so what is checked is always what runs.
func toolPath(r *http.Request) (pdfID, toolID string, ok bool) {
	if under(r.URL.Path, "/api/tools") {
		return "", strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/tools"), "/"), true
	}
	if !strings.HasPrefix(r.URL.Path, "/api/pdfs") {
		return "", "", false
	}
	id, sub := pdfPath(r.URL.Path)
	if sub == "convert" {
		return id, "convert/" + r.URL.Query().Get("to"), true
	}
	tool, ok := strings.CutPrefix(sub, "tools/")
	if strings.HasPrefix(tool, "convert/") {
		tool = "" // they have the address above
	}
	return id, tool, ok
}

// toolFor is the tool a request may use, or nil after answering why not. A guest
// is anyone who comes through /api/guest, signed in or not.
func (s *Server) toolFor(w http.ResponseWriter, method, id string, guest bool) *Tool {
	t := registry[id]
	switch {
	case method != http.MethodPost:
		fail(w, http.StatusMethodNotAllowed, "method not allowed")
		return nil
	case t == nil && strings.HasPrefix(id, "convert/"):
		fail(w, http.StatusBadRequest, "unknown format")
		return nil
	case t == nil:
		fail(w, http.StatusNotFound, "There is no such tool.")
		return nil
	case guest && t.Access != Guests:
		fail(w, http.StatusForbidden, "Sign in to use this tool.")
		return nil
	case !s.available(t):
		toolMissing(w)
		return nil
	}
	return t
}

func (s *Server) available(t *Tool) bool {
	for _, n := range t.Needs {
		if s.runner.Available(n) != nil {
			return false
		}
	}
	return true
}

func toolMissing(w http.ResponseWriter) {
	fail(w, http.StatusNotImplemented, "This tool isn’t available on this server.")
}

// offered tells the UI which tools there are, for GET /api/health.
func (s *Server) offered() map[string]any {
	out := map[string]any{}
	for id, t := range registry {
		out[id] = map[string]bool{"guests": t.Access == Guests, "available": s.available(t)}
	}
	return out
}

// WithTools sets what runs the programs of the tools, and where the requests to
// tools that need one are worked on. The default is that there are no programs.
func (s *Server) WithTools(runner native.Runner, signedIn PDFWorker, guests GuestRunner) *Server {
	s.runner, s.toolWorker, s.guestTools = runner, signedIn, guests
	return s
}

// tool answers a request to a tool.
func (s *Server) tool(w http.ResponseWriter, r *http.Request, id, toolID string) {
	t := s.toolFor(w, r.Method, toolID, s.isGuest)
	switch {
	case t == nil:
		return
	case t.Upload != (id == ""):
		fail(w, http.StatusNotFound, "There is no such tool.")
		return
	case !t.Upload && !validID.MatchString(id):
		fail(w, http.StatusBadRequest, "invalid id")
		return
	case t.serve != nil:
		t.serve(s, w, r, id)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxUpload))
	if err != nil {
		fail(w, http.StatusRequestEntityTooLarge, "file too large (max 25 MB)")
		return
	}
	in := &ToolInput{Query: r.URL.Query(), Runner: s.runner}
	if t.Upload {
		opts, file, ok := bytes.Cut(body, []byte("\n"))
		if !ok {
			fail(w, http.StatusBadRequest, "the body must be the options on one line, then the file")
			return
		}
		in.Name, in.Data, in.Body = safeName(in.Query.Get("name")), file, opts
	} else {
		data, ok := s.get(w, r, id)
		if !ok {
			return
		}
		in.Name, in.Data, in.Body = displayName(id), data, body
	}
	if len(in.Data) > t.Limits.Input {
		fail(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("This file is too large for this tool, which takes up to %d MB.", t.Limits.Input>>20))
		return
	}
	if !t.Upload && !t.Raw {
		if in.Doc, err = pdf.Open(in.Data); err != nil {
			msg := err.Error()
			if t.Protected != "" && errors.Is(err, pdf.ErrEncrypted) {
				msg = t.Protected
			}
			fail(w, http.StatusUnprocessableEntity, msg)
			return
		}
		if n := in.Doc.PageCount(); n > t.Limits.Pages {
			fail(w, http.StatusUnprocessableEntity, fmt.Sprintf("This PDF has %d pages, and this tool takes up to %d.", n, t.Limits.Pages))
			return
		}
		// A conversion makes no PDF, so there is no signature to lose.
		if !t.KeepsSigned && !strings.HasPrefix(t.ID, "convert/") && !signedOK(w, r, in.Doc) {
			return
		}
	}

	ctx, cancel := context.WithTimeout(r.Context(), t.time(s.isGuest))
	defer cancel()
	res, err := t.Run(ctx, in)
	if err == nil {
		err = ctx.Err()
	}
	if err == nil {
		err = t.checkResult(res)
	}
	if err != nil {
		toolFail(w, err)
		return
	}
	files := []File{}
	if res != nil && len(res.Files) > 0 {
		if res.Ext == "" {
			files, err = s.storeNew(r.Context(), res.Files)
		} else {
			files, err = s.storeOther(r.Context(), res.Ext, res.Files)
		}
		if err != nil {
			storeFail(w, err)
			return
		}
	}
	answer := map[string]any{"files": files}
	if res != nil && res.Info != nil {
		answer["info"] = res.Info
	}
	status := http.StatusOK
	if len(files) > 0 {
		status = http.StatusCreated
	}
	reply(w, status, answer)
}

func (t *Tool) checkResult(res *ToolResult) error {
	if res == nil {
		return nil
	}
	total := 0
	for _, f := range res.Files {
		if !isKind(res.Ext, f.Data) {
			return errors.New("a new file is not what it should be")
		}
		if len(f.Data) > maxPDFSize {
			return native.ErrOutput
		}
		total += len(f.Data)
	}
	if len(res.Files) > t.Limits.Files || total > t.Limits.Output {
		return native.ErrOutput
	}
	return nil
}

// toolFail answers for a tool that gave no result. What went wrong inside is not
// passed on, as it may quote the file.
func toolFail(w http.ResponseWriter, err error) {
	var refused *refusal
	switch {
	case errors.As(err, &refused):
		fail(w, refused.status, refused.msg)
	case errors.Is(err, native.ErrNotAvailable):
		toolMissing(w)
	case errors.Is(err, native.ErrTimeout), errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
		fail(w, http.StatusUnprocessableEntity, "This file took too long to work on.")
	case errors.Is(err, native.ErrMemory):
		fail(w, http.StatusUnprocessableEntity, "This file is too complex to work on.")
	case errors.Is(err, native.ErrOutput):
		fail(w, http.StatusRequestEntityTooLarge, "The result would be too large.")
	default:
		fail(w, http.StatusUnprocessableEntity, "This file couldn’t be processed.")
	}
}

// safeName is the name of a sent file, fit for a path. Its extension stays, as it
// says what the file is, also when nothing else of the name can.
func safeName(raw string) string {
	ext := strings.Trim(unsafe.ReplaceAllString(filepath.Ext(raw), "-"), "-.")
	name := cleanName(raw, filepath.Ext(raw))
	if ext == "" {
		return name
	}
	return name + "." + ext
}

// storeNew adds PDFs to the caller's files, all or none, each with its first
// version. The first gets the newest id, so a list that shows the newest first
// has them in order.
func (s *Server) storeNew(ctx context.Context, made []NewFile) ([]File, error) {
	total := 0
	for _, f := range made {
		total += len(f.Data)
	}
	// Room for the files and their first versions.
	if err := s.room(ctx, 2*total); err != nil {
		return nil, err
	}
	now := time.Now()
	files := make([]File, len(made))
	var stored []string
	for i, f := range made {
		id := fmt.Sprintf("%d-%s.pdf", now.UnixMilli()+int64(len(made)-1-i), cleanName(f.Name, ".pdf"))
		if err := s.store.Put(ctx, id, f.Data); err != nil {
			s.undo(ctx, stored)
			return nil, err
		}
		stored = append(stored, id)
		files[i] = File{ID: id, Name: displayName(id), Size: int64(len(f.Data)), Updated: now}
	}
	for i, f := range files {
		s.record(ctx, f.ID, nil, made[i].Data, "upload", time.Now())
	}
	return files, nil
}

// inTurn is the caller's files for a tool that takes a while. The caller can go
// on changing files meanwhile: the tool waits its turn only once it has
// something to store, and keeps it until it is done.
type inTurn struct {
	storage.Storage
	turns *turns
	owner string
	done  func()
}

func (t *inTurn) take(ctx context.Context) error {
	if t.done != nil {
		return nil
	}
	done, ok := t.turns.take(ctx, t.owner)
	if !ok {
		return errors.New(busy)
	}
	t.done = done
	return nil
}

func (t *inTurn) release() {
	if t.done != nil {
		t.done()
	}
}

func (t *inTurn) Room(ctx context.Context, extra int64) error {
	if err := t.take(ctx); err != nil {
		return err
	}
	if b, ok := t.Storage.(storage.Budget); ok {
		return b.Room(ctx, extra)
	}
	return nil
}

func (t *inTurn) Put(ctx context.Context, key string, data []byte) error {
	if err := t.take(ctx); err != nil {
		return err
	}
	return t.Storage.Put(ctx, key, data)
}

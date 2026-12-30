package api

import (
	"bytes"
	"context"
	"encoding/gob"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"net/url"
	"os/exec"
	"slices"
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

// A signed-in user's PDF is as untrusted as a guest's, and anyone can sign
// up. So requests that open a PDF run in a process with the same
// kind of limits, see guestrun.go. That process has no environment: it reaches
// the caller's files, and nothing else, by asking the server over its pipes.

// PDFWorkerArg starts the binary as the process that works on one signed-in
// request, see RunPDFWorker.
const PDFWorkerArg = "pdf-worker"

// PDFWorker is where signed-in PDF work is done.
type PDFWorker interface {
	// Work runs a request against the files in store and answers it.
	Work(w http.ResponseWriter, r *http.Request, store storage.Storage)
	// Check opens data as a PDF.
	Check(ctx context.Context, data []byte) error
}

// inProcessPDF works inside the server, where a crafted file can take the
// server down with it. A server open to others uses a PDFSubprocess.
type inProcessPDF struct{ s *Server }

func (p inProcessPDF) Work(w http.ResponseWriter, r *http.Request, _ storage.Storage) {
	p.s.files(w, r)
}

func (p inProcessPDF) Check(_ context.Context, data []byte) error {
	_, err := pdf.Open(data)
	return err
}

// failWork answers for work on a PDF that could not be done; prefix goes before
// the reason a PDF was refused.
func failWork(w http.ResponseWriter, prefix string, err error) {
	switch {
	case errors.Is(err, errWorkerBusy):
		fail(w, http.StatusServiceUnavailable, busy)
	case errors.Is(err, errWorkerTimeout):
		fail(w, http.StatusUnprocessableEntity, "This file took too long to work on.")
	case errors.Is(err, errWorkerMemory):
		fail(w, http.StatusUnprocessableEntity, "This file is too complex to work on.")
	case errors.Is(err, errWorkerFailed):
		fail(w, http.StatusBadGateway, "This file couldn’t be processed.")
	default:
		fail(w, http.StatusUnprocessableEntity, prefix+err.Error())
	}
}

// The messages between the server and a PDF worker, encoded with gob: the
// server sends a pdfJob, then answers each workerCall with a workerResult until
// the call that carries the reply.
type pdfJob struct {
	Check       bool // only open Body as a PDF
	Method, URL string
	Body        []byte

	time time.Duration // until it is stopped, when not the usual; not sent
}

type workerOp int

const (
	opList workerOp = iota + 1
	opGet
	opPut
	opDelete
	opRoom
	opReply
)

type workerCall struct {
	Op       workerOp
	Key      string
	Data     []byte
	Size     int64       // bytes asked room for
	Approved bool        // storage.Approved, which a context cannot carry here
	Status   int         // of the reply
	Header   http.Header // of the reply
}

type workerResult struct {
	Objects []storage.Object
	Data    []byte
	Missing bool  // storage.ErrNotFound
	Limit   int64 // of a storage.QuotaError
	Err     string
}

// PDFSubprocess does each piece of work in a new process.
type PDFSubprocess struct {
	path    string
	args    []string
	slots   chan struct{} // one per worker that may run
	owners  turns         // one worker at a time for each user
	wait    time.Duration
	timeout time.Duration
	tools   bool // for tools, which say themselves how long they may take
}

// NewPDFSubprocess runs the program at path, which must call RunPDFWorker.
func NewPDFSubprocess(path string, args ...string) *PDFSubprocess {
	return &PDFSubprocess{path: path, args: args, slots: make(chan struct{}, pdfWorkers), wait: pdfQueueWait, timeout: pdfTimeout}
}

// NewToolSubprocess is the same for requests to the tools that run programs.
func NewToolSubprocess(path string, args ...string) *PDFSubprocess {
	return &PDFSubprocess{path: path, args: args, slots: make(chan struct{}, toolWorkers), wait: toolQueueWait, timeout: maxToolTime + toolGrace, tools: true}
}

func (p *PDFSubprocess) Work(w http.ResponseWriter, r *http.Request, store storage.Storage) {
	var body []byte
	if r.Body != nil {
		var err error
		if body, err = io.ReadAll(http.MaxBytesReader(w, r.Body, maxUpload)); err != nil {
			fail(w, http.StatusRequestEntityTooLarge, "file too large (max 25 MB)")
			return
		}
	}
	target := url.URL{Path: r.URL.Path, RawQuery: r.URL.RawQuery}
	job := pdfJob{Method: r.Method, URL: target.String(), Body: body}
	if _, id, ok := toolPath(r); ok && p.tools && registry[id] != nil {
		job.time = registry[id].time(false) + toolGrace
	}
	reply, err := p.do(r.Context(), job, store)
	if err != nil {
		failWork(w, "", err)
		return
	}
	if reply.Status >= 500 {
		log.Printf("error %d: %s", reply.Status, bytes.TrimSpace(reply.Data))
	}
	for name, values := range reply.Header {
		w.Header()[name] = values
	}
	w.WriteHeader(reply.Status)
	w.Write(reply.Data)
}

func (p *PDFSubprocess) Check(ctx context.Context, data []byte) error {
	reply, err := p.do(ctx, pdfJob{Check: true, Body: data}, nil)
	if err != nil || reply.Status == http.StatusOK {
		return err
	}
	var refused struct{ Error string }
	if json.Unmarshal(reply.Data, &refused) != nil {
		return errWorkerFailed
	}
	return errors.New(refused.Error)
}

// do waits for the caller's turn and a free worker, hands it the job, serves
// what it asks of store and gives back its reply. The worker is killed when it
// takes too long or ctx ends.
func (p *PDFSubprocess) do(ctx context.Context, job pdfJob, store storage.Storage) (workerCall, error) {
	var none workerCall
	owner, _ := storage.Owner(ctx)
	wait, stop := context.WithTimeout(ctx, p.wait)
	defer stop()
	done, ok := p.owners.take(wait, owner)
	if !ok {
		return none, errWorkerBusy
	}
	defer done()
	select {
	case p.slots <- struct{}{}:
		defer func() { <-p.slots }()
	case <-wait.Done():
		return none, errWorkerBusy
	}

	limit := p.timeout
	if job.time > 0 {
		limit = min(limit, job.time)
	}
	run, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	cmd := exec.CommandContext(run, p.path, p.args...)
	cmd.Env = []string{} // empty, as nil would pass the server's own on
	cmd.SysProcAttr = ownGroup()
	cmd.WaitDelay = time.Second
	in, err := cmd.StdinPipe()
	if err != nil {
		return none, errWorkerFailed
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return none, errWorkerFailed
	}
	if err := cmd.Start(); err != nil {
		log.Printf("pdf worker: %v", err) // it did not start: nothing about the file
		return none, errWorkerFailed
	}
	files := &changes{store: store}
	reply, err := files.serve(run, gob.NewEncoder(in), gob.NewDecoder(out), job)
	if err != nil {
		cmd.Process.Kill()
	}
	in.Close()
	cmd.Wait()
	if err == nil {
		return reply, nil
	}
	reap(cmd.Process.Pid)
	files.undo(context.WithoutCancel(ctx))
	if run.Err() != nil {
		return none, errWorkerTimeout
	}
	return none, errWorkerMemory // out of memory or stack
}

// changes is what a worker has done to the files, to take it back if it is lost.
type changes struct {
	store     storage.Storage
	made      []string // files that were not there before
	overwrote bool
}

func (c *changes) serve(ctx context.Context, enc *gob.Encoder, dec *gob.Decoder, job pdfJob) (workerCall, error) {
	if err := enc.Encode(job); err != nil {
		return workerCall{}, err
	}
	for {
		var call workerCall
		if err := dec.Decode(&call); err != nil {
			return call, err
		}
		if call.Op == opReply {
			return call, nil
		}
		if err := enc.Encode(c.answer(ctx, call)); err != nil {
			return call, err
		}
	}
}

func (c *changes) answer(ctx context.Context, call workerCall) workerResult {
	var res workerResult
	var err error
	switch {
	case c.store == nil:
		err = errWorkerFailed
	case call.Op == opList:
		res.Objects, err = c.store.List(ctx, call.Key)
	case call.Op == opGet:
		res.Data, err = c.store.Get(ctx, call.Key)
	case call.Op == opPut:
		put := ctx
		if call.Approved {
			put = storage.Approved(ctx)
		}
		err = c.put(put, call.Key, call.Data)
	case call.Op == opDelete:
		err = c.store.Delete(ctx, call.Key)
	case call.Op == opRoom:
		if b, ok := c.store.(storage.Budget); ok {
			err = b.Room(ctx, call.Size)
		}
	default:
		err = errWorkerFailed
	}
	var full *storage.QuotaError
	switch {
	case errors.As(err, &full):
		res.Limit = full.Limit
	case errors.Is(err, storage.ErrNotFound):
		res.Missing = true
	case err != nil:
		res.Err = err.Error()
		log.Printf("pdf worker: %v", err)
	}
	return res
}

func (c *changes) put(ctx context.Context, key string, data []byte) error {
	objs, err := c.store.List(ctx, key)
	if err != nil {
		return err
	}
	existed := slices.ContainsFunc(objs, func(o storage.Object) bool { return o.Key == key })
	if err := c.store.Put(ctx, key, data); err != nil {
		return err
	}
	if existed {
		c.overwrote = true
	} else if !slices.Contains(c.made, key) {
		c.made = append(c.made, key)
	}
	return nil
}

// undo removes the files a lost worker had made, so a split or a conversion
// leaves nothing half done. A job that had rewritten a file made its other new
// ones to go with it (its history), so those stay.
func (c *changes) undo(ctx context.Context) {
	if c.overwrote {
		return
	}
	for _, key := range c.made {
		c.store.Delete(ctx, key)
	}
}

// remoteStore is the caller's files as a worker sees them: every call is a
// question to the server.
type remoteStore struct {
	mu  sync.Mutex
	enc *gob.Encoder
	dec *gob.Decoder
}

func (s *remoteStore) ask(call workerCall) (workerResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var res workerResult
	if err := s.enc.Encode(call); err != nil {
		return res, err
	}
	if err := s.dec.Decode(&res); err != nil {
		return res, err
	}
	switch {
	case res.Limit > 0:
		return res, &storage.QuotaError{Limit: res.Limit}
	case res.Missing:
		return res, storage.ErrNotFound
	case res.Err != "":
		return res, errors.New(res.Err)
	}
	return res, nil
}

func (s *remoteStore) Name() string { return "remote" }

func (s *remoteStore) Room(_ context.Context, extra int64) error {
	_, err := s.ask(workerCall{Op: opRoom, Size: extra})
	return err
}

func (s *remoteStore) List(_ context.Context, prefix string) ([]storage.Object, error) {
	res, err := s.ask(workerCall{Op: opList, Key: prefix})
	return res.Objects, err
}

func (s *remoteStore) Get(_ context.Context, key string) ([]byte, error) {
	res, err := s.ask(workerCall{Op: opGet, Key: key})
	return res.Data, err
}

func (s *remoteStore) Put(ctx context.Context, key string, data []byte) error {
	_, err := s.ask(workerCall{Op: opPut, Key: key, Data: data, Approved: storage.IsApproved(ctx)})
	return err
}

func (s *remoteStore) Delete(_ context.Context, key string) error {
	_, err := s.ask(workerCall{Op: opDelete, Key: key})
	return err
}

// RunPDFWorker is the whole life of a PDF worker process: it reads one job from
// in, does it, asking for files through out, sends the reply and returns the
// exit code. Using more memory than allowed ends it.
func RunPDFWorker(in io.Reader, out io.Writer) int {
	limitWorker(maxPDFWorkerMemory)
	enc, dec := gob.NewEncoder(out), gob.NewDecoder(in)
	var job pdfJob
	if dec.Decode(&job) != nil {
		return 1
	}
	res := &buffer{header: http.Header{}, status: http.StatusOK}
	doPDFJob(res, job, &remoteStore{enc: enc, dec: dec})
	if enc.Encode(workerCall{Op: opReply, Status: res.status, Header: res.header, Data: res.body.Bytes()}) != nil {
		return 1
	}
	return 0
}

func doPDFJob(w *buffer, job pdfJob, store storage.Storage) {
	// A panic on a broken file answers like any other bad file.
	defer func() {
		if recover() != nil {
			fail(w, http.StatusUnprocessableEntity, "This file couldn’t be processed.")
		}
	}()
	if job.Check {
		if _, err := pdf.Open(job.Body); err != nil {
			fail(w, http.StatusUnprocessableEntity, err.Error())
		}
		return
	}
	r, err := http.NewRequest(job.Method, job.URL, bytes.NewReader(job.Body))
	if err != nil || !(strings.HasPrefix(r.URL.Path, "/api/pdfs/") || strings.HasPrefix(r.URL.Path, "/api/tools/")) {
		fail(w, http.StatusBadRequest, "invalid request")
		return
	}
	s := &Server{store: store, auth: auth.Open{}, saver: save.Off{}, recent: map[string]recentUpload{}, runner: native.NewSandbox()}
	s.WithExporters(document.Docx{}).files(w, r)
}

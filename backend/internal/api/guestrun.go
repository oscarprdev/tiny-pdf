package api

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"os"
	"os/exec"
	"runtime/debug"
	"runtime/metrics"
	"strings"
	"time"

	"tinypdf/internal/document"
)

// A guest's file comes from anyone, and no limit inside the parser covers
// every way a few crafted bytes can cost gigabytes or hours. So the server
// hands each guest request to a process of its own, which can run out of
// memory or time, or crash, without taking anything else with it.

// GuestWorkerArg starts the binary as the process that works on one guest
// request, see GuestWorker.
const GuestWorkerArg = "guest-worker"

const (
	guestWorkers      = 2                // worker processes running at once
	guestQueueWait    = 30 * time.Second // waiting for a worker
	guestTimeout      = 30 * time.Second // working, once one has started
	maxWorkerMemory   = 512 << 20
	maxWorkerStack    = 64 << 20
	maxGuestReply     = maxGuestMemory + 32<<20
	exitTooMuchMemory = 3
)

var (
	errGuestBusy       = errors.New("no worker is free")
	errGuestTimeout    = errors.New("the request took too long")
	errGuestTooComplex = errors.New("the request needs too much to work on")
	errGuestFailed     = errors.New("the request could not be worked on")
)

// GuestReply is the answer to a guest request.
type GuestReply struct {
	Status      int
	ContentType string
	Body        []byte
}

// GuestRunner is where a guest request is worked on. body is the request's
// own, of type contentType.
type GuestRunner interface {
	Run(ctx context.Context, contentType string, body []byte) (GuestReply, error)
}

// inProcess works on the request inside the server. A crafted file can take
// the server down with it, so a server open to others uses a Subprocess.
type inProcess struct{ s *Server }

func (p inProcess) Run(ctx context.Context, contentType string, body []byte) (GuestReply, error) {
	return runGuestJob(ctx, contentType, body, p.s.exporters), nil
}

// Subprocess works on each request in a new process with an empty environment,
// so it knows nothing of the database, the bucket or sign-in.
type Subprocess struct {
	path    string
	args    []string
	workers chan struct{}
	wait    time.Duration
	timeout time.Duration
}

// NewSubprocess runs the program at path, which must call GuestWorker.
func NewSubprocess(path string, args ...string) *Subprocess {
	return &Subprocess{path: path, args: args, workers: make(chan struct{}, guestWorkers), wait: guestQueueWait, timeout: guestTimeout}
}

// Run waits for a free worker, sends it the request and reads its answer. The
// worker is killed when it takes too long or ctx ends.
func (p *Subprocess) Run(ctx context.Context, contentType string, body []byte) (GuestReply, error) {
	wait := time.NewTimer(p.wait)
	defer wait.Stop()
	select {
	case p.workers <- struct{}{}:
		defer func() { <-p.workers }()
	case <-wait.C:
		return GuestReply{}, errGuestBusy
	case <-ctx.Done():
		return GuestReply{}, errGuestBusy
	}
	ctx, cancel := context.WithTimeout(ctx, p.timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, p.path, p.args...)
	cmd.Env = []string{} // empty, as nil would pass the server's own on
	cmd.Stdin = io.MultiReader(strings.NewReader(contentType+"\n"), bytes.NewReader(body))
	out := &capped{limit: maxGuestReply}
	cmd.Stdout = out // stderr is left nil, which discards it
	cmd.WaitDelay = time.Second

	err := cmd.Run()
	var exit *exec.ExitError
	switch {
	case ctx.Err() != nil:
		return GuestReply{}, errGuestTimeout
	case out.over || errors.As(err, &exit): // out of memory or stack, or killed
		return GuestReply{}, errGuestTooComplex
	case err != nil:
		log.Printf("guest worker: %v", err) // it did not start: nothing about the file
		return GuestReply{}, errGuestFailed
	}
	return readGuestReply(&out.buf)
}

// capped collects at most limit bytes.
type capped struct {
	buf   bytes.Buffer
	limit int
	over  bool
}

func (c *capped) Write(p []byte) (int, error) {
	if c.buf.Len()+len(p) > c.limit {
		c.over = true
		return 0, errGuestTooComplex
	}
	return c.buf.Write(p)
}

// A worker answers with one line of JSON followed by the body.
type replyHeader struct {
	Status int    `json:"status"`
	Type   string `json:"type"`
}

func writeGuestReply(w io.Writer, reply GuestReply) error {
	if err := json.NewEncoder(w).Encode(replyHeader{reply.Status, reply.ContentType}); err != nil {
		return err
	}
	_, err := w.Write(reply.Body)
	return err
}

func readGuestReply(b *bytes.Buffer) (GuestReply, error) {
	line, err := b.ReadBytes('\n')
	var h replyHeader
	if err != nil || json.Unmarshal(line, &h) != nil || h.Status < 200 || h.Status > 599 {
		return GuestReply{}, errGuestFailed
	}
	return GuestReply{h.Status, h.Type, b.Bytes()}, nil
}

// GuestWorker is the whole life of a worker process: it reads one request from
// in (its content type on the first line, then its body), writes the answer to
// out and returns the exit code. Using more memory than allowed ends it.
func GuestWorker(in io.Reader, out io.Writer) int {
	debug.SetMaxStack(maxWorkerStack)
	debug.SetMemoryLimit(maxWorkerMemory / 4 * 3) // collect harder before the end
	go watchMemory(maxWorkerMemory)

	r := bufio.NewReader(in)
	contentType, err := r.ReadString('\n')
	if err != nil {
		return 1
	}
	body, err := io.ReadAll(r)
	if err != nil {
		return 1
	}
	exporters := (&Server{}).WithExporters(document.Docx{}).exporters
	reply := runGuestJob(context.Background(), strings.TrimSuffix(contentType, "\n"), body, exporters)
	if writeGuestReply(out, reply) != nil {
		return 1
	}
	return 0
}

// watchMemory ends the process when it holds more than limit bytes.
func watchMemory(limit uint64) {
	used := []metrics.Sample{{Name: "/memory/classes/total:bytes"}, {Name: "/memory/classes/heap/released:bytes"}}
	for {
		metrics.Read(used)
		if used[0].Value.Uint64()-used[1].Value.Uint64() > limit {
			os.Exit(exitTooMuchMemory)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

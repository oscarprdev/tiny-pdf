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
	"tinypdf/internal/native"
)

// A guest's file comes from anyone, and no limit inside the parser covers
// every way a few crafted bytes can cost gigabytes or hours. So the server
// hands each guest request to a process of its own, which can run out of
// memory or time, or crash, without taking anything else with it.

// GuestWorkerArg starts the binary as the process that works on one guest
// request, see GuestWorker.
const GuestWorkerArg = "guest-worker"

// The exit code of a worker that took more memory than it may.
const exitTooMuchMemory = 3

var (
	errWorkerBusy    = errors.New("no worker is free")
	errWorkerTimeout = errors.New("the request took too long")
	errWorkerMemory  = errors.New("the request needs too much to work on")
	errWorkerFailed  = errors.New("the request could not be worked on")
	errWorkerReply   = errors.New("the answer is too large to hold")
)

// GuestReply is the answer to a guest request.
type GuestReply struct {
	Status      int
	ContentType string
	Body        []byte
}

// GuestRequest is a guest request as it arrived.
type GuestRequest struct {
	ContentType string // of Body
	Tool        string // the tool it was let in for, "" for other requests
	Body        []byte
}

// GuestRunner is where a guest request is worked on.
type GuestRunner interface {
	Run(ctx context.Context, req GuestRequest) (GuestReply, error)
}

// inProcess works on the request inside the server. A crafted file can take
// the server down with it, so a server open to others uses a Subprocess.
type inProcess struct{ s *Server }

func (p inProcess) Run(ctx context.Context, req GuestRequest) (GuestReply, error) {
	return runGuestJob(ctx, req, p.s.exporters, p.s.runner), nil
}

// Subprocess works on each request in a new process with an empty environment,
// so it knows nothing of the database, the bucket or sign-in.
type Subprocess struct {
	path    string
	args    []string
	workers chan struct{}
	reply   int // the most of an answer that is held
	wait    time.Duration
	timeout time.Duration
}

// NewSubprocess runs the program at path, which must call GuestWorker.
func NewSubprocess(path string, args ...string) *Subprocess {
	return &Subprocess{path: path, args: args, workers: make(chan struct{}, guestWorkers), reply: maxGuestReply + guestReplyFraming, wait: guestQueueWait, timeout: guestTimeout}
}

// NewGuestToolSubprocess is the same for requests to the tools that run programs.
func NewGuestToolSubprocess(path string, args ...string) *Subprocess {
	return &Subprocess{path: path, args: args, workers: make(chan struct{}, guestToolWorkers), reply: maxGuestReply + guestReplyFraming, wait: toolQueueWait, timeout: guestToolTime + toolGrace}
}

// Run waits for a free worker, sends it the request and reads its answer. The
// worker is killed when it takes too long or ctx ends.
func (p *Subprocess) Run(ctx context.Context, req GuestRequest) (GuestReply, error) {
	wait := time.NewTimer(p.wait)
	defer wait.Stop()
	select {
	case p.workers <- struct{}{}:
		defer func() { <-p.workers }()
	case <-wait.C:
		return GuestReply{}, errWorkerBusy
	case <-ctx.Done():
		return GuestReply{}, errWorkerBusy
	}
	ctx, cancel := context.WithTimeout(ctx, p.timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, p.path, p.args...)
	cmd.Env = []string{} // empty, as nil would pass the server's own on
	cmd.Stdin = io.MultiReader(strings.NewReader(req.ContentType+"\n"+req.Tool+"\n"), bytes.NewReader(req.Body))
	out := &capped{limit: p.reply}
	cmd.Stdout = out // stderr is left nil, which discards it
	cmd.SysProcAttr = ownGroup()
	cmd.WaitDelay = time.Second

	err := cmd.Run()
	if err != nil && cmd.Process != nil {
		reap(cmd.Process.Pid)
	}
	var exit *exec.ExitError
	switch {
	case ctx.Err() != nil:
		return GuestReply{}, errWorkerTimeout
	case out.over:
		return GuestReply{}, errWorkerReply
	case errors.As(err, &exit): // out of memory or stack, or killed
		return GuestReply{}, errWorkerMemory
	case err != nil:
		log.Printf("guest worker: %v", err) // it did not start: nothing about the file
		return GuestReply{}, errWorkerFailed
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
		return 0, errWorkerMemory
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
		return GuestReply{}, errWorkerFailed
	}
	return GuestReply{h.Status, h.Type, b.Bytes()}, nil
}

// GuestWorker is the whole life of a worker process: it reads one request from
// in (its content type and its tool on a line each, then its body), writes the answer to
// out and returns the exit code. Using more memory than allowed ends it.
func GuestWorker(in io.Reader, out io.Writer) int {
	limitWorker(maxWorkerMemory)

	r := bufio.NewReader(in)
	contentType, err := r.ReadString('\n')
	if err != nil {
		return 1
	}
	tool, err := r.ReadString('\n')
	if err != nil {
		return 1
	}
	body, err := io.ReadAll(r)
	if err != nil {
		return 1
	}
	exporters := (&Server{}).WithExporters(document.Docx{}).exporters
	req := GuestRequest{strings.TrimSuffix(contentType, "\n"), strings.TrimSuffix(tool, "\n"), body}
	reply := runGuestJob(context.Background(), req, exporters, native.NewSandbox().WithMax(guestPrograms))
	if writeGuestReply(out, reply) != nil {
		return 1
	}
	return 0
}

// limitWorker bounds the stack and memory of this worker process.
func limitWorker(memory int64) {
	debug.SetMaxStack(maxWorkerStack)
	debug.SetMemoryLimit(memory / 4 * 3) // collect harder before the end
	go watchMemory(uint64(memory))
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

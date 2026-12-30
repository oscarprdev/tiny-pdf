package api

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"tinypdf/internal/native"
	"tinypdf/internal/pdf"
)

// The test binary stands in for the server's own when it is started as a
// worker, well behaved or not.
func TestMain(m *testing.M) {
	if code, done := native.Dispatch(os.Args); done {
		os.Exit(code)
	}
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case GuestWorkerArg:
			os.Exit(GuestWorker(os.Stdin, os.Stdout))
		case PDFWorkerArg:
			os.Exit(RunPDFWorker(os.Stdin, os.Stdout))
		case "test-program":
			testProgram(os.Args[2:])
			os.Exit(0)
		case "pdf-env", "pdf-hangs", "pdf-half-done":
			misbehave(os.Args[1])
			os.Exit(0)
		case "worker-hangs":
			time.Sleep(time.Minute)
			os.Exit(0)
		case "worker-hogs":
			go watchMemory(64 << 20)
			var held [][]byte
			for i := 0; i < 512; i++ {
				held = append(held, bytes.Repeat([]byte{1}, 1<<20))
				time.Sleep(time.Millisecond)
			}
			os.Exit(0)
		case "worker-floods":
			writeGuestReply(os.Stdout, GuestReply{Status: http.StatusOK, Body: make([]byte, 8<<20)})
			os.Exit(0)
		case "worker-env":
			writeGuestReply(os.Stdout, GuestReply{Status: http.StatusOK, Body: []byte(strings.Join(os.Environ(), "\n"))})
			os.Exit(0)
		}
	}
	os.Exit(m.Run())
}

func TestGuestJobsRunInAProcessOfTheirOwn(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://user:secret@db/tinypdf")
	worker := NewSubprocess(os.Args[0], GuestWorkerArg)
	s := New(testStore(t), "", nil).WithGuestRunner(worker)
	srv := httptest.NewServer(s)
	defer srv.Close()
	upload := func(want int) guestAnswer {
		return asGuest(t, srv.URL, "POST", "/api/pdfs?name=a.pdf", pdf.Sample(false), nil, want)
	}

	if out := upload(http.StatusOK); len(out.files) != 1 {
		t.Fatalf("files = %d, want the upload", len(out.files))
	}

	env, err := NewSubprocess(os.Args[0], "worker-env").Run(context.Background(), GuestRequest{})
	if err != nil || strings.Contains(string(env.Body), "DATABASE_URL") {
		t.Fatalf("worker environment = %q, %v", env.Body, err)
	}

	hangs := NewSubprocess(os.Args[0], "worker-hangs")
	hangs.timeout = 200 * time.Millisecond
	if _, err := hangs.Run(context.Background(), GuestRequest{}); !errors.Is(err, errWorkerTimeout) {
		t.Fatalf("hanging worker: %v", err)
	}
	hogs := NewSubprocess(os.Args[0], "worker-hogs")
	if _, err := hogs.Run(context.Background(), GuestRequest{}); !errors.Is(err, errWorkerMemory) {
		t.Fatalf("worker over its memory: %v", err)
	}

	// A lost worker is an error for that request, and the server carries on.
	s.guestRunner = hogs
	upload(http.StatusUnprocessableEntity)
	s.guestRunner = worker
	upload(http.StatusOK)
}

func TestWaitingForAWorkerDoesNotCountAgainstTheJob(t *testing.T) {
	p := NewSubprocess(os.Args[0], "worker-env")
	// Room for a slow start: a -race binary also sleeps a second on exit.
	p.wait, p.timeout = 10*time.Millisecond, 3*time.Second
	for i := 0; i < guestWorkers; i++ {
		p.workers <- struct{}{}
	}
	if _, err := p.Run(context.Background(), GuestRequest{}); !errors.Is(err, errWorkerBusy) {
		t.Fatalf("no free worker: %v", err)
	}

	// The job waits longer than it may run, and still runs.
	p.wait = 10 * time.Second
	time.AfterFunc(p.timeout+100*time.Millisecond, func() { <-p.workers })
	if _, err := p.Run(context.Background(), GuestRequest{}); err != nil {
		t.Fatalf("after waiting: %v", err)
	}
}

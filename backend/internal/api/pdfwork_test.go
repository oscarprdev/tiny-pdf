package api

import (
	"context"
	"encoding/gob"
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"tinypdf/internal/pdf"
)

// misbehave plays the workers for signed-in requests that go wrong. It speaks
// just enough of their protocol.
func misbehave(kind string) {
	dec, enc := gob.NewDecoder(os.Stdin), gob.NewEncoder(os.Stdout)
	var job pdfJob
	dec.Decode(&job)
	switch kind {
	case "pdf-env":
		enc.Encode(workerCall{Op: opReply, Status: http.StatusOK, Data: []byte(strings.Join(os.Environ(), "\n"))})
		return
	case "pdf-half-done": // stores a new file, then never finishes
		enc.Encode(workerCall{Op: opPut, Key: "1-half.pdf", Data: pdf.Sample(false)})
		var done workerResult
		dec.Decode(&done)
	}
	time.Sleep(time.Minute)
}

func TestSignedInPDFWorkRunsInALimitedProcess(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://user:secret@db/tinypdf")
	worker := NewPDFSubprocess(os.Args[0], PDFWorkerArg)
	s := New(testStore(t), "", signIn(t)).WithPDFWorker(worker)
	ana := as(t, s, "ana-worker")

	// A normal edit goes to the worker and comes back into the real store.
	id := uploaded(t, ana)
	ana.call("PUT", "/api/pdfs/"+id+"/fields", map[string]string{"name": "Linus"}, http.StatusOK)
	var fields []pdf.Field
	json.Unmarshal(ana.call("GET", "/api/pdfs/"+id+"/fields", nil, http.StatusOK), &fields)
	if len(fields) == 0 || fields[0].Value != "Linus" {
		t.Fatalf("fields after the edit = %+v", fields)
	}
	if got := kinds(ana.history(id)); got != "edit,upload" {
		t.Fatalf("history = %v, want the upload and the edit", got)
	}

	env, err := NewPDFSubprocess(os.Args[0], "pdf-env").do(context.Background(), pdfJob{}, nil)
	if err != nil || strings.Contains(string(env.Data), "DATABASE_URL") {
		t.Fatalf("worker environment = %q, %v", env.Data, err)
	}

	// Over its memory or its time the request is refused and the server carries on.
	s.pdfWorker = NewPDFSubprocess(os.Args[0], "worker-hogs")
	ana.call("GET", "/api/pdfs/"+id+"/pages", nil, http.StatusUnprocessableEntity)
	hangs := NewPDFSubprocess(os.Args[0], "pdf-hangs")
	hangs.timeout = 300 * time.Millisecond
	s.pdfWorker = hangs
	ana.call("GET", "/api/pdfs/"+id+"/pages", nil, http.StatusUnprocessableEntity)
	ana.call("GET", "/api/pdfs/"+id, nil, http.StatusOK)

	// What a lost worker had only half made does not stay.
	half := NewPDFSubprocess(os.Args[0], "pdf-half-done")
	half.timeout = time.Second
	s.pdfWorker = half
	ana.call("POST", "/api/pdfs/"+id+"/split", map[string]string{"mode": "pages"}, http.StatusUnprocessableEntity)
	if list := string(ana.call("GET", "/api/pdfs", nil, http.StatusOK)); strings.Contains(list, "1-half.pdf") {
		t.Errorf("a half made file stayed: %s", list)
	}
}

// One user with a job that never ends takes their own turn, nobody else's.
func TestPDFWorkersAreSharedBetweenUsers(t *testing.T) {
	worker := NewPDFSubprocess(os.Args[0], PDFWorkerArg)
	worker.wait = 200 * time.Millisecond
	s := New(testStore(t), "", signIn(t)).WithPDFWorker(worker)
	ana, ben := as(t, s, "ana-share"), as(t, s, "ben-share")
	anas, bens := uploaded(t, ana), uploaded(t, ben)

	done, ok := worker.owners.take(context.Background(), "ana-share")
	if !ok {
		t.Fatal("no turn")
	}
	defer done()
	ana.call("GET", "/api/pdfs/"+anas+"/fields", nil, http.StatusServiceUnavailable)
	ben.call("GET", "/api/pdfs/"+bens+"/fields", nil, http.StatusOK)
}

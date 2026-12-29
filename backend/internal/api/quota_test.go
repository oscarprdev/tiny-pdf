package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"tinypdf/internal/pdf"
	"tinypdf/internal/storage"
)

// files is how many PDFs the list shows.
func files(c client) int {
	c.t.Helper()
	var list []File
	if err := json.Unmarshal(c.call("GET", "/api/pdfs", nil, http.StatusOK), &list); err != nil {
		c.t.Fatal(err)
	}
	return len(list)
}

func upload(c client, name string, data []byte) string {
	c.t.Helper()
	var f File
	json.Unmarshal(c.call("POST", "/api/pdfs?name="+name+".pdf", data, http.StatusCreated), &f)
	return f.ID
}

func TestTheSameThingCannotBeAskedForTwice(t *testing.T) {
	s := New(testStore(t), "", signIn(t))
	ana := as(t, s, fmt.Sprintf("ana-%d", time.Now().UnixNano()))
	a, b, three := upload(ana, "a", pdf.Sample(false)), upload(ana, "b", pdf.Sample(false)), upload(ana, "three", pagesFixture(3))

	ana.call("POST", "/api/pdfs/"+three+"/split", map[string]string{"mode": "ranges", "ranges": "1, 2, 1-1"}, http.StatusBadRequest)
	ana.call("POST", "/api/pdfs/"+a+"/combine", map[string]any{"sources": []string{b, b}}, http.StatusBadRequest)
	ana.call("POST", "/api/pdfs/"+a+"/combine", map[string]any{"sources": []string{a}}, http.StatusBadRequest)
	ana.call("POST", "/api/pdfs/"+a+"/merge?source="+a, nil, http.StatusBadRequest)
	if n := files(ana); n != 3 {
		t.Errorf("%d files after refused requests, want 3", n)
	}
}

func TestWhatARequestWritesIsCapped(t *testing.T) {
	pdfSize, splitTotal := maxPDFSize, maxSplitTotal
	t.Cleanup(func() { maxPDFSize, maxSplitTotal = pdfSize, splitTotal })
	s := New(testStore(t), "", signIn(t))
	ana := as(t, s, fmt.Sprintf("ana-%d", time.Now().UnixNano()))
	sample := pdf.Sample(false)
	a, b, three := upload(ana, "a", sample), upload(ana, "b", sample), upload(ana, "three", pagesFixture(3))

	maxPDFSize = len(sample) + 100
	// Combine stops at the first PDF too many, before it reads the next one.
	ana.call("POST", "/api/pdfs/"+a+"/combine", map[string]any{"sources": []string{b, "1-gone.pdf"}}, http.StatusRequestEntityTooLarge)
	ana.call("POST", "/api/pdfs/"+a+"/merge?source="+b, nil, http.StatusRequestEntityTooLarge)
	maxPDFSize = len(sample) + 10
	ana.call("PUT", "/api/pdfs/"+a+"/fields", map[string]string{"name": "Linus"}, http.StatusRequestEntityTooLarge)
	// A file already over the cap can still be read, renamed and deleted.
	maxPDFSize = 10
	ana.call("GET", "/api/pdfs/"+a, nil, http.StatusOK)
	ana.call("PATCH", "/api/pdfs/"+b, map[string]string{"name": "renamed"}, http.StatusOK)

	maxSplitTotal = 100
	ana.call("POST", "/api/pdfs/"+three+"/split", map[string]string{"mode": "pages"}, http.StatusRequestEntityTooLarge)
	if n := files(ana); n != 3 {
		t.Errorf("%d files after refused requests, want 3", n)
	}
}

func TestEachUserHasAStorageQuota(t *testing.T) {
	sample := pdf.Sample(false)
	size := int64(len(sample)) // an upload keeps twice this: the file and its first version
	store := testStore(t)
	run := time.Now().UnixNano()

	t.Run("full", func(t *testing.T) {
		s := New(store, "", signIn(t)).WithQuota(4*size + 100) // two uploads and nothing else
		ana, ben := as(t, s, fmt.Sprintf("ana-%d", run)), as(t, s, fmt.Sprintf("ben-%d", run))
		a := upload(ana, "a", sample)
		upload(ana, "b", sample)
		if msg := string(ana.call("POST", "/api/pdfs?name=c.pdf", sample, http.StatusInsufficientStorage)); !strings.Contains(msg, "storage") {
			t.Errorf("message = %s", msg)
		}
		upload(ben, "c", sample)

		// Nothing that grows goes through, and nothing is half done.
		ana.call("PUT", "/api/pdfs/"+a+"/fields", map[string]string{"name": "Linus"}, http.StatusInsufficientStorage)
		if got := kinds(ana.history(a)); got != "upload" || strings.Contains(string(ana.call("GET", "/api/pdfs/"+a, nil, http.StatusOK)), "Linus") {
			t.Errorf("a refused edit left history %q", got)
		}
		ana.call("POST", "/api/pdfs/"+a+"/convert?to=docx", nil, http.StatusInsufficientStorage)

		// Renaming and deleting work, and deleting makes room.
		var renamed File
		json.Unmarshal(ana.call("PATCH", "/api/pdfs/"+a, map[string]string{"name": "z"}, http.StatusOK), &renamed)
		ana.call("DELETE", "/api/pdfs/"+renamed.ID, nil, http.StatusNoContent)
		upload(ana, "c", sample)
	})

	t.Run("no room for the version", func(t *testing.T) {
		s := New(store, "", signIn(t)).WithQuota(3*size + 100) // the edited file fits, its version with it does not
		ana := as(t, s, fmt.Sprintf("cleo-%d", run))
		a := upload(ana, "a", sample)
		ana.call("PUT", "/api/pdfs/"+a+"/fields", map[string]string{"name": "Linus"}, http.StatusInsufficientStorage)
		if got := kinds(ana.history(a)); got != "upload" {
			t.Errorf("history = %q", got)
		}
	})

	t.Run("already over", func(t *testing.T) {
		id := fmt.Sprintf("dan-%d", run)
		ctx := storage.WithOwner(context.Background(), id)
		doc := func(text string) []byte {
			return []byte(`{"source":"a.pdf","blocks":[{"kind":"p","runs":[{"text":"` + text + `"}]}]}`)
		}
		if err := storage.PerOwner(store).Put(ctx, "docs/1-a.docx.json", doc(strings.Repeat("x", 2000))); err != nil {
			t.Fatal(err)
		}
		ana := as(t, New(store, "", signIn(t)).WithQuota(1000), id)
		ana.call("PUT", "/api/docs/1-a.docx", doc(strings.Repeat("x", 3000)), http.StatusInsufficientStorage)
		ana.call("PUT", "/api/docs/1-a.docx", doc(strings.Repeat("x", 1500)), http.StatusOK)
		ana.call("PATCH", "/api/docs/1-a.docx", map[string]string{"name": "b"}, http.StatusOK)
		ana.call("DELETE", "/api/docs/1-b.docx", nil, http.StatusNoContent)
	})

	// Removing a PDF from a merged file shrinks it, so a user over the limit may
	// do it, and the history entry must be written too.
	for name, subprocess := range map[string]bool{"a smaller file keeps its version": false, "a smaller file keeps its version through a worker": true} {
		t.Run(name, func(t *testing.T) {
			user := fmt.Sprintf("gus-%t-%d", subprocess, run)
			ana := as(t, New(store, "", signIn(t)), user)
			a, b := upload(ana, "a", pagesFixture(1)), upload(ana, "b", pagesFixture(30))
			ana.call("POST", "/api/pdfs/"+a+"/merge?source="+b, nil, http.StatusOK)
			before := len(ana.history(a))

			s := New(store, "", signIn(t)).WithQuota(10)
			if subprocess {
				s.WithPDFWorker(NewPDFSubprocess(os.Args[0], PDFWorkerArg))
			}
			over := as(t, s, user)
			over.call("DELETE", "/api/pdfs/"+a+"/parts/1", nil, http.StatusOK)
			if got := over.history(a); len(got) != before+1 {
				t.Errorf("history = %q, want %d versions", kinds(got), before+1)
			}
		})
	}

	// Edits made close together share one version, so they need no second copy.
	t.Run("an edit that joins the last version", func(t *testing.T) {
		user := fmt.Sprintf("hal-%d", run)
		ana := as(t, New(store, "", signIn(t)), user)
		a := upload(ana, "a", sample)
		ana.call("PUT", "/api/pdfs/"+a+"/fields", map[string]string{"name": "Linus"}, http.StatusOK)
		objs, err := storage.PerOwner(store).List(storage.WithOwner(context.Background(), user), "")
		if err != nil {
			t.Fatal(err)
		}
		var used int64
		for _, o := range objs {
			used += o.Size
		}
		// Room for the few hundred bytes the edit adds, not for another copy.
		tight := as(t, New(store, "", signIn(t)).WithQuota(used+int64(len(sample))), user)
		tight.call("PUT", "/api/pdfs/"+a+"/fields", map[string]string{"name": "Lynus"}, http.StatusOK)
	})

	t.Run("requests at once", func(t *testing.T) {
		s := New(store, "", signIn(t)).WithQuota(5 * size)
		s.bodies = newGate(6, 6) // let them all race for the quota
		ana := as(t, s, fmt.Sprintf("eve-%d", run))
		var wg sync.WaitGroup
		for i := range 6 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				send(ana, "POST", fmt.Sprintf("/api/pdfs?name=%d.pdf", i), sample)
			}()
		}
		wg.Wait()
		if n := files(ana); n != 2 {
			t.Errorf("%d files fit a quota for 2", n)
		}
	})

	t.Run("through a worker", func(t *testing.T) {
		three := pagesFixture(3)
		s := New(store, "", signIn(t)).WithQuota(int64(2*len(three)) + 10).WithPDFWorker(NewPDFSubprocess(os.Args[0], PDFWorkerArg))
		ana := as(t, s, fmt.Sprintf("fay-%d", run))
		a := upload(ana, "a", three)
		ana.call("POST", "/api/pdfs/"+a+"/split", map[string]string{"mode": "pages"}, http.StatusInsufficientStorage)
		if n := files(ana); n != 1 {
			t.Errorf("%d files after a refused split, want 1", n)
		}
	})
}

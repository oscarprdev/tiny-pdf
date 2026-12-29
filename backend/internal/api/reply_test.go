package api

import (
	"bytes"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"tinypdf/internal/pdf"
)

// padded is a small PDF made as large as size by what follows its end.
func padded(size int) []byte {
	sample := pdf.Sample(false)
	return append(sample, bytes.Repeat([]byte("% pad\n"), max(0, size-len(sample))/6)...)
}

func TestTheServerHoldsLittleOfAGuestReply(t *testing.T) {
	// A 25 MB scan's pictures, as base64 inside the pages, still fit.
	if maxGuestReply > 64<<20 || maxGuestImages < maxUpload/3*4 || maxGuestImages >= maxGuestReply {
		t.Errorf("reply %d MB, pictures %d MB", maxGuestReply>>20, maxGuestImages>>20)
	}
	if maxGuestMemory > maxGuestRequest+maxGuestReply {
		t.Errorf("a guest job may hold %d MB", maxGuestMemory>>20)
	}

	t.Run("the job refuses to answer with more", func(t *testing.T) {
		defer func(was int) { maxGuestReply = was }(maxGuestReply)
		maxGuestReply = 10 << 10
		srv := httptest.NewServer(New(testStore(t), "", nil))
		defer srv.Close()
		asGuest(t, srv.URL, "POST", "/api/pdfs?name=a.pdf", padded(20<<10), nil, http.StatusRequestEntityTooLarge)
	})

	t.Run("nor does the server collect more from a worker", func(t *testing.T) {
		floods := NewSubprocess(os.Args[0], "worker-floods")
		floods.reply = 1 << 20
		srv := httptest.NewServer(New(testStore(t), "", nil).WithGuestRunner(floods))
		defer srv.Close()
		asGuest(t, srv.URL, "POST", "/api/pdfs?name=a.pdf", pdf.Sample(false), nil, http.StatusRequestEntityTooLarge)
	})
}

func TestAGuestWhoDoesNotReadIsCut(t *testing.T) {
	s := New(testStore(t), "", nil)
	s.replyPace = pace{idle: 300 * time.Millisecond, grace: 300 * time.Millisecond, minRate: 1 << 20, max: 3 * time.Second}
	answered := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(answered)
		s.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)

	// An upload is echoed back, far more than the connection buffers.
	var body bytes.Buffer
	kind := writeGuestForm(&body, "POST", "/api/pdfs?name=a.pdf", padded(16<<20))
	conn := dial(t, srv) // closed before srv, so a stuck write ends with the test
	conn.(*net.TCPConn).SetReadBuffer(4 << 10)
	fmt.Fprintf(conn, "POST /api/guest HTTP/1.1\r\nHost: tiny\r\nContent-Type: %s\r\nContent-Length: %d\r\n\r\n", kind, body.Len())
	if _, err := conn.Write(body.Bytes()); err != nil {
		t.Fatal(err)
	}
	select {
	case <-answered:
	case <-time.After(5 * time.Second):
		t.Error("the slot is still held for a reader who reads nothing")
	}
}

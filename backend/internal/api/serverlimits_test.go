package api

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"tinypdf/internal/pdf"
	"tinypdf/internal/storage"
)

// post sends a whole request and gives the answer, its body already read.
func post(t *testing.T, url string, body io.Reader, headers ...string) *http.Response {
	t.Helper()
	req, err := http.NewRequest("POST", url, body)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	res, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	io.Copy(io.Discard, res.Body)
	res.Body.Close()
	return res
}

func TestASignedInSenderMustKeepSending(t *testing.T) {
	s := New(testStore(t), "", nil)
	s.bodyPace = pace{idle: 200 * time.Millisecond, grace: 300 * time.Millisecond, minRate: 1000, max: 10 * time.Second}
	srv := httptest.NewServer(s)
	t.Cleanup(srv.Close)

	if _, err := answer(stalledPost(t, srv, "/api/pdfs?name=a.pdf", ""), 3*time.Second); err != nil {
		t.Error(err)
	}

	body := padded(16 << 10)
	slow, send := io.Pipe()
	go func() {
		step := len(body)/8 + 1
		for i := 0; i < len(body); i += step {
			time.Sleep(100 * time.Millisecond) // longer in all than idle and grace
			send.Write(body[i:min(i+step, len(body))])
		}
		send.Close()
	}()
	if res := post(t, srv.URL+"/api/pdfs?name=slow.pdf", slow); res.StatusCode != http.StatusCreated {
		t.Errorf("slow but steady: %d", res.StatusCode)
	}
}

func TestOnlySoManyBodiesAreHeldAtOnce(t *testing.T) {
	for _, tt := range []struct {
		name    string
		bodies  *gate
		holding int // uploads ana leaves open
		who     string
		want    int
	}{
		{"one user", nil, 2, "ana-bodies", http.StatusServiceUnavailable},
		{"not another's", nil, 2, "ben-bodies", http.StatusCreated},
		{"everyone together", newGate(1, 1), 1, "ben-bodies", http.StatusServiceUnavailable},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s := New(testStore(t), "", signIn(t))
			if tt.bodies != nil {
				s.bodies = tt.bodies
			}
			srv := httptest.NewServer(s)
			t.Cleanup(srv.Close)
			for range tt.holding {
				stalledPost(t, srv, "/api/pdfs?name=a.pdf", "Authorization: Bearer ana-bodies\r\n")
			}
			time.Sleep(200 * time.Millisecond) // they are in

			res := post(t, srv.URL+"/api/pdfs?name=b.pdf", bytes.NewReader(pdf.Sample(false)), "Authorization", "Bearer "+tt.who)
			if res.StatusCode != tt.want {
				t.Errorf("status = %d, want %d", res.StatusCode, tt.want)
			}
		})
	}
}

func TestAReplyNobodyReadsIsDropped(t *testing.T) {
	store := testStore(t)
	const id = "1-big.pdf"
	ctx := storage.WithOwner(context.Background(), "")
	if err := storage.PerOwner(store).Put(ctx, id, padded(16<<20)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { storage.PerOwner(store).Delete(ctx, id) })
	s := New(store, "", nil)
	s.replyPace = pace{idle: 300 * time.Millisecond, grace: 300 * time.Millisecond, minRate: 1 << 20, max: 3 * time.Second}
	answered := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(answered)
		s.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)

	conn := dial(t, srv)
	conn.(*net.TCPConn).SetReadBuffer(4 << 10)
	fmt.Fprintf(conn, "GET /api/pdfs/%s HTTP/1.1\r\nHost: tiny\r\n\r\n", id)
	select {
	case <-answered:
	case <-time.After(5 * time.Second):
		t.Error("still writing to a reader who reads nothing")
	}
}

type demoStub struct{}

func (demoStub) Available() bool                                { return true }
func (demoStub) Email() string                                  { return "demo@example.com" }
func (demoStub) SignIn(context.Context, string) (string, error) { return "token", nil }

func TestTheDemoAccountIsHandedOutSlowly(t *testing.T) {
	login := func(srv *httptest.Server, from string) *http.Response {
		return post(t, srv.URL+"/api/demo-login", nil, "X-Real-IP", from)
	}

	t.Run("to one caller", func(t *testing.T) {
		srv := httptest.NewServer(New(testStore(t), "", nil).WithDemo(demoStub{}).WithClientIPHeader("X-Real-IP"))
		defer srv.Close()
		for i := range 5 {
			if res := login(srv, "10.0.0.1"); res.StatusCode != http.StatusOK {
				t.Fatalf("sign-in %d: %d", i+1, res.StatusCode)
			}
		}
		res := login(srv, "10.0.0.1")
		if res.StatusCode != http.StatusTooManyRequests || res.Header.Get("Retry-After") == "" {
			t.Errorf("sixth: %d, Retry-After %q", res.StatusCode, res.Header.Get("Retry-After"))
		}
		if res := login(srv, "10.0.0.2"); res.StatusCode != http.StatusOK {
			t.Errorf("another caller: %d", res.StatusCode)
		}
	})

	t.Run("in all, whatever address each call claims", func(t *testing.T) {
		s := New(testStore(t), "", nil).WithDemo(demoStub{}).WithClientIPHeader("X-Real-IP")
		s.demoRate = newRate(3, 2, 500*time.Millisecond)
		srv := httptest.NewServer(s)
		defer srv.Close()
		var got []int
		for i := range 4 {
			got = append(got, login(srv, fmt.Sprintf("10.0.1.%d", i)).StatusCode)
		}
		if fmt.Sprint(got) != "[200 200 200 429]" {
			t.Errorf("statuses = %v", got)
		}
		time.Sleep(600 * time.Millisecond)
		if res := login(srv, "10.0.1.9"); res.StatusCode != http.StatusOK {
			t.Errorf("in the next window: %d", res.StatusCode)
		}
	})
}

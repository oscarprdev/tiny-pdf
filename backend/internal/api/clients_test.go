package api

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"tinypdf/internal/pdf"
)

// dial opens a connection to srv that is closed when the test ends.
func dial(t *testing.T, srv *httptest.Server) net.Conn {
	t.Helper()
	conn, err := net.Dial("tcp", srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	return conn
}

// stalledPost sends the headers of a POST and the first bytes of its body, and
// then nothing.
func stalledPost(t *testing.T, srv *httptest.Server, path, headers string) net.Conn {
	t.Helper()
	return stalled(t, srv, "POST", path, 100000, headers)
}

// stalled is a request of any method that declares length bytes and sends three.
func stalled(t *testing.T, srv *httptest.Server, method, path string, length int, headers string) net.Conn {
	t.Helper()
	conn := dial(t, srv)
	fmt.Fprintf(conn, "%s %s HTTP/1.1\r\nHost: tiny\r\nContent-Length: %d\r\n%s\r\nabc", method, path, length, headers)
	return conn
}

// answer waits for the server to answer on conn and gives the status, 0 when it
// only hung up.
func answer(conn net.Conn, within time.Duration) (int, error) {
	conn.SetReadDeadline(time.Now().Add(within))
	res, err := http.ReadResponse(bufio.NewReader(conn), nil)
	if errors.Is(err, os.ErrDeadlineExceeded) {
		return 0, errors.New("the server is still waiting")
	}
	if err != nil {
		return 0, nil
	}
	res.Body.Close()
	return res.StatusCode, nil
}

// writeGuestForm writes the body of a guest request into b and gives its type.
func writeGuestForm(b *bytes.Buffer, method, path string, body []byte, pad ...[]byte) string {
	form := multipart.NewWriter(b)
	form.WriteField("method", method)
	form.WriteField("path", path)
	part, _ := form.CreateFormFile("body", "blob")
	part.Write(body)
	for i, data := range pad {
		part, _ = form.CreateFormFile(fmt.Sprintf("file:docs/pad%d.json", i), "blob")
		part.Write(data)
	}
	form.Close()
	return form.FormDataContentType()
}

func guestUpload(pad int) ([]byte, string) {
	var b bytes.Buffer
	kind := writeGuestForm(&b, "POST", "/api/pdfs?name=a.pdf", pdf.Sample(false), make([]byte, pad))
	return b.Bytes(), kind
}

func TestAGuestWhoStallsOrTricklesIsCut(t *testing.T) {
	s := New(testStore(t), "", nil)
	s.guestPace = pace{idle: 200 * time.Millisecond, grace: 300 * time.Millisecond, minRate: 1000, max: 10 * time.Second}
	srv := httptest.NewServer(s)
	t.Cleanup(srv.Close)

	t.Run("silence", func(t *testing.T) {
		if _, err := answer(stalledPost(t, srv, "/api/guest", ""), 3*time.Second); err != nil {
			t.Error(err)
		}
	})

	t.Run("a trickle", func(t *testing.T) {
		conn := stalledPost(t, srv, "/api/guest", "")
		stop, done := make(chan struct{}), make(chan struct{})
		defer func() { close(stop); <-done }()
		go func() {
			defer close(done)
			for {
				select {
				case <-stop:
					return
				case <-time.After(50 * time.Millisecond):
					if _, err := conn.Write([]byte("a")); err != nil {
						return
					}
				}
			}
		}()
		if _, err := answer(conn, 3*time.Second); err != nil {
			t.Error(err)
		}
	})

	t.Run("slow but steady gets through", func(t *testing.T) {
		body, kind := guestUpload(16 << 10)
		slow, send := io.Pipe()
		go func() {
			step := len(body)/8 + 1
			for i := 0; i < len(body); i += step {
				time.Sleep(100 * time.Millisecond) // longer in all than idle and grace
				send.Write(body[i:min(i+step, len(body))])
			}
			send.Close()
		}()
		res, err := (&http.Client{Timeout: 5 * time.Second}).Post(srv.URL+"/api/guest", kind, slow)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != http.StatusOK {
			t.Errorf("status = %d", res.StatusCode)
		}
	})
}

func TestOneClientCannotHoldEveryGuestSlot(t *testing.T) {
	for _, tt := range []struct{ name, header string }{
		{"behind a proxy", "X-Real-IP"},
		{"reached directly, whatever the caller claims", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(New(testStore(t), "", nil).WithClientIPHeader(tt.header))
			t.Cleanup(srv.Close)
			for range 2 {
				stalledPost(t, srv, "/api/guest", "X-Real-IP: 10.0.0.1\r\n")
			}
			time.Sleep(200 * time.Millisecond) // both are in

			status := func(headers ...string) int {
				body, kind := guestUpload(0)
				req, _ := http.NewRequest("POST", srv.URL+"/api/guest", bytes.NewReader(body))
				req.Header.Set("Content-Type", kind)
				for _, v := range headers {
					req.Header.Add("X-Real-IP", v)
				}
				res, err := (&http.Client{Timeout: 3 * time.Second}).Do(req)
				if err != nil {
					t.Fatal(err)
				}
				res.Body.Close()
				return res.StatusCode
			}
			if got := status("10.0.0.1"); got != http.StatusTooManyRequests {
				t.Errorf("a third from the same client: %d", got)
			}
			// A value the caller sends first doesn't hide the one the proxy adds.
			if got := status("192.0.2.7", "10.0.0.1"); got != http.StatusTooManyRequests {
				t.Errorf("with a made-up address first: %d", got)
			}
			other, want := status("10.0.0.2"), http.StatusOK
			if tt.header == "" {
				want = http.StatusTooManyRequests
			}
			if other != want {
				t.Errorf("another address: %d, want %d", other, want)
			}
		})
	}
}

func TestClientAddress(t *testing.T) {
	for _, tt := range []struct {
		name, header, remote string
		sent                 []string
		want                 string
	}{
		{"the connection", "", "192.0.2.1:5000", nil, "192.0.2.1"},
		{"a header nobody asked for", "", "192.0.2.1:5000", []string{"10.0.0.1"}, "192.0.2.1"},
		{"the proxy's header", "X-Real-IP", "192.0.2.1:5000", []string{"10.0.0.1"}, "10.0.0.1"},
		{"the last of several", "X-Forwarded-For", "192.0.2.1:5000", []string{"1.1.1.1", "2.2.2.2, 10.0.0.1"}, "10.0.0.1"},
		{"no address in it", "X-Real-IP", "192.0.2.1:5000", []string{strings.Repeat("x", 100)}, "192.0.2.1"},
		{"one IPv6 network", "", "[2001:db8:1:2:aaaa::1]:5000", nil, "2001:db8:1:2::"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s := New(testStore(t), "", nil).WithClientIPHeader(tt.header)
			r := httptest.NewRequest("POST", "/api/guest", nil)
			r.RemoteAddr = tt.remote
			for _, v := range tt.sent {
				r.Header.Add(tt.header+"", v)
				if tt.header == "" {
					r.Header.Add("X-Real-IP", v)
				}
			}
			if got := s.client(r); got != tt.want {
				t.Errorf("client = %q, want %q", got, tt.want)
			}
		})
	}
}

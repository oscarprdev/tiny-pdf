package api

import (
	"io"
	"net/http"
	"time"
)

// pace is what a transfer must keep up with: never silent for longer than idle
// and, after grace, at least minRate bytes a second on average, for max at the
// longest. A slow but steady sender gets through; a stalled one does not.
type pace struct {
	idle, grace time.Duration
	minRate     int
	max         time.Duration
}

// deadline is when the next bytes must have moved, n having moved since start.
func (p pace) deadline(start, now time.Time, n int64) time.Time {
	by := now.Add(p.idle)
	for _, t := range []time.Time{
		start.Add(p.grace + time.Duration(float64(n)/float64(p.minRate)*float64(time.Second))),
		start.Add(p.max),
	} {
		if t.Before(by) {
			by = t
		}
	}
	return by
}

// pacedBody moves the connection's read deadline along as the body arrives.
// Errors setting it only mean the writer has no deadlines, as in some tests.
type pacedBody struct {
	io.ReadCloser
	conn  *http.ResponseController
	pace  pace
	start time.Time
	n     int64
	done  bool
}

// pacedRead makes r's body keep up with p.
func pacedRead(w http.ResponseWriter, r *http.Request, p pace) {
	if r.Body == nil || r.Body == http.NoBody {
		return
	}
	conn := http.NewResponseController(w)
	// The server reads what a refused request left, which must not wait either.
	conn.SetReadDeadline(time.Now().Add(p.idle))
	r.Body = &pacedBody{ReadCloser: r.Body, conn: conn, pace: p}
}

func (b *pacedBody) Read(p []byte) (int, error) {
	if !b.done {
		now := time.Now()
		if b.start.IsZero() {
			b.start = now
		}
		b.conn.SetReadDeadline(b.pace.deadline(b.start, now, b.n))
	}
	n, err := b.ReadCloser.Read(p)
	b.n += int64(n)
	if err == io.EOF && !b.done {
		// A deadline left behind would end the request while it is worked on.
		b.done = true
		b.conn.SetReadDeadline(time.Time{})
	}
	return n, err
}

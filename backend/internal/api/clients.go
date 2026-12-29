package api

import (
	"errors"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

// WithClientIPHeader names the header a trusted proxy puts the caller's address
// in. Without one, the address of the connection is used.
func (s *Server) WithClientIPHeader(name string) *Server {
	s.clientHeader = name
	return s
}

// client is what the limits for one caller are counted by: its address, or its
// /64 network for IPv6, where one caller has many addresses. It is never logged.
// Every limit by client has one for everyone behind it, as a proxy may let a
// caller choose what the header says.
func (s *Server) client(r *http.Request) string {
	var ip net.IP
	if s.clientHeader != "" {
		// The last value is the one the nearest proxy added.
		if sent := r.Header.Values(s.clientHeader); len(sent) > 0 {
			last := sent[len(sent)-1]
			ip = net.ParseIP(strings.TrimSpace(last[strings.LastIndex(last, ",")+1:]))
		}
	}
	if ip == nil {
		host, _, err := net.SplitHostPort(r.RemoteAddr)
		if err != nil {
			host = r.RemoteAddr
		}
		if ip = net.ParseIP(host); ip == nil {
			return host
		}
	}
	if ip.To4() == nil {
		ip = ip.Mask(net.CIDRMask(64, 128))
	}
	return ip.String()
}

var (
	errCallerFull = errors.New("the caller has too many requests running")
	errAllFull    = errors.New("too many requests are running")
)

// gate lets only so many requests through at once, in all and for one caller.
type gate struct {
	all, each int

	mu   sync.Mutex
	held int
	by   map[string]int
}

func newGate(all, each int) *gate { return &gate{all: all, each: each, by: map[string]int{}} }

// enter takes a place for key and gives back how to leave it.
func (g *gate) enter(key string) (leave func(), err error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	switch {
	case g.by[key] >= g.each:
		return nil, errCallerFull
	case g.held >= g.all:
		return nil, errAllFull
	}
	g.held++
	g.by[key]++
	return func() {
		g.mu.Lock()
		defer g.mu.Unlock()
		g.held--
		if g.by[key]--; g.by[key] == 0 {
			delete(g.by, key)
		}
	}, nil
}

// rate lets so many requests through in each window, in all and for one caller.
type rate struct {
	all, each int
	window    time.Duration

	mu    sync.Mutex
	since time.Time
	n     int
	by    map[string]int
}

func newRate(all, each int, window time.Duration) *rate {
	return &rate{all: all, each: each, window: window}
}

// allow counts a request of key, or says how long until it may try again.
func (r *rate) allow(key string) (wait time.Duration, ok bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := time.Now()
	if now.Sub(r.since) >= r.window {
		r.since, r.n, r.by = now, 0, map[string]int{}
	}
	if r.n >= r.all || r.by[key] >= r.each {
		return r.since.Add(r.window).Sub(now), false
	}
	// Only what is let through is kept, so by never holds more than all.
	r.n++
	r.by[key]++
	return 0, true
}

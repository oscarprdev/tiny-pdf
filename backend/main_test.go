package main

import (
	"net"
	"net/http"
	"testing"
	"time"

	"tinypdf/internal/api"
)

func TestListenAddr(t *testing.T) {
	for _, tt := range []struct {
		name, host string
		production bool
		want       string
	}{
		{"sign-in and database", "", true, ":8080"},
		{"one of them missing", "", false, "127.0.0.1:8080"},
		{"host set in development", "0.0.0.0", false, "0.0.0.0:8080"},
		{"host set in production", "10.0.0.1", true, "10.0.0.1:8080"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := listenAddr(tt.host, "8080", tt.production); got != tt.want {
				t.Errorf("listenAddr = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestUserQuota(t *testing.T) {
	for in, want := range map[string]int64{"": api.DefaultUserQuota, "1": 1 << 20, "2048": 2 << 30} {
		if got, err := userQuota(in); err != nil || got != want {
			t.Errorf("userQuota(%q) = %d, %v, want %d", in, got, err, want)
		}
	}
	for _, in := range []string{"0", "-5", "lots", "1.5", "99999999999999"} {
		if _, err := userQuota(in); err == nil {
			t.Errorf("userQuota(%q) was accepted", in)
		}
	}
}

func TestClientIPHeader(t *testing.T) {
	for _, tt := range []struct{ explicit, railway, want string }{
		{"", "", ""}, // off Railway nothing a caller sends is believed
		{"", "production", "X-Real-IP"},
		{"Fly-Client-IP", "production", "Fly-Client-IP"},
		{"Fly-Client-IP", "", "Fly-Client-IP"},
	} {
		if got := clientIPHeader(tt.explicit, tt.railway); got != tt.want {
			t.Errorf("clientIPHeader(%q, %q) = %q, want %q", tt.explicit, tt.railway, got, tt.want)
		}
	}
}

func TestServerGivesUpOnIdleAndEndlessConnections(t *testing.T) {
	s := newServer(":0", http.NotFoundHandler())
	if s.ReadHeaderTimeout <= 0 || s.ReadHeaderTimeout > 30*time.Second {
		t.Errorf("headers: %v", s.ReadHeaderTimeout)
	}
	// Longer than the proxy keeps a connection, so it is the proxy that closes.
	if s.IdleTimeout <= time.Minute {
		t.Errorf("idle: %v", s.IdleTimeout)
	}
	// Backstops, which must leave a 25 MB upload on a slow link alone.
	if s.ReadTimeout < 10*time.Minute || s.WriteTimeout < 10*time.Minute {
		t.Errorf("read %v, write %v", s.ReadTimeout, s.WriteTimeout)
	}
}

func TestLimitListener(t *testing.T) {
	inner, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	l := limitListener(inner, 1)
	accepted := make(chan net.Conn)
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer close(accepted)
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			select {
			case accepted <- c:
			case <-time.After(time.Second):
				c.Close()
			}
		}
	}()
	defer func() {
		l.Close()
		for c := range accepted {
			c.Close()
		}
		<-done
	}()

	for range 2 {
		c, err := net.Dial("tcp", inner.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
	}
	first := <-accepted
	select {
	case c := <-accepted:
		c.Close()
		t.Fatal("a second connection was taken while the first was open")
	case <-time.After(200 * time.Millisecond):
	}
	first.Close()
	first.Close() // closing twice frees one place, not two
	select {
	case c := <-accepted:
		c.Close()
	case <-time.After(2 * time.Second):
		t.Fatal("the next connection was never taken")
	}
}

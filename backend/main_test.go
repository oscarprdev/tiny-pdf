package main

import (
	"testing"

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

package main

import "testing"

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

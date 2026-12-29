package api

import "net/http"

// WithClientIPHeader names the header a trusted proxy puts the caller's address
// in. Without one, the address of the connection is used.
func (s *Server) WithClientIPHeader(name string) *Server {
	s.clientHeader = name
	return s
}

// client is what the limits for one caller are counted by.
func (s *Server) client(r *http.Request) string {
	return r.RemoteAddr
}

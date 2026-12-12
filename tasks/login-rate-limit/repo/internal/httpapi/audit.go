package httpapi

import (
	"net"
	"net/http"
)

func (s *Server) audit(r *http.Request, event, username string) {
	s.logger.Info(event,
		"username", username,
		"remote", remoteHost(r),
		"user_agent", r.UserAgent(),
		"at", s.clock.Now().UTC(),
	)
}

func remoteHost(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

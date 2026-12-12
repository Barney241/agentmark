package httpapi

import (
	"net/http"
	"strings"
)

func (s *Server) handleDeviceSignIn(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxLoginBody)
	if err := r.ParseForm(); err != nil {
		writeError(w, http.StatusBadRequest, "malformed request body")
		return
	}
	username := r.PostForm.Get("username")
	secret := r.PostForm.Get("password")
	if strings.TrimSpace(username) == "" || secret == "" {
		writeError(w, http.StatusBadRequest, "username and password are required")
		return
	}

	user, ok, err := s.users.Authenticate(username, secret)
	if err != nil {
		s.logger.Error("device authenticate", "err", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	if !ok {
		s.audit(r, "device_login.failed", username)
		writeError(w, http.StatusUnauthorized, "invalid credentials")
		return
	}
	if user.Disabled {
		writeError(w, http.StatusForbidden, "account disabled")
		return
	}
	issued, err := s.sessions.Issue(user.ID)
	if err != nil {
		s.logger.Error("issue device session", "err", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	s.audit(r, "device_login.succeeded", user.Username)
	writeJSON(w, http.StatusOK, loginResponse{
		Token:     issued.Token,
		ExpiresAt: issued.ExpiresAt,
		User:      viewOf(user.ID, user.Username, user.DisplayName),
	})
}

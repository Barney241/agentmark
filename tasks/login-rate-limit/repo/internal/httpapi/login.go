package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"
)

const maxLoginBody = 4 << 10

type loginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

type userView struct {
	ID          string `json:"id"`
	Username    string `json:"username"`
	DisplayName string `json:"display_name"`
}

type loginResponse struct {
	Token     string    `json:"token"`
	ExpiresAt time.Time `json:"expires_at"`
	User      userView  `json:"user"`
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var req loginRequest
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxLoginBody))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "malformed request body")
		return
	}
	if strings.TrimSpace(req.Username) == "" || req.Password == "" {
		writeError(w, http.StatusBadRequest, "username and password are required")
		return
	}

	user, ok, err := s.users.Authenticate(req.Username, req.Password)
	if err != nil {
		s.logger.Error("authenticate", "err", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	if !ok {
		s.audit(r, "login.failed", req.Username)
		writeError(w, http.StatusUnauthorized, "invalid credentials")
		return
	}
	if user.Disabled {
		s.audit(r, "login.disabled", user.Username)
		writeError(w, http.StatusForbidden, "account disabled")
		return
	}

	issued, err := s.sessions.Issue(user.ID)
	if err != nil {
		s.logger.Error("issue session", "err", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	s.audit(r, "login.succeeded", user.Username)
	writeJSON(w, http.StatusOK, loginResponse{
		Token:     issued.Token,
		ExpiresAt: issued.ExpiresAt,
		User:      viewOf(user.ID, user.Username, user.DisplayName),
	})
}

func viewOf(id, username, displayName string) userView {
	return userView{ID: id, Username: username, DisplayName: displayName}
}

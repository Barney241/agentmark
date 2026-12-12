package httpapi

import (
	"context"
	"net/http"
	"strings"

	"github.com/acmehq/accounts/internal/session"
)

type sessionKey struct{}

func (s *Server) requireSession(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token, found := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !found || token == "" {
			writeError(w, http.StatusUnauthorized, "missing bearer token")
			return
		}
		current, err := s.sessions.Lookup(token)
		if err != nil {
			writeError(w, http.StatusUnauthorized, "invalid or expired session")
			return
		}
		next(w, r.WithContext(context.WithValue(r.Context(), sessionKey{}, current)))
	}
}

func currentSession(r *http.Request) session.Session {
	current, _ := r.Context().Value(sessionKey{}).(session.Session)
	return current
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	s.sessions.Revoke(currentSession(r).Token)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	user, err := s.users.ByID(currentSession(r).UserID)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "invalid or expired session")
		return
	}
	writeJSON(w, http.StatusOK, viewOf(user.ID, user.Username, user.DisplayName))
}

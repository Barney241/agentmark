package httpapi

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/acmehq/accounts/internal/clock"
	"github.com/acmehq/accounts/internal/session"
	"github.com/acmehq/accounts/internal/users"
)

type Config struct {
	Users    *users.Store
	Sessions *session.Manager
	Clock    clock.Clock
	Logger   *slog.Logger
}

type Server struct {
	users    *users.Store
	sessions *session.Manager
	clock    clock.Clock
	logger   *slog.Logger
	mux      *http.ServeMux
}

func New(cfg Config) *Server {
	if cfg.Clock == nil {
		cfg.Clock = clock.System{}
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.New(slog.DiscardHandler)
	}
	if cfg.Sessions == nil {
		cfg.Sessions = session.NewManager(cfg.Clock, 12*time.Hour)
	}
	s := &Server{
		users:    cfg.Users,
		sessions: cfg.Sessions,
		clock:    cfg.Clock,
		logger:   cfg.Logger,
		mux:      http.NewServeMux(),
	}
	s.routes()
	return s
}

func (s *Server) routes() {
	s.mux.HandleFunc("GET /healthz", s.handleHealth)
	s.mux.HandleFunc("POST /api/login", s.handleLogin)
	s.mux.HandleFunc("POST /api/device/sign-in", s.handleDeviceSignIn)
	s.mux.HandleFunc("POST /api/logout", s.requireSession(s.handleLogout))
	s.mux.HandleFunc("GET /api/me", s.requireSession(s.handleMe))
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mux.ServeHTTP(w, r)
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

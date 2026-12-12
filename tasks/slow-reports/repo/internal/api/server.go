package api

import (
	"encoding/json"
	"log/slog"
	"net/http"

	"ledgerly/internal/customers"
	"ledgerly/internal/reports"
)

type Server struct {
	reports   *reports.Service
	customers *customers.Service
	mux       *http.ServeMux
}

func NewServer(reportService *reports.Service, customerService *customers.Service) *Server {
	server := &Server{reports: reportService, customers: customerService, mux: http.NewServeMux()}
	server.mux.HandleFunc("GET /healthz", server.health)
	server.mux.HandleFunc("GET /api/accounts/{account}/receivables", server.receivables)
	server.mux.HandleFunc("GET /api/accounts/{account}/receivables/search", server.searchReceivables)
	server.mux.HandleFunc("GET /api/accounts/{account}/customers", server.customerDirectory)
	return server
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mux.ServeHTTP(w, r)
}

func (s *Server) health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

type errorBody struct {
	Error string `json:"error"`
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, errorBody{Error: message})
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		slog.Error("encode response", "error", err)
	}
}

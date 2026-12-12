package api

import (
	"log/slog"
	"net/http"
)

type customerJSON struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	Email          string `json:"email"`
	ActiveInvoices int    `json:"activeInvoices"`
}

func (s *Server) customerDirectory(w http.ResponseWriter, r *http.Request) {
	summaries, err := s.customers.Directory(r.Context(), r.PathValue("account"))
	if err != nil {
		slog.Error("customer directory", "error", err)
		writeError(w, http.StatusInternalServerError, "could not load customers")
		return
	}
	out := make([]customerJSON, 0, len(summaries))
	for _, summary := range summaries {
		out = append(out, customerJSON{
			ID:             summary.ID,
			Name:           summary.Name,
			Email:          summary.Email,
			ActiveInvoices: summary.ActiveInvoices,
		})
	}
	writeJSON(w, http.StatusOK, out)
}

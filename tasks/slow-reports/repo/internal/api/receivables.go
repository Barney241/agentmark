package api

import (
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"ledgerly/internal/reports"
)

const dateLayout = "2006-01-02"

type receivableJSON struct {
	InvoiceID        string `json:"invoiceId"`
	Number           string `json:"number"`
	CustomerID       string `json:"customerId"`
	CustomerName     string `json:"customerName"`
	IssuedAt         string `json:"issuedAt"`
	DueAt            string `json:"dueAt"`
	Status           string `json:"status"`
	AmountCents      int64  `json:"amountCents"`
	PaidCents        int64  `json:"paidCents"`
	OutstandingCents int64  `json:"outstandingCents"`
	CreditCents      int64  `json:"creditCents"`
}

type summaryJSON struct {
	Count            int   `json:"count"`
	AmountCents      int64 `json:"amountCents"`
	PaidCents        int64 `json:"paidCents"`
	OutstandingCents int64 `json:"outstandingCents"`
}

type searchResponse struct {
	Rows     []receivableJSON `json:"rows"`
	Page     int              `json:"page"`
	PageSize int              `json:"pageSize"`
	Total    int              `json:"total"`
	Summary  summaryJSON      `json:"summary"`
}

func (s *Server) receivables(w http.ResponseWriter, r *http.Request) {
	rows, err := s.reports.Receivables(r.Context(), r.PathValue("account"))
	if err != nil {
		slog.Error("receivables report", "error", err)
		writeError(w, http.StatusInternalServerError, "could not build receivables report")
		return
	}
	writeJSON(w, http.StatusOK, toReceivablesJSON(rows))
}

func (s *Server) searchReceivables(w http.ResponseWriter, r *http.Request) {
	query, err := parseQuery(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	page, err := s.reports.Search(r.Context(), r.PathValue("account"), query)
	switch {
	case errors.Is(err, reports.ErrInvalidQuery):
		writeError(w, http.StatusBadRequest, err.Error())
		return
	case err != nil:
		slog.Error("receivables search", "error", err)
		writeError(w, http.StatusInternalServerError, "could not build receivables report")
		return
	}
	writeJSON(w, http.StatusOK, searchResponse{
		Rows:     toReceivablesJSON(page.Rows),
		Page:     page.Page,
		PageSize: page.PageSize,
		Total:    page.Total,
		Summary: summaryJSON{
			Count:            page.Summary.Count,
			AmountCents:      int64(page.Summary.Amount),
			PaidCents:        int64(page.Summary.Paid),
			OutstandingCents: int64(page.Summary.Outstanding),
		},
	})
}

func parseQuery(r *http.Request) (reports.Query, error) {
	values := r.URL.Query()
	page, err := optionalInt(values.Get("page"), "page")
	if err != nil {
		return reports.Query{}, err
	}
	pageSize, err := optionalInt(values.Get("pageSize"), "pageSize")
	if err != nil {
		return reports.Query{}, err
	}
	return reports.Query{
		Status:   values.Get("status"),
		Text:     values.Get("q"),
		Sort:     reports.SortKey(values.Get("sort")),
		Page:     page,
		PageSize: pageSize,
	}, nil
}

func optionalInt(raw, name string) (int, error) {
	if raw == "" {
		return 0, nil
	}
	value, err := strconv.Atoi(raw)
	if err != nil {
		return 0, errors.New(name + " must be a whole number")
	}
	return value, nil
}

func toReceivablesJSON(rows []reports.Row) []receivableJSON {
	out := make([]receivableJSON, 0, len(rows))
	for _, row := range rows {
		out = append(out, receivableJSON{
			InvoiceID:        row.InvoiceID,
			Number:           row.Number,
			CustomerID:       row.CustomerID,
			CustomerName:     row.CustomerName,
			IssuedAt:         formatDate(row.IssuedAt),
			DueAt:            formatDate(row.DueAt),
			Status:           string(row.Status),
			AmountCents:      int64(row.Amount),
			PaidCents:        int64(row.Paid),
			OutstandingCents: int64(row.Outstanding),
			CreditCents:      int64(row.Credit),
		})
	}
	return out
}

func formatDate(value time.Time) string {
	if value.IsZero() {
		return ""
	}
	return value.UTC().Format(dateLayout)
}

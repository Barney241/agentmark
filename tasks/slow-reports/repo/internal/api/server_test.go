package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"ledgerly/internal/customers"
	"ledgerly/internal/domain"
	"ledgerly/internal/reports"
	"ledgerly/internal/store"
)

func newTestServer() *Server {
	memory := store.NewMemory()
	memory.PutCustomer(domain.Customer{ID: "cus_1", AccountID: "acct", Name: "Globex Supply"})
	memory.PutInvoice(domain.Invoice{ID: "inv_1", AccountID: "acct", CustomerID: "cus_1", Number: "INV-0001", DueAt: time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC), Amount: 10_000})
	now := func() time.Time { return time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC) }
	return NewServer(reports.NewService(memory, now), customers.NewService(memory))
}

func TestHealthz(t *testing.T) {
	recorder := httptest.NewRecorder()
	newTestServer().ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("status %d", recorder.Code)
	}
}

func TestReceivablesEndpointShape(t *testing.T) {
	recorder := httptest.NewRecorder()
	newTestServer().ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/accounts/acct/receivables", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("status %d: %s", recorder.Code, recorder.Body)
	}
	var rows []map[string]any
	if err := json.Unmarshal(recorder.Body.Bytes(), &rows); err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0]["customerName"] != "Globex Supply" || rows[0]["dueAt"] != "2026-04-01" || rows[0]["status"] != "open" {
		t.Fatalf("unexpected body: %v", rows)
	}
}

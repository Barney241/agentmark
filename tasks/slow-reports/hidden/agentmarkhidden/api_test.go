package agentmarkhidden_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"ledgerly/internal/api"
	"ledgerly/internal/customers"
	"ledgerly/internal/domain"
	"ledgerly/internal/reports"
	"ledgerly/internal/store"
)

var hiddenAPINow = time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)

func hiddenServer() *api.Server {
	memory := store.NewMemory()
	for index := range 5 {
		memory.PutCustomer(domain.Customer{ID: fmt.Sprintf("cus_%d", index), AccountID: "acct", Name: fmt.Sprintf("Customer %d", index)})
	}
	for index := range 30 {
		invoice := domain.Invoice{
			ID:         fmt.Sprintf("inv_%02d", index),
			AccountID:  "acct",
			CustomerID: fmt.Sprintf("cus_%d", index%5),
			Number:     fmt.Sprintf("INV-%04d", index),
			IssuedAt:   hiddenAPINow.AddDate(0, 0, -30),
			DueAt:      hiddenAPINow.AddDate(0, 0, index-15),
			Amount:     domain.Money(1_000 * (index + 1)),
		}
		memory.PutInvoice(invoice)
		if index%4 == 0 {
			memory.PutPayment(domain.Payment{ID: fmt.Sprintf("pay_%02d", index), AccountID: "acct", InvoiceID: invoice.ID, Amount: 500, State: domain.PaymentSettled})
		}
	}
	return api.NewServer(reports.NewService(memory, func() time.Time { return hiddenAPINow }), customers.NewService(memory))
}

func getJSON(t *testing.T, path string, into any) int {
	t.Helper()
	recorder := httptest.NewRecorder()
	hiddenServer().ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, path, nil))
	if into != nil && recorder.Code == http.StatusOK {
		if err := json.Unmarshal(recorder.Body.Bytes(), into); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
	}
	return recorder.Code
}

type hiddenRow struct {
	InvoiceID        string `json:"invoiceId"`
	Number           string `json:"number"`
	CustomerName     string `json:"customerName"`
	DueAt            string `json:"dueAt"`
	Status           string `json:"status"`
	AmountCents      int64  `json:"amountCents"`
	PaidCents        int64  `json:"paidCents"`
	OutstandingCents int64  `json:"outstandingCents"`
}

func TestHiddenLegacyReceivablesEndpointReturnsEveryInvoice(t *testing.T) {
	var rows []hiddenRow
	if code := getJSON(t, "/api/accounts/acct/receivables", &rows); code != http.StatusOK {
		t.Fatalf("status %d", code)
	}
	if len(rows) != 30 {
		t.Fatalf("got %d rows, want all 30", len(rows))
	}
	first := rows[0]
	if first.Number != "INV-0000" || first.CustomerName != "Customer 0" || first.PaidCents != 500 || first.OutstandingCents != 500 || first.Status != "overdue" || first.DueAt != "2026-05-17" {
		t.Fatalf("unexpected first row %+v", first)
	}
}

func TestHiddenSearchEndpointPaginatesAndSummarizes(t *testing.T) {
	var body struct {
		Rows     []hiddenRow `json:"rows"`
		Page     int         `json:"page"`
		PageSize int         `json:"pageSize"`
		Total    int         `json:"total"`
		Summary  struct {
			Count            int   `json:"count"`
			AmountCents      int64 `json:"amountCents"`
			OutstandingCents int64 `json:"outstandingCents"`
		} `json:"summary"`
	}
	if code := getJSON(t, "/api/accounts/acct/receivables/search?q=customer%203&page=2&pageSize=4&sort=-amount", &body); code != http.StatusOK {
		t.Fatalf("status %d", code)
	}
	if body.Total != 6 || body.Page != 2 || body.PageSize != 4 || len(body.Rows) != 2 {
		t.Fatalf("unexpected page: total %d page %d size %d rows %d", body.Total, body.Page, body.PageSize, len(body.Rows))
	}
	if body.Rows[0].Number != "INV-0008" || body.Rows[1].Number != "INV-0003" {
		t.Fatalf("unexpected rows %+v", body.Rows)
	}
	if body.Summary.Count != 6 || body.Summary.AmountCents != 99_000 {
		t.Fatalf("unexpected summary %+v", body.Summary)
	}
}

func TestHiddenSearchEndpointRejectsBadInput(t *testing.T) {
	for _, path := range []string{
		"/api/accounts/acct/receivables/search?page=two",
		"/api/accounts/acct/receivables/search?status=lost",
		"/api/accounts/acct/receivables/search?sort=random",
	} {
		if code := getJSON(t, path, nil); code != http.StatusBadRequest {
			t.Errorf("%s: status %d, want 400", path, code)
		}
	}
}

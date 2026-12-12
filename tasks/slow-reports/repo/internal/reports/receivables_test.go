package reports

import (
	"context"
	"testing"
	"time"

	"ledgerly/internal/billing"
	"ledgerly/internal/domain"
	"ledgerly/internal/store"
)

var reportDay = time.Date(2026, 3, 15, 9, 0, 0, 0, time.UTC)

func fixture() *store.Memory {
	memory := store.NewMemory()
	memory.PutCustomer(domain.Customer{ID: "cus_1", AccountID: "acct", Name: "Globex Supply"})
	memory.PutCustomer(domain.Customer{ID: "cus_2", AccountID: "acct", Name: "Acme Wholesale"})
	memory.PutInvoice(domain.Invoice{ID: "inv_2", AccountID: "acct", CustomerID: "cus_2", Number: "INV-0002", DueAt: reportDay.AddDate(0, 0, 10), Amount: 20_000})
	memory.PutInvoice(domain.Invoice{ID: "inv_1", AccountID: "acct", CustomerID: "cus_1", Number: "INV-0001", DueAt: reportDay.AddDate(0, 0, -3), Amount: 10_000})
	memory.PutPayment(domain.Payment{ID: "pay_1", AccountID: "acct", InvoiceID: "inv_1", Amount: 2_500, State: domain.PaymentSettled})
	return memory
}

func TestReceivablesListsInvoicesByDueDate(t *testing.T) {
	service := NewService(fixture(), func() time.Time { return reportDay })
	rows, err := service.Receivables(context.Background(), "acct")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("got %d rows, want 2", len(rows))
	}
	first := rows[0]
	if first.Number != "INV-0001" || first.CustomerName != "Globex Supply" || first.Outstanding != 7_500 || first.Status != billing.StatusOverdue {
		t.Fatalf("unexpected first row: %+v", first)
	}
}

func TestSearchFiltersByStatus(t *testing.T) {
	service := NewService(fixture(), func() time.Time { return reportDay })
	page, err := service.Search(context.Background(), "acct", Query{Status: string(billing.StatusOpen)})
	if err != nil {
		t.Fatal(err)
	}
	if page.Total != 1 || page.Rows[0].Number != "INV-0002" {
		t.Fatalf("unexpected page: %+v", page)
	}
}

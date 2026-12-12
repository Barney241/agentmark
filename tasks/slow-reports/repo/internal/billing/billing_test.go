package billing

import (
	"testing"
	"time"

	"ledgerly/internal/domain"
)

func TestAppliedToCountsOnlySettledPaymentsForTheInvoice(t *testing.T) {
	payments := []domain.Payment{
		{InvoiceID: "inv_1", Amount: 4_000, State: domain.PaymentSettled},
		{InvoiceID: "inv_1", Amount: 9_999, State: domain.PaymentFailed},
		{InvoiceID: "inv_1", Amount: 1_000, State: domain.PaymentPending},
		{InvoiceID: "inv_2", Amount: 7_000, State: domain.PaymentSettled},
		{InvoiceID: "inv_1", Amount: -500, State: domain.PaymentSettled},
	}
	if got := AppliedTo("inv_1", payments); got != 3_500 {
		t.Fatalf("AppliedTo = %v, want 35.00", got)
	}
}

func TestBalanceOfSplitsOutstandingAndCredit(t *testing.T) {
	invoice := domain.Invoice{Amount: 10_000}
	cases := []struct {
		paid        domain.Money
		outstanding domain.Money
		credit      domain.Money
	}{
		{paid: 0, outstanding: 10_000},
		{paid: 2_500, outstanding: 7_500},
		{paid: 10_000},
		{paid: 12_000, credit: 2_000},
	}
	for _, c := range cases {
		balance := BalanceOf(invoice, c.paid)
		if balance.Outstanding != c.outstanding || balance.Credit != c.credit {
			t.Errorf("paid %v: got outstanding %v credit %v", c.paid, balance.Outstanding, balance.Credit)
		}
	}
}

func TestStatusOf(t *testing.T) {
	now := time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC)
	invoice := domain.Invoice{Amount: 10_000, DueAt: now.AddDate(0, 0, 5)}
	late := domain.Invoice{Amount: 10_000, DueAt: now.AddDate(0, 0, -1)}
	cases := []struct {
		name    string
		invoice domain.Invoice
		paid    domain.Money
		want    Status
	}{
		{"unpaid", invoice, 0, StatusOpen},
		{"partial", invoice, 4_000, StatusPartiallyPaid},
		{"paid", invoice, 10_000, StatusPaid},
		{"late partial", late, 4_000, StatusOverdue},
		{"late but paid", late, 10_000, StatusPaid},
	}
	for _, c := range cases {
		if got := StatusOf(c.invoice, BalanceOf(c.invoice, c.paid), now); got != c.want {
			t.Errorf("%s: got %s, want %s", c.name, got, c.want)
		}
	}
}

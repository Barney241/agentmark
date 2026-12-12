package billing

import (
	"time"

	"ledgerly/internal/domain"
)

type Status string

const (
	StatusOpen          Status = "open"
	StatusPartiallyPaid Status = "partially_paid"
	StatusOverdue       Status = "overdue"
	StatusPaid          Status = "paid"
)

var Statuses = []Status{StatusOpen, StatusPartiallyPaid, StatusOverdue, StatusPaid}

type Balance struct {
	Amount      domain.Money
	Paid        domain.Money
	Outstanding domain.Money
	Credit      domain.Money
}

func AppliedTo(invoiceID string, payments []domain.Payment) domain.Money {
	var total domain.Money
	for _, payment := range payments {
		if payment.InvoiceID == invoiceID && payment.State == domain.PaymentSettled {
			total += payment.Amount
		}
	}
	return total
}

func BalanceOf(invoice domain.Invoice, paid domain.Money) Balance {
	balance := Balance{Amount: invoice.Amount, Paid: paid}
	switch {
	case paid < invoice.Amount:
		balance.Outstanding = invoice.Amount - paid
	case paid > invoice.Amount:
		balance.Credit = paid - invoice.Amount
	}
	return balance
}

func StatusOf(invoice domain.Invoice, balance Balance, now time.Time) Status {
	switch {
	case balance.Outstanding == 0:
		return StatusPaid
	case now.After(invoice.DueAt):
		return StatusOverdue
	case balance.Paid > 0:
		return StatusPartiallyPaid
	default:
		return StatusOpen
	}
}

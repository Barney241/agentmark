package domain

import (
	"fmt"
	"time"
)

type Money int64

func (m Money) String() string {
	sign := ""
	cents := int64(m)
	if cents < 0 {
		sign = "-"
		cents = -cents
	}
	return fmt.Sprintf("%s%d.%02d", sign, cents/100, cents%100)
}

type Customer struct {
	ID        string
	AccountID string
	Name      string
	Email     string
	CreatedAt time.Time
}

type Invoice struct {
	ID         string
	AccountID  string
	CustomerID string
	Number     string
	IssuedAt   time.Time
	DueAt      time.Time
	Amount     Money
	Voided     bool
}

type PaymentState string

const (
	PaymentPending PaymentState = "pending"
	PaymentSettled PaymentState = "settled"
	PaymentFailed  PaymentState = "failed"
)

type Payment struct {
	ID         string
	AccountID  string
	InvoiceID  string
	Amount     Money
	State      PaymentState
	ReceivedAt time.Time
}

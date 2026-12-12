package store

import (
	"fmt"
	"math/rand/v2"
	"time"

	"ledgerly/internal/domain"
)

type SeedOptions struct {
	AccountID string
	Customers int
	Invoices  int
	Start     time.Time
	Seed      uint64
}

var companyNames = []string{
	"Acme Wholesale", "Globex Supply", "Initech Logistics", "Umbrella Foods", "Stark Fixtures",
	"Wayne Hardware", "Hooli Office", "Vandelay Imports", "Soylent Grocers", "Wonka Confections",
	"Cyberdyne Parts", "Tyrell Textiles", "Pied Piper Media", "Gringotts Trading", "Oceanic Freight",
}

func Seed(memory *Memory, options SeedOptions) {
	random := rand.New(rand.NewPCG(options.Seed, options.Seed^0x5eed))
	customerIDs := make([]string, options.Customers)
	for index := range options.Customers {
		id := fmt.Sprintf("cus_%05d", index+1)
		customerIDs[index] = id
		memory.PutCustomer(domain.Customer{
			ID:        id,
			AccountID: options.AccountID,
			Name:      fmt.Sprintf("%s #%d", companyNames[index%len(companyNames)], index/len(companyNames)+1),
			Email:     fmt.Sprintf("billing+%s@example.com", id),
			CreatedAt: options.Start.AddDate(0, 0, -random.IntN(900)),
		})
	}
	for index := range options.Invoices {
		issued := options.Start.AddDate(0, 0, -random.IntN(365))
		invoice := domain.Invoice{
			ID:         fmt.Sprintf("inv_%07d", index+1),
			AccountID:  options.AccountID,
			CustomerID: customerIDs[random.IntN(len(customerIDs))],
			Number:     fmt.Sprintf("INV-%06d", 100000+index),
			IssuedAt:   issued,
			DueAt:      issued.AddDate(0, 0, 30),
			Amount:     domain.Money(5_000 + random.IntN(2_500_000)),
			Voided:     random.IntN(50) == 0,
		}
		memory.PutInvoice(invoice)
		seedPayments(memory, random, invoice)
	}
}

func seedPayments(memory *Memory, random *rand.Rand, invoice domain.Invoice) {
	remaining := invoice.Amount
	for attempt := range random.IntN(4) {
		amount := remaining
		if random.IntN(3) == 0 {
			amount = remaining / domain.Money(2+random.IntN(3))
		}
		state := domain.PaymentSettled
		switch random.IntN(12) {
		case 0:
			state = domain.PaymentFailed
		case 1:
			state = domain.PaymentPending
		}
		memory.PutPayment(domain.Payment{
			ID:         fmt.Sprintf("pay_%s_%d", invoice.ID, attempt),
			AccountID:  invoice.AccountID,
			InvoiceID:  invoice.ID,
			Amount:     amount,
			State:      state,
			ReceivedAt: invoice.IssuedAt.AddDate(0, 0, 1+random.IntN(45)),
		})
		if state == domain.PaymentSettled {
			remaining -= amount
		}
		if remaining <= 0 {
			return
		}
	}
}

package reports

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"time"

	"ledgerly/internal/billing"
	"ledgerly/internal/domain"
	"ledgerly/internal/store"
)

const DeletedCustomerName = "Deleted customer"

type Row struct {
	InvoiceID    string
	Number       string
	CustomerID   string
	CustomerName string
	IssuedAt     time.Time
	DueAt        time.Time
	Status       billing.Status
	Amount       domain.Money
	Paid         domain.Money
	Outstanding  domain.Money
	Credit       domain.Money
}

type Service struct {
	store store.Store
	now   func() time.Time
}

func NewService(source store.Store, now func() time.Time) *Service {
	if now == nil {
		now = time.Now
	}
	return &Service{store: source, now: now}
}

func (s *Service) Receivables(ctx context.Context, accountID string) ([]Row, error) {
	invoices, err := s.store.Invoices(ctx, accountID)
	if err != nil {
		return nil, fmt.Errorf("load invoices: %w", err)
	}
	payments, err := s.store.Payments(ctx, accountID)
	if err != nil {
		return nil, fmt.Errorf("load payments: %w", err)
	}
	now := s.now()
	rows := make([]Row, 0, len(invoices))
	for _, invoice := range invoices {
		if invoice.Voided {
			continue
		}
		name, err := s.customerName(ctx, accountID, invoice.CustomerID)
		if err != nil {
			return nil, err
		}
		balance := billing.BalanceOf(invoice, billing.AppliedTo(invoice.ID, payments))
		rows = append(rows, Row{
			InvoiceID:    invoice.ID,
			Number:       invoice.Number,
			CustomerID:   invoice.CustomerID,
			CustomerName: name,
			IssuedAt:     invoice.IssuedAt,
			DueAt:        invoice.DueAt,
			Status:       billing.StatusOf(invoice, balance, now),
			Amount:       balance.Amount,
			Paid:         balance.Paid,
			Outstanding:  balance.Outstanding,
			Credit:       balance.Credit,
		})
	}
	sortRows(rows, SortDueAscending)
	return rows, nil
}

func (s *Service) customerName(ctx context.Context, accountID, customerID string) (string, error) {
	customer, err := s.store.Customer(ctx, accountID, customerID)
	switch {
	case err == nil:
		return customer.Name, nil
	case errors.Is(err, store.ErrNotFound):
		return DeletedCustomerName, nil
	default:
		return "", fmt.Errorf("load customer %s: %w", customerID, err)
	}
}

type SortKey string

const (
	SortDueAscending          SortKey = "due"
	SortDueDescending         SortKey = "-due"
	SortAmountAscending       SortKey = "amount"
	SortAmountDescending      SortKey = "-amount"
	SortOutstandingAscending  SortKey = "outstanding"
	SortOutstandingDescending SortKey = "-outstanding"
	SortCustomer              SortKey = "customer"
)

var SortKeys = []SortKey{
	SortDueAscending, SortDueDescending,
	SortAmountAscending, SortAmountDescending,
	SortOutstandingAscending, SortOutstandingDescending,
	SortCustomer,
}

func sortRows(rows []Row, key SortKey) {
	sort.SliceStable(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		switch key {
		case SortDueDescending:
			if !a.DueAt.Equal(b.DueAt) {
				return a.DueAt.After(b.DueAt)
			}
		case SortAmountAscending:
			if a.Amount != b.Amount {
				return a.Amount < b.Amount
			}
		case SortAmountDescending:
			if a.Amount != b.Amount {
				return a.Amount > b.Amount
			}
		case SortOutstandingAscending:
			if a.Outstanding != b.Outstanding {
				return a.Outstanding < b.Outstanding
			}
		case SortOutstandingDescending:
			if a.Outstanding != b.Outstanding {
				return a.Outstanding > b.Outstanding
			}
		case SortCustomer:
			if a.CustomerName != b.CustomerName {
				return a.CustomerName < b.CustomerName
			}
		}
		if !a.DueAt.Equal(b.DueAt) {
			return a.DueAt.Before(b.DueAt)
		}
		return a.Number < b.Number
	})
}

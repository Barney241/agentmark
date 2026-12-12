package store

import (
	"context"
	"errors"

	"ledgerly/internal/domain"
)

var ErrNotFound = errors.New("store: not found")

type Store interface {
	Customer(ctx context.Context, accountID, customerID string) (domain.Customer, error)
	Customers(ctx context.Context, accountID string, customerIDs []string) (map[string]domain.Customer, error)
	ListCustomers(ctx context.Context, accountID string) ([]domain.Customer, error)
	Invoices(ctx context.Context, accountID string) ([]domain.Invoice, error)
	Payments(ctx context.Context, accountID string) ([]domain.Payment, error)
}

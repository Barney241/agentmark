package customers

import (
	"context"
	"fmt"
	"sort"

	"ledgerly/internal/domain"
	"ledgerly/internal/store"
)

type Summary struct {
	ID             string
	Name           string
	Email          string
	ActiveInvoices int
}

type Service struct {
	store store.Store
}

func NewService(source store.Store) *Service {
	return &Service{store: source}
}

func (s *Service) Directory(ctx context.Context, accountID string) ([]Summary, error) {
	customers, err := s.store.ListCustomers(ctx, accountID)
	if err != nil {
		return nil, fmt.Errorf("list customers: %w", err)
	}
	invoices, err := s.store.Invoices(ctx, accountID)
	if err != nil {
		return nil, fmt.Errorf("load invoices: %w", err)
	}
	activeByCustomer := countActiveInvoices(invoices)
	summaries := make([]Summary, 0, len(customers))
	for _, customer := range customers {
		summaries = append(summaries, Summary{
			ID:             customer.ID,
			Name:           customer.Name,
			Email:          customer.Email,
			ActiveInvoices: activeByCustomer[customer.ID],
		})
	}
	sort.Slice(summaries, func(i, j int) bool { return summaries[i].Name < summaries[j].Name })
	return summaries, nil
}

func (s *Service) Profiles(ctx context.Context, accountID string, customerIDs []string) ([]domain.Customer, error) {
	found, err := s.store.Customers(ctx, accountID, customerIDs)
	if err != nil {
		return nil, fmt.Errorf("load customers: %w", err)
	}
	profiles := make([]domain.Customer, 0, len(found))
	for _, id := range customerIDs {
		if customer, ok := found[id]; ok {
			profiles = append(profiles, customer)
		}
	}
	return profiles, nil
}

func countActiveInvoices(invoices []domain.Invoice) map[string]int {
	counts := map[string]int{}
	for _, invoice := range invoices {
		if !invoice.Voided {
			counts[invoice.CustomerID]++
		}
	}
	return counts
}

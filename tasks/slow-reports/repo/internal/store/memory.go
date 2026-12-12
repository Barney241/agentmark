package store

import (
	"context"
	"sort"
	"sync"
	"time"

	"ledgerly/internal/domain"
)

type Memory struct {
	mu        sync.RWMutex
	latency   time.Duration
	customers map[string]map[string]domain.Customer
	invoices  map[string][]domain.Invoice
	payments  map[string][]domain.Payment
}

type Option func(*Memory)

func WithLatency(perQuery time.Duration) Option {
	return func(m *Memory) { m.latency = perQuery }
}

func NewMemory(options ...Option) *Memory {
	memory := &Memory{
		customers: map[string]map[string]domain.Customer{},
		invoices:  map[string][]domain.Invoice{},
		payments:  map[string][]domain.Payment{},
	}
	for _, option := range options {
		option(memory)
	}
	return memory
}

func (m *Memory) PutCustomer(customer domain.Customer) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.customers[customer.AccountID] == nil {
		m.customers[customer.AccountID] = map[string]domain.Customer{}
	}
	m.customers[customer.AccountID][customer.ID] = customer
}

func (m *Memory) DeleteCustomer(accountID, customerID string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.customers[accountID], customerID)
}

func (m *Memory) PutInvoice(invoice domain.Invoice) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.invoices[invoice.AccountID] = append(m.invoices[invoice.AccountID], invoice)
}

func (m *Memory) PutPayment(payment domain.Payment) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.payments[payment.AccountID] = append(m.payments[payment.AccountID], payment)
}

func (m *Memory) Customer(ctx context.Context, accountID, customerID string) (domain.Customer, error) {
	if err := m.roundTrip(ctx); err != nil {
		return domain.Customer{}, err
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	customer, ok := m.customers[accountID][customerID]
	if !ok {
		return domain.Customer{}, ErrNotFound
	}
	return customer, nil
}

func (m *Memory) Customers(ctx context.Context, accountID string, customerIDs []string) (map[string]domain.Customer, error) {
	if err := m.roundTrip(ctx); err != nil {
		return nil, err
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	found := make(map[string]domain.Customer, len(customerIDs))
	for _, id := range customerIDs {
		if customer, ok := m.customers[accountID][id]; ok {
			found[id] = customer
		}
	}
	return found, nil
}

func (m *Memory) ListCustomers(ctx context.Context, accountID string) ([]domain.Customer, error) {
	if err := m.roundTrip(ctx); err != nil {
		return nil, err
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	customers := make([]domain.Customer, 0, len(m.customers[accountID]))
	for _, customer := range m.customers[accountID] {
		customers = append(customers, customer)
	}
	sort.Slice(customers, func(i, j int) bool { return customers[i].ID < customers[j].ID })
	return customers, nil
}

func (m *Memory) Invoices(ctx context.Context, accountID string) ([]domain.Invoice, error) {
	if err := m.roundTrip(ctx); err != nil {
		return nil, err
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	return append([]domain.Invoice(nil), m.invoices[accountID]...), nil
}

func (m *Memory) Payments(ctx context.Context, accountID string) ([]domain.Payment, error) {
	if err := m.roundTrip(ctx); err != nil {
		return nil, err
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	return append([]domain.Payment(nil), m.payments[accountID]...), nil
}

func (m *Memory) roundTrip(ctx context.Context) error {
	if m.latency <= 0 {
		return ctx.Err()
	}
	timer := time.NewTimer(m.latency)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

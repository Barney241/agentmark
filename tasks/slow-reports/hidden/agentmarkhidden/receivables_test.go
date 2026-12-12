package agentmarkhidden_test

import (
	"context"
	"fmt"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"ledgerly/internal/billing"
	"ledgerly/internal/domain"
	"ledgerly/internal/reports"
	"ledgerly/internal/store"
)

var hiddenNow = time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)

func hiddenClock() time.Time { return hiddenNow }

type countingStore struct {
	store.Store
	mu    sync.Mutex
	calls map[string]int
}

func newCountingStore(inner store.Store) *countingStore {
	return &countingStore{Store: inner, calls: map[string]int{}}
}

func (c *countingStore) record(method string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls[method]++
}

func (c *countingStore) total() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	sum := 0
	for _, count := range c.calls {
		sum += count
	}
	return sum
}

func (c *countingStore) snapshot() map[string]int {
	c.mu.Lock()
	defer c.mu.Unlock()
	copied := map[string]int{}
	for method, count := range c.calls {
		copied[method] = count
	}
	return copied
}

func (c *countingStore) Customer(ctx context.Context, accountID, customerID string) (domain.Customer, error) {
	c.record("Customer")
	return c.Store.Customer(ctx, accountID, customerID)
}

func (c *countingStore) Customers(ctx context.Context, accountID string, customerIDs []string) (map[string]domain.Customer, error) {
	c.record("Customers")
	return c.Store.Customers(ctx, accountID, customerIDs)
}

func (c *countingStore) ListCustomers(ctx context.Context, accountID string) ([]domain.Customer, error) {
	c.record("ListCustomers")
	return c.Store.ListCustomers(ctx, accountID)
}

func (c *countingStore) Invoices(ctx context.Context, accountID string) ([]domain.Invoice, error) {
	c.record("Invoices")
	return c.Store.Invoices(ctx, accountID)
}

func (c *countingStore) Payments(ctx context.Context, accountID string) ([]domain.Payment, error) {
	c.record("Payments")
	return c.Store.Payments(ctx, accountID)
}

func bulkAccount(invoices, customers int) *store.Memory {
	memory := store.NewMemory()
	for index := range customers {
		memory.PutCustomer(domain.Customer{ID: fmt.Sprintf("cus_%04d", index), AccountID: "bulk", Name: fmt.Sprintf("Customer %04d", index)})
	}
	for index := range invoices {
		invoice := domain.Invoice{
			ID:         fmt.Sprintf("inv_%07d", index),
			AccountID:  "bulk",
			CustomerID: fmt.Sprintf("cus_%04d", index%customers),
			Number:     fmt.Sprintf("INV-%07d", index),
			IssuedAt:   hiddenNow.AddDate(0, 0, -60+index%50),
			DueAt:      hiddenNow.AddDate(0, 0, -30+index%50),
			Amount:     domain.Money(10_000 + index%977),
		}
		memory.PutInvoice(invoice)
		memory.PutPayment(domain.Payment{ID: fmt.Sprintf("pay_%07d_a", index), AccountID: "bulk", InvoiceID: invoice.ID, Amount: domain.Money(index % 9_000), State: domain.PaymentSettled})
		if index%3 == 0 {
			memory.PutPayment(domain.Payment{ID: fmt.Sprintf("pay_%07d_b", index), AccountID: "bulk", InvoiceID: invoice.ID, Amount: 500, State: domain.PaymentFailed})
		}
	}
	return memory
}

func storeCallsFor(t *testing.T, invoices int, run func(*reports.Service) error) map[string]int {
	t.Helper()
	counter := newCountingStore(bulkAccount(invoices, 40))
	if err := run(reports.NewService(counter, hiddenClock)); err != nil {
		t.Fatal(err)
	}
	return counter.snapshot()
}

func sumCalls(calls map[string]int) int {
	total := 0
	for _, count := range calls {
		total += count
	}
	return total
}

func assertStoreCallsDoNotGrow(t *testing.T, run func(*reports.Service) error) {
	t.Helper()
	small := storeCallsFor(t, 200, run)
	large := storeCallsFor(t, 3_200, run)
	if sumCalls(large) > sumCalls(small) || sumCalls(large) > 6 {
		t.Fatalf("store calls grow with the number of invoices: 200 invoices -> %v, 3200 invoices -> %v", small, large)
	}
}

func TestHiddenReceivablesStoreCallsAreBounded(t *testing.T) {
	assertStoreCallsDoNotGrow(t, func(service *reports.Service) error {
		_, err := service.Receivables(context.Background(), "bulk")
		return err
	})
}

func TestHiddenSearchStoreCallsAreBounded(t *testing.T) {
	assertStoreCallsDoNotGrow(t, func(service *reports.Service) error {
		_, err := service.Search(context.Background(), "bulk", reports.Query{Status: "overdue", Page: 2, PageSize: 25})
		return err
	})
}

func paymentHeavyAccount(invoices, payments int) *store.Memory {
	memory := bulkAccount(invoices, 50)
	for index := range payments - invoices {
		memory.PutPayment(domain.Payment{ID: fmt.Sprintf("pay_hist_%07d", index), AccountID: "bulk", InvoiceID: fmt.Sprintf("arc_%07d", index), Amount: 1_000, State: domain.PaymentSettled})
	}
	return memory
}

func timeReceivables(t *testing.T, account *store.Memory) time.Duration {
	t.Helper()
	service := reports.NewService(account, hiddenClock)
	runtime.GC()
	started := time.Now()
	rows, err := service.Receivables(context.Background(), "bulk")
	elapsed := time.Since(started)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) == 0 {
		t.Fatal("no rows")
	}
	return elapsed
}

func TestHiddenReceivablesScaleWithInvoiceCount(t *testing.T) {
	const (
		payments      = 120_000
		smallInvoices = 100
		scale         = 16
		maxRatio      = 4.0
	)
	small := paymentHeavyAccount(smallInvoices, payments)
	large := paymentHeavyAccount(smallInvoices*scale, payments)
	timeReceivables(t, small)
	smallest, largest := time.Duration(1<<63-1), time.Duration(1<<63-1)
	for range 3 {
		smallest = min(smallest, timeReceivables(t, small))
		largest = min(largest, timeReceivables(t, large))
	}
	ratio := float64(largest) / float64(smallest)
	if ratio > maxRatio {
		t.Fatalf("with the same %d payments on file, %dx more invoices made the report %.1fx slower (limit %.0fx); report time must not grow with invoices x payments", payments, scale, ratio, maxRatio)
	}
}

func settlementAccount() *store.Memory {
	memory := store.NewMemory()
	memory.PutCustomer(domain.Customer{ID: "cus_a", AccountID: "acct", Name: "Acme Wholesale"})
	memory.PutCustomer(domain.Customer{ID: "cus_g", AccountID: "acct", Name: "Globex Supply"})
	memory.PutCustomer(domain.Customer{ID: "cus_i", AccountID: "acct", Name: "Initech Logistics"})
	memory.PutCustomer(domain.Customer{ID: "cus_other", AccountID: "other", Name: "Other Account Ltd"})
	invoices := []domain.Invoice{
		{ID: "inv_partial", CustomerID: "cus_a", Number: "INV-1001", DueAt: hiddenNow.AddDate(0, 0, 10), Amount: 10_000},
		{ID: "inv_over", CustomerID: "cus_a", Number: "INV-1002", DueAt: hiddenNow.AddDate(0, 0, -5), Amount: 5_000},
		{ID: "inv_refund", CustomerID: "cus_g", Number: "INV-1003", DueAt: hiddenNow.AddDate(0, 0, -2), Amount: 8_000},
		{ID: "inv_void", CustomerID: "cus_g", Number: "INV-1004", DueAt: hiddenNow.AddDate(0, 0, 3), Amount: 99_000, Voided: true},
		{ID: "inv_gone", CustomerID: "cus_deleted", Number: "INV-1005", DueAt: hiddenNow.AddDate(0, 0, 20), Amount: 4_000},
		{ID: "inv_open", CustomerID: "cus_i", Number: "INV-1006", DueAt: hiddenNow.AddDate(0, 0, 1), Amount: 7_500},
		{ID: "inv_late", CustomerID: "cus_i", Number: "INV-1007", DueAt: hiddenNow.AddDate(0, 0, -40), Amount: 12_000},
	}
	for _, invoice := range invoices {
		invoice.AccountID = "acct"
		memory.PutInvoice(invoice)
	}
	memory.PutInvoice(domain.Invoice{ID: "inv_foreign", AccountID: "other", CustomerID: "cus_other", Number: "INV-9999", DueAt: hiddenNow, Amount: 1_000})
	payments := []domain.Payment{
		{InvoiceID: "inv_partial", Amount: 2_500, State: domain.PaymentSettled},
		{InvoiceID: "inv_partial", Amount: 7_500, State: domain.PaymentPending},
		{InvoiceID: "inv_partial", Amount: 3_000, State: domain.PaymentFailed},
		{InvoiceID: "inv_over", Amount: 4_000, State: domain.PaymentSettled},
		{InvoiceID: "inv_over", Amount: 2_000, State: domain.PaymentSettled},
		{InvoiceID: "inv_refund", Amount: 8_000, State: domain.PaymentSettled},
		{InvoiceID: "inv_refund", Amount: -3_000, State: domain.PaymentSettled},
		{InvoiceID: "inv_missing", Amount: 50_000, State: domain.PaymentSettled},
		{InvoiceID: "inv_gone", Amount: 1_000, State: domain.PaymentSettled},
	}
	for index, payment := range payments {
		payment.ID = fmt.Sprintf("pay_%d", index)
		payment.AccountID = "acct"
		memory.PutPayment(payment)
	}
	return memory
}

func rowsByNumber(t *testing.T, rows []reports.Row) map[string]reports.Row {
	t.Helper()
	byNumber := map[string]reports.Row{}
	for _, row := range rows {
		byNumber[row.Number] = row
	}
	return byNumber
}

func TestHiddenReceivablesSettlementAmounts(t *testing.T) {
	rows, err := reports.NewService(settlementAccount(), hiddenClock).Receivables(context.Background(), "acct")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]struct {
		paid, outstanding, credit domain.Money
		status                    billing.Status
		customer                  string
	}{
		"INV-1001": {2_500, 7_500, 0, billing.StatusPartiallyPaid, "Acme Wholesale"},
		"INV-1002": {6_000, 0, 1_000, billing.StatusPaid, "Acme Wholesale"},
		"INV-1003": {5_000, 3_000, 0, billing.StatusOverdue, "Globex Supply"},
		"INV-1005": {1_000, 3_000, 0, billing.StatusPartiallyPaid, reports.DeletedCustomerName},
		"INV-1006": {0, 7_500, 0, billing.StatusOpen, "Initech Logistics"},
		"INV-1007": {0, 12_000, 0, billing.StatusOverdue, "Initech Logistics"},
	}
	got := rowsByNumber(t, rows)
	if len(rows) != len(want) {
		t.Fatalf("got %d rows, want %d (voided and other-account invoices must stay out)", len(rows), len(want))
	}
	for number, expected := range want {
		row, ok := got[number]
		if !ok {
			t.Errorf("%s missing", number)
			continue
		}
		if row.Paid != expected.paid || row.Outstanding != expected.outstanding || row.Credit != expected.credit || row.Status != expected.status || row.CustomerName != expected.customer {
			t.Errorf("%s: got paid %v outstanding %v credit %v status %s customer %q", number, row.Paid, row.Outstanding, row.Credit, row.Status, row.CustomerName)
		}
	}
}

func TestHiddenReceivablesOrderedByDueDate(t *testing.T) {
	rows, err := reports.NewService(settlementAccount(), hiddenClock).Receivables(context.Background(), "acct")
	if err != nil {
		t.Fatal(err)
	}
	var numbers []string
	for _, row := range rows {
		numbers = append(numbers, row.Number)
	}
	want := "INV-1007,INV-1002,INV-1003,INV-1006,INV-1001,INV-1005"
	if strings.Join(numbers, ",") != want {
		t.Fatalf("order %s, want %s", strings.Join(numbers, ","), want)
	}
}

func TestHiddenSearchMatchesCustomerNameOrInvoiceNumber(t *testing.T) {
	service := reports.NewService(settlementAccount(), hiddenClock)
	cases := map[string][]string{
		"globex":   {"INV-1003"},
		"ACME":     {"INV-1002", "INV-1001"},
		"inv-1006": {"INV-1006"},
		"  1007 ":  {"INV-1007"},
		"deleted":  {"INV-1005"},
	}
	for text, want := range cases {
		page, err := service.Search(context.Background(), "acct", reports.Query{Text: text})
		if err != nil {
			t.Fatal(err)
		}
		var numbers []string
		for _, row := range page.Rows {
			numbers = append(numbers, row.Number)
		}
		if strings.Join(numbers, ",") != strings.Join(want, ",") || page.Total != len(want) {
			t.Errorf("search %q: got %v (total %d), want %v", text, numbers, page.Total, want)
		}
	}
}

func TestHiddenSearchSummaryCoversAllMatchingRows(t *testing.T) {
	service := reports.NewService(settlementAccount(), hiddenClock)
	page, err := service.Search(context.Background(), "acct", reports.Query{Status: "overdue", PageSize: 1})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Rows) != 1 || page.Total != 2 {
		t.Fatalf("got %d rows, total %d; want 1 row of 2", len(page.Rows), page.Total)
	}
	want := reports.Summary{Count: 2, Amount: 20_000, Paid: 5_000, Outstanding: 15_000}
	if page.Summary != want {
		t.Fatalf("summary %+v, want %+v", page.Summary, want)
	}
}

func TestHiddenSearchPagination(t *testing.T) {
	service := reports.NewService(bulkAccount(120, 7), hiddenClock)
	full, err := service.Receivables(context.Background(), "bulk")
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		query     reports.Query
		wantPage  int
		wantSize  int
		wantFirst int
		wantRows  int
	}{
		{reports.Query{}, 1, 50, 0, 50},
		{reports.Query{Page: 3}, 3, 50, 100, 20},
		{reports.Query{Page: 4}, 4, 50, 0, 0},
		{reports.Query{Page: 2, PageSize: 7}, 2, 7, 7, 7},
		{reports.Query{PageSize: 500}, 1, 200, 0, 120},
	}
	for _, c := range cases {
		page, err := service.Search(context.Background(), "bulk", c.query)
		if err != nil {
			t.Fatal(err)
		}
		if page.Page != c.wantPage || page.PageSize != c.wantSize || page.Total != 120 || len(page.Rows) != c.wantRows {
			t.Errorf("query %+v: page %d size %d total %d rows %d", c.query, page.Page, page.PageSize, page.Total, len(page.Rows))
			continue
		}
		if c.wantRows > 0 && page.Rows[0].InvoiceID != full[c.wantFirst].InvoiceID {
			t.Errorf("query %+v: first row %s, want %s", c.query, page.Rows[0].InvoiceID, full[c.wantFirst].InvoiceID)
		}
	}
}

func TestHiddenSearchSortKeys(t *testing.T) {
	service := reports.NewService(settlementAccount(), hiddenClock)
	cases := map[reports.SortKey]string{
		reports.SortOutstandingDescending: "INV-1007",
		reports.SortAmountAscending:       "INV-1005",
		reports.SortDueDescending:         "INV-1005",
		reports.SortCustomer:              "INV-1002",
	}
	for key, wantFirst := range cases {
		page, err := service.Search(context.Background(), "acct", reports.Query{Sort: key})
		if err != nil {
			t.Fatal(err)
		}
		if len(page.Rows) == 0 || page.Rows[0].Number != wantFirst {
			t.Errorf("sort %s: first row %v, want %s", key, page.Rows, wantFirst)
		}
	}
	if _, err := service.Search(context.Background(), "acct", reports.Query{Sort: "colour"}); err == nil {
		t.Error("unknown sort key accepted")
	}
}

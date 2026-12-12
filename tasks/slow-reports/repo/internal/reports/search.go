package reports

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"ledgerly/internal/billing"
	"ledgerly/internal/domain"
)

const (
	DefaultPageSize = 50
	MaxPageSize     = 200
)

var ErrInvalidQuery = errors.New("invalid query")

type Query struct {
	Status   string
	Text     string
	Sort     SortKey
	Page     int
	PageSize int
}

type Summary struct {
	Count       int
	Amount      domain.Money
	Paid        domain.Money
	Outstanding domain.Money
}

type Page struct {
	Rows     []Row
	Page     int
	PageSize int
	Total    int
	Summary  Summary
}

func (s *Service) Search(ctx context.Context, accountID string, query Query) (Page, error) {
	query, err := normalize(query)
	if err != nil {
		return Page{}, err
	}
	rows, err := s.Receivables(ctx, accountID)
	if err != nil {
		return Page{}, err
	}
	matching := make([]Row, 0, len(rows))
	for _, row := range rows {
		if matches(row, query) {
			matching = append(matching, row)
		}
	}
	sortRows(matching, query.Sort)
	return Page{
		Rows:     pageOf(matching, query.Page, query.PageSize),
		Page:     query.Page,
		PageSize: query.PageSize,
		Total:    len(matching),
		Summary:  summarize(matching),
	}, nil
}

func normalize(query Query) (Query, error) {
	if query.Status == "all" {
		query.Status = ""
	}
	if query.Status != "" && !slices.Contains(billing.Statuses, billing.Status(query.Status)) {
		return Query{}, fmt.Errorf("%w: unknown status %q", ErrInvalidQuery, query.Status)
	}
	if query.Sort == "" {
		query.Sort = SortDueAscending
	}
	if !slices.Contains(SortKeys, query.Sort) {
		return Query{}, fmt.Errorf("%w: unknown sort %q", ErrInvalidQuery, query.Sort)
	}
	if query.Page < 0 || query.PageSize < 0 {
		return Query{}, fmt.Errorf("%w: page and pageSize must not be negative", ErrInvalidQuery)
	}
	if query.Page == 0 {
		query.Page = 1
	}
	if query.PageSize == 0 {
		query.PageSize = DefaultPageSize
	}
	query.PageSize = min(query.PageSize, MaxPageSize)
	query.Text = strings.TrimSpace(query.Text)
	return query, nil
}

func matches(row Row, query Query) bool {
	if query.Status != "" && string(row.Status) != query.Status {
		return false
	}
	if query.Text == "" {
		return true
	}
	return strings.Contains(strings.ToLower(row.Number), strings.ToLower(query.Text))
}

func pageOf(rows []Row, page, pageSize int) []Row {
	start := (page - 1) * pageSize
	if start >= len(rows) {
		return []Row{}
	}
	end := min(start+pageSize, len(rows))
	return rows[start:end]
}

func summarize(rows []Row) Summary {
	summary := Summary{Count: len(rows)}
	for _, row := range rows {
		summary.Amount += row.Amount
		summary.Paid += row.Paid
		summary.Outstanding += row.Outstanding
	}
	return summary
}

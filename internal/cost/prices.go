package cost

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"path"
	"sort"
	"strings"

	"github.com/Barney241/agentmark/internal/model"
)

const DefaultModel = "default"

//go:embed prices.json
var embeddedPrices []byte

type PriceRow struct {
	Model          string  `json:"model"`
	Provider       string  `json:"provider"`
	Input          float64 `json:"input"`
	Output         float64 `json:"output"`
	CacheWrite5m   float64 `json:"cache_write_5m"`
	CacheWrite1h   float64 `json:"cache_write_1h"`
	CacheRead      float64 `json:"cache_read"`
	FastMultiplier float64 `json:"fast_multiplier"`
	ContextWindow  int     `json:"context_window"`
	SourceRef      string  `json:"source_ref"`
}

type PriceFile struct {
	Source       string     `json:"source"`
	SourceSHA256 string     `json:"source_sha256"`
	Rows         []PriceRow `json:"rows"`
}

func Snapshot() (PriceFile, error) {
	var file PriceFile
	if err := json.Unmarshal(embeddedPrices, &file); err != nil {
		return file, fmt.Errorf("prices.json: %w", err)
	}
	return file, nil
}

func (r PriceRow) Price(origin model.PriceOrigin) model.ModelPrice {
	return model.ModelPrice{
		Model: r.Model, Provider: r.Provider, Input: r.Input, Output: r.Output,
		CacheWrite5m: r.CacheWrite5m, CacheWrite1h: r.CacheWrite1h, CacheRead: r.CacheRead,
		FastMultiplier: r.FastMultiplier, ContextWindow: r.ContextWindow, Origin: origin, SourceRef: r.SourceRef,
	}
}

type Table struct {
	exact    map[string]model.ModelPrice
	globs    []model.ModelPrice
	fallback *model.ModelPrice
}

func NewTable(rows []model.ModelPrice) *Table {
	table := &Table{exact: map[string]model.ModelPrice{}}
	for _, row := range rows {
		key := strings.ToLower(strings.TrimSpace(row.Model))
		switch {
		case key == DefaultModel:
			fallback := row
			table.fallback = &fallback
		case strings.ContainsAny(key, "*?["):
			row.Model = key
			table.globs = append(table.globs, row)
		default:
			table.exact[key] = row
		}
	}
	sort.SliceStable(table.globs, func(i, j int) bool { return len(table.globs[i].Model) > len(table.globs[j].Model) })
	return table
}

func EmbeddedTable() *Table {
	file, err := Snapshot()
	if err != nil {
		return NewTable(nil)
	}
	rows := make([]model.ModelPrice, 0, len(file.Rows))
	for _, row := range file.Rows {
		rows = append(rows, row.Price(model.PriceSeed))
	}
	return NewTable(rows)
}

func (t *Table) Lookup(modelID string) (model.ModelPrice, bool) {
	key := strings.ToLower(strings.TrimSpace(modelID))
	if row, ok := t.exact[key]; ok {
		return row, true
	}
	for _, row := range t.globs {
		if matched, err := path.Match(row.Model, key); err == nil && matched {
			return row, true
		}
	}
	if t.fallback != nil {
		return *t.fallback, false
	}
	return model.ModelPrice{}, false
}

func (t *Table) EventCost(modelID string, usage model.Usage) (float64, bool) {
	row, matched := t.Lookup(modelID)
	return UsageCost(row, usage), matched
}

func (t *Table) ContextWindow(modelID string) int {
	row, _ := t.Lookup(modelID)
	return row.ContextWindow
}

func UsageCost(row model.ModelPrice, usage model.Usage) float64 {
	usd := (float64(usage.Input)*row.Input +
		float64(usage.CacheWrite5m)*row.CacheWrite5m +
		float64(usage.CacheWrite1h)*row.CacheWrite1h +
		float64(usage.CacheRead)*row.CacheRead +
		float64(usage.Output)*row.Output) / 1e6
	if usage.Speed == "fast" {
		usd *= FastMultiplier(row)
	}
	return usd
}

func FastMultiplier(row model.ModelPrice) float64 {
	if row.FastMultiplier <= 0 {
		return 1
	}
	return row.FastMultiplier
}

func Matches(pattern, modelID string) bool {
	pattern, modelID = strings.ToLower(pattern), strings.ToLower(modelID)
	if pattern == modelID {
		return true
	}
	matched, err := path.Match(pattern, modelID)
	return err == nil && matched
}

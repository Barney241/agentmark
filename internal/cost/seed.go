package cost

import (
	"database/sql"
	"errors"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"

	"github.com/Barney241/agentmark/internal/model"
	"github.com/Barney241/agentmark/internal/registry/boot"
)

const pricesCollection = "model_prices"

func init() {
	boot.Register(boot.Hook{Name: "cost.prices", Order: 10, Run: func(app core.App) error {
		if err := SeedPrices(app); err != nil {
			return err
		}
		return UseStoredPrices(app)
	}})
}

func SeedPrices(app core.App) error {
	snapshot, err := Snapshot()
	if err != nil {
		return err
	}
	return app.RunInTransaction(func(tx core.App) error {
		collection, err := tx.FindCollectionByNameOrId(pricesCollection)
		if err != nil {
			return err
		}
		for _, row := range snapshot.Rows {
			record, err := tx.FindFirstRecordByFilter(pricesCollection, "model = {:model}", dbx.Params{"model": row.Model})
			switch {
			case errors.Is(err, sql.ErrNoRows):
				record = core.NewRecord(collection)
			case err != nil:
				return err
			case record.GetString("origin") == string(model.PriceAdmin):
				continue
			}
			seed := row.Price(model.PriceSeed)
			if !record.IsNew() && sameSeed(priceFromRecord(record), seed) {
				continue
			}
			setPriceFields(record, seed)
			if err := tx.Save(record); err != nil {
				return err
			}
		}
		return nil
	})
}

func sameSeed(stored, seed model.ModelPrice) bool {
	stored.Base = seed.Base
	return stored == seed
}

func setPriceFields(record *core.Record, price model.ModelPrice) {
	record.Set("model", price.Model)
	record.Set("provider", price.Provider)
	record.Set("input", price.Input)
	record.Set("output", price.Output)
	record.Set("cache_write_5m", price.CacheWrite5m)
	record.Set("cache_write_1h", price.CacheWrite1h)
	record.Set("cache_read", price.CacheRead)
	record.Set("fast_multiplier", price.FastMultiplier)
	record.Set("context_window", price.ContextWindow)
	record.Set("origin", string(price.Origin))
	record.Set("source_ref", price.SourceRef)
}

func priceFromRecord(record *core.Record) model.ModelPrice {
	return model.ModelPrice{
		Base:           model.Base{ID: record.Id},
		Model:          record.GetString("model"),
		Provider:       record.GetString("provider"),
		Input:          record.GetFloat("input"),
		Output:         record.GetFloat("output"),
		CacheWrite5m:   record.GetFloat("cache_write_5m"),
		CacheWrite1h:   record.GetFloat("cache_write_1h"),
		CacheRead:      record.GetFloat("cache_read"),
		FastMultiplier: record.GetFloat("fast_multiplier"),
		ContextWindow:  record.GetInt("context_window"),
		Origin:         model.PriceOrigin(record.GetString("origin")),
		SourceRef:      record.GetString("source_ref"),
	}
}

func StoredPrices(app core.App) ([]model.ModelPrice, error) {
	records, err := app.FindRecordsByFilter(pricesCollection, "", "model", 0, 0)
	if err != nil {
		return nil, err
	}
	prices := make([]model.ModelPrice, 0, len(records))
	for _, record := range records {
		prices = append(prices, priceFromRecord(record))
	}
	return prices, nil
}

func LoadTable(app core.App) (*Table, error) {
	prices, err := StoredPrices(app)
	if err != nil {
		return nil, err
	}
	return NewTable(prices), nil
}

func UseStoredPrices(app core.App) error {
	table, err := LoadTable(app)
	if err != nil {
		return err
	}
	Default.Use(table)
	return nil
}

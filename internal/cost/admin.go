package cost

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"

	"github.com/Barney241/agentmark/internal/model"
	"github.com/Barney241/agentmark/internal/registry/routes"
	"github.com/Barney241/agentmark/internal/store"
)

const (
	PricesPath    = "/api/am/admin/prices"
	PricePath     = "/api/am/admin/prices/{id}"
	RecomputePath = "/api/am/admin/prices/recompute"

	ActionPriceCreate      = "price.create"
	ActionPriceUpdate      = "price.update"
	ActionMetricsRecompute = "metrics.recompute"
)

func init() {
	routes.Register(routes.Route{Audience: routes.Admin, Method: http.MethodGet, Path: PricesPath, Handle: listPrices})
	routes.Register(routes.Route{Audience: routes.Admin, Method: http.MethodPost, Path: PricesPath, Handle: createPrice})
	routes.Register(routes.Route{Audience: routes.Admin, Method: http.MethodPatch, Path: PricePath, Handle: updatePrice})
	routes.Register(routes.Route{Audience: routes.Admin, Method: http.MethodPost, Path: RecomputePath, Handle: recompute})
}

type priceChange struct {
	Model          *string  `json:"model"`
	Provider       *string  `json:"provider"`
	Input          *float64 `json:"input"`
	Output         *float64 `json:"output"`
	CacheWrite5m   *float64 `json:"cache_write_5m"`
	CacheWrite1h   *float64 `json:"cache_write_1h"`
	CacheRead      *float64 `json:"cache_read"`
	FastMultiplier *float64 `json:"fast_multiplier"`
	ContextWindow  *int     `json:"context_window"`
	SourceRef      *string  `json:"source_ref"`
}

type recomputeRequest struct {
	Model   string `json:"model"`
	PriceID string `json:"price_id"`
}

func listPrices(e *core.RequestEvent) error {
	prices, err := StoredPrices(e.App)
	if err != nil {
		return e.InternalServerError("", err)
	}
	return e.JSON(http.StatusOK, map[string]any{"prices": prices})
}

func createPrice(e *core.RequestEvent) error {
	var change priceChange
	if err := json.NewDecoder(e.Request.Body).Decode(&change); err != nil {
		return badRequest(e, "invalid_json", err.Error())
	}
	if change.Model == nil || strings.TrimSpace(*change.Model) == "" {
		return badRequest(e, "invalid_price", "model is required")
	}
	price := model.ModelPrice{Model: strings.TrimSpace(*change.Model), FastMultiplier: 1}
	if message := change.apply(&price); message != "" {
		return badRequest(e, "invalid_price", message)
	}
	if _, err := e.App.FindFirstRecordByFilter(pricesCollection, "model = {:model}", dbx.Params{"model": price.Model}); err == nil {
		return e.JSON(http.StatusConflict, map[string]string{"error": "price_exists", "message": "a price row for this model already exists"})
	}
	collection, err := e.App.FindCollectionByNameOrId(pricesCollection)
	if err != nil {
		return e.InternalServerError("", err)
	}
	record := core.NewRecord(collection)
	price.Origin = model.PriceAdmin
	setPriceFields(record, price)
	if err := e.App.Save(record); err != nil {
		return e.InternalServerError("", err)
	}
	created := priceFromRecord(record)
	if err := store.Audit(e.App, e, store.AuditEntry{Action: ActionPriceCreate, Target: pricesCollection + "/" + record.Id, After: priceMap(created)}); err != nil {
		return e.InternalServerError("", err)
	}
	return pricesChanged(e, http.StatusCreated, created)
}

func updatePrice(e *core.RequestEvent) error {
	record, err := e.App.FindRecordById(pricesCollection, e.Request.PathValue("id"))
	if err != nil {
		return e.JSON(http.StatusNotFound, map[string]string{"error": "not_found", "message": "price row not found"})
	}
	var change priceChange
	if err := json.NewDecoder(e.Request.Body).Decode(&change); err != nil {
		return badRequest(e, "invalid_json", err.Error())
	}
	before := priceFromRecord(record)
	after := before
	if change.Model != nil && strings.TrimSpace(*change.Model) != before.Model {
		return badRequest(e, "invalid_price", "model cannot be renamed; add a new row instead")
	}
	if message := change.apply(&after); message != "" {
		return badRequest(e, "invalid_price", message)
	}
	after.Origin = model.PriceAdmin
	setPriceFields(record, after)
	if err := e.App.Save(record); err != nil {
		return e.InternalServerError("", err)
	}
	if err := store.Audit(e.App, e, store.AuditEntry{
		Action: ActionPriceUpdate, Target: pricesCollection + "/" + record.Id,
		Before: priceMap(before), After: priceMap(after),
	}); err != nil {
		return e.InternalServerError("", err)
	}
	return pricesChanged(e, http.StatusOK, priceFromRecord(record))
}

func pricesChanged(e *core.RequestEvent, status int, price model.ModelPrice) error {
	if err := UseStoredPrices(e.App); err != nil {
		return e.InternalServerError("", err)
	}
	affected, err := AffectedAssignments(e.App, price.Model)
	if err != nil {
		return e.InternalServerError("", err)
	}
	return e.JSON(status, map[string]any{"price": price, "affected": len(affected), "recompute": RecomputePath})
}

func recompute(e *core.RequestEvent) error {
	var request recomputeRequest
	if e.Request.ContentLength != 0 {
		if err := json.NewDecoder(e.Request.Body).Decode(&request); err != nil {
			return badRequest(e, "invalid_json", err.Error())
		}
	}
	if request.PriceID != "" {
		record, err := e.App.FindRecordById(pricesCollection, request.PriceID)
		if err != nil {
			return e.JSON(http.StatusNotFound, map[string]string{"error": "not_found", "message": "price row not found"})
		}
		request.Model = record.GetString("model")
	}
	affected, err := AffectedAssignments(e.App, request.Model)
	if err != nil {
		return e.InternalServerError("", err)
	}
	queued, err := EnqueueMetrics(e.App, affected)
	if err != nil {
		return e.InternalServerError("", err)
	}
	if err := store.Audit(e.App, e, store.AuditEntry{
		Action: ActionMetricsRecompute, Target: pricesCollection + "/" + request.Model,
		After: map[string]any{"model": request.Model, "affected": len(affected), "queued": queued},
	}); err != nil {
		return e.InternalServerError("", err)
	}
	return e.JSON(http.StatusAccepted, map[string]any{"affected": len(affected), "queued": queued})
}

func (c priceChange) apply(price *model.ModelPrice) string {
	numbers := []struct {
		value  *float64
		target *float64
		name   string
	}{
		{c.Input, &price.Input, "input"},
		{c.Output, &price.Output, "output"},
		{c.CacheWrite5m, &price.CacheWrite5m, "cache_write_5m"},
		{c.CacheWrite1h, &price.CacheWrite1h, "cache_write_1h"},
		{c.CacheRead, &price.CacheRead, "cache_read"},
		{c.FastMultiplier, &price.FastMultiplier, "fast_multiplier"},
	}
	for _, number := range numbers {
		if number.value == nil {
			continue
		}
		if *number.value < 0 {
			return number.name + " must not be negative"
		}
		*number.target = *number.value
	}
	if c.ContextWindow != nil {
		if *c.ContextWindow < 0 {
			return "context_window must not be negative"
		}
		price.ContextWindow = *c.ContextWindow
	}
	if c.Provider != nil {
		price.Provider = *c.Provider
	}
	if c.SourceRef != nil {
		price.SourceRef = *c.SourceRef
	}
	return ""
}

func priceMap(price model.ModelPrice) map[string]any {
	return map[string]any{
		"model": price.Model, "provider": price.Provider, "input": price.Input, "output": price.Output,
		"cache_write_5m": price.CacheWrite5m, "cache_write_1h": price.CacheWrite1h, "cache_read": price.CacheRead,
		"fast_multiplier": price.FastMultiplier, "context_window": price.ContextWindow, "origin": price.Origin,
	}
}

func badRequest(e *core.RequestEvent, code, message string) error {
	return e.JSON(http.StatusBadRequest, map[string]string{"error": code, "message": message})
}

func AffectedAssignments(app core.App, priceModel string) ([]string, error) {
	records, err := app.FindRecordsByFilter("results", "metrics != '' && metrics != 'null'", "created", 0, 0)
	if err != nil {
		return nil, err
	}
	var affected []string
	for _, record := range records {
		var metrics model.TaskMetrics
		if record.UnmarshalJSONField("metrics", &metrics) != nil {
			continue
		}
		if priceModel == "" || usesPrice(metrics, priceModel) {
			affected = append(affected, record.GetString("assignment_task"))
		}
	}
	return affected, nil
}

func usesPrice(metrics model.TaskMetrics, priceModel string) bool {
	if strings.EqualFold(priceModel, DefaultModel) {
		return len(metrics.UnpricedModels) > 0
	}
	for _, used := range append(append([]string{}, metrics.Models...), metrics.UnpricedModels...) {
		if Matches(priceModel, used) {
			return true
		}
	}
	return false
}

func EnqueueMetrics(app core.App, assignmentTasks []string) (int, error) {
	collection, err := app.FindCollectionByNameOrId("jobs")
	if err != nil {
		return 0, err
	}
	queued := 0
	for _, assignmentTask := range assignmentTasks {
		_, err := app.FindFirstRecordByFilter("jobs",
			"assignment_task = {:at} && kind = {:kind} && (status = 'queued' || status = 'running')",
			dbx.Params{"at": assignmentTask, "kind": string(model.JobMetrics)})
		if err == nil {
			continue
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return queued, err
		}
		job := core.NewRecord(collection)
		job.Set("kind", string(model.JobMetrics))
		job.Set("status", string(model.JobQueued))
		job.Set("attempts", 0)
		job.Set("run_after", time.Now().UTC())
		job.Set("assignment_task", assignmentTask)
		if err := app.Save(job); err != nil {
			return queued, err
		}
		queued++
	}
	return queued, nil
}

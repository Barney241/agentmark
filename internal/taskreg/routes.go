package taskreg

import (
	"net/http"

	"github.com/pocketbase/pocketbase/core"

	"github.com/Barney241/agentmark/internal/model"
	"github.com/Barney241/agentmark/internal/registry/routes"
	"github.com/Barney241/agentmark/internal/store"
)

type CalibrationCard struct {
	Status          string  `json:"status"`
	OneShotPassRate float64 `json:"one_shot_pass_rate"`
	MedianMin       float64 `json:"median_min"`
	MedianCostUSD   float64 `json:"median_cost_usd"`
}

type Card struct {
	TaskID       string          `json:"task_id"`
	Title        string          `json:"title"`
	Area         string          `json:"area"`
	Stack        []string        `json:"stack"`
	Tier         string          `json:"tier"`
	Minutes      int             `json:"minutes"`
	SetupMinutes int             `json:"setup_minutes"`
	Calibration  CalibrationCard `json:"calibration"`
}

func init() {
	routes.Register(routes.Route{Audience: routes.Public, Method: http.MethodGet, Path: "/api/am/tasks", Handle: listPublic})
	routes.Register(routes.Route{Audience: routes.Admin, Method: http.MethodPost, Path: "/api/am/admin/tasks/sync", Handle: adminSync})
}

func listPublic(e *core.RequestEvent) error {
	cards, err := PublicCards(e.App)
	if err != nil {
		return e.InternalServerError("", err)
	}
	return e.JSON(http.StatusOK, cards)
}

func PublicCards(app core.App) ([]Card, error) {
	records, err := app.FindRecordsByFilter(tasksCollection, "public = true && active = true && disabled = false", "task_id", 0, 0)
	if err != nil {
		return nil, err
	}
	cards := make([]Card, 0, len(records))
	for _, record := range records {
		card := Card{
			TaskID:       record.GetString("task_id"),
			Title:        record.GetString("title"),
			Area:         record.GetString("area"),
			Stack:        []string{},
			Tier:         record.GetString("tier"),
			Minutes:      record.GetInt("minutes"),
			SetupMinutes: record.GetInt("setup_minutes"),
			Calibration:  CalibrationCard{Status: record.GetString("calibration_status")},
		}
		_ = record.UnmarshalJSONField("stack", &card.Stack)
		var calibration model.Calibration
		if record.UnmarshalJSONField("calibration", &calibration) == nil {
			card.Calibration.OneShotPassRate = calibration.Medians.OneShotPassRate
			card.Calibration.MedianMin = calibration.Medians.Minutes
			card.Calibration.MedianCostUSD = calibration.Medians.CostUSD
		}
		cards = append(cards, card)
	}
	return cards, nil
}

func adminSync(e *core.RequestEvent) error {
	result, err := Sync(e.Request.Context(), e.App)
	if err != nil {
		return e.InternalServerError("", err)
	}
	if err := store.Audit(e.App, e, store.AuditEntry{
		Action: "tasks.sync",
		Target: "tasks/*",
		After:  map[string]any{"added": result.Added, "updated": result.Updated, "deactivated": result.Deactivated, "rejected": result.Rejected},
	}); err != nil {
		return e.InternalServerError("", err)
	}
	return e.JSON(http.StatusOK, result)
}

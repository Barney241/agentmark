package admin

import (
	"encoding/json"
	"net/http"

	"github.com/pocketbase/pocketbase/core"

	"github.com/Barney241/agentmark/internal/registry/routes"
)

const (
	SettingsPath          = "/api/am/admin/settings"
	ActionSettingsUpdate  = "settings.update"
	DefaultRetentionDays  = 30
	maxSettingsWorkers    = 32
	maxRetentionDaysLimit = 3650
)

var settingsFields = []string{
	"judge_model", "judge_confirm_model", "judge_temperature", "workers_tests", "workers_judge",
	"default_retention_days", "model_epoch",
}

func init() {
	routes.Register(routes.Route{Audience: routes.Admin, Method: http.MethodGet, Path: SettingsPath, Handle: getSettings})
	routes.Register(routes.Route{Audience: routes.Admin, Method: http.MethodPatch, Path: SettingsPath, Handle: patchSettings})
}

func SettingsRow(app core.App) (*core.Record, error) {
	rows, err := app.FindRecordsByFilter("settings", "", "created", 1, 0)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		collection, err := app.FindCollectionByNameOrId("settings")
		if err != nil {
			return nil, err
		}
		row := core.NewRecord(collection)
		row.Set("default_retention_days", DefaultRetentionDays)
		return row, app.Save(row)
	}
	return rows[0], nil
}

func DefaultRetention(app core.App) int {
	row, err := SettingsRow(app)
	if err != nil || row.GetInt("default_retention_days") <= 0 {
		return DefaultRetentionDays
	}
	return row.GetInt("default_retention_days")
}

func getSettings(e *core.RequestEvent) error {
	row, err := SettingsRow(e.App)
	if err != nil {
		return e.InternalServerError("", err)
	}
	return e.JSON(http.StatusOK, snapshot(row, settingsFields...))
}

type settingsPatch struct {
	JudgeModel           *string          `json:"judge_model"`
	JudgeConfirmModel    *string          `json:"judge_confirm_model"`
	JudgeTemperature     *json.RawMessage `json:"judge_temperature"`
	WorkersTests         *int             `json:"workers_tests"`
	WorkersJudge         *int             `json:"workers_judge"`
	DefaultRetentionDays *int             `json:"default_retention_days"`
	ModelEpoch           *string          `json:"model_epoch"`
}

func patchSettings(e *core.RequestEvent) error {
	var patch settingsPatch
	if err := decodeJSON(e, &patch); err != nil {
		return fail(e, http.StatusBadRequest, ErrInvalidPayload, "invalid JSON body")
	}
	row, err := SettingsRow(e.App)
	if err != nil {
		return e.InternalServerError("", err)
	}
	before := snapshot(row, settingsFields...)
	if problem := applySettings(row, patch); problem != "" {
		return fail(e, http.StatusUnprocessableEntity, ErrInvalidPayload, problem)
	}
	if err := e.App.Save(row); err != nil {
		return e.InternalServerError("", err)
	}
	after := snapshot(row, settingsFields...)
	if err := audit(e, ActionSettingsUpdate, "settings/"+row.Id, before, after, ""); err != nil {
		return e.InternalServerError("", err)
	}
	return e.JSON(http.StatusOK, after)
}

func applySettings(row *core.Record, patch settingsPatch) string {
	if patch.JudgeModel != nil {
		row.Set("judge_model", *patch.JudgeModel)
	}
	if patch.JudgeConfirmModel != nil {
		row.Set("judge_confirm_model", *patch.JudgeConfirmModel)
	}
	if patch.JudgeTemperature != nil {
		var temperature *float64
		if err := json.Unmarshal(*patch.JudgeTemperature, &temperature); err != nil || (temperature != nil && (*temperature < 0 || *temperature > 1)) {
			return "judge_temperature must be empty or between 0 and 1"
		}
		row.Set("judge_temperature", temperature)
	}
	for name, value := range map[string]*int{"workers_tests": patch.WorkersTests, "workers_judge": patch.WorkersJudge} {
		if value == nil {
			continue
		}
		if *value < 1 || *value > maxSettingsWorkers {
			return name + " must be between 1 and 32"
		}
		row.Set(name, *value)
	}
	if patch.DefaultRetentionDays != nil {
		if *patch.DefaultRetentionDays < 1 || *patch.DefaultRetentionDays > maxRetentionDaysLimit {
			return "default_retention_days must be between 1 and 3650"
		}
		row.Set("default_retention_days", *patch.DefaultRetentionDays)
	}
	if patch.ModelEpoch != nil {
		row.Set("model_epoch", *patch.ModelEpoch)
	}
	return ""
}

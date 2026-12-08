package judge

import (
	"github.com/Barney241/agentmark/internal/model"
	"strings"

	"github.com/pocketbase/pocketbase/core"

	"github.com/Barney241/agentmark/internal/config"
)

type jobPayload struct {
	Model string               `json:"model,omitempty"`
	Waits int                  `json:"waits,omitempty"`
	Saved *model.JudgeVerdicts `json:"saved,omitempty"`
}

func (p jobPayload) savedVerdicts() model.JudgeVerdicts {
	if p.Saved == nil {
		return model.JudgeVerdicts{}
	}
	return *p.Saved
}

func payloadOf(job *core.Record) jobPayload {
	var payload jobPayload
	if job != nil {
		_ = job.UnmarshalJSONField("payload", &payload)
	}
	return payload
}

func settingsRow(app core.App) *core.Record {
	rows, err := app.FindRecordsByFilter("settings", "", "created", 1, 0)
	if err != nil || len(rows) == 0 {
		return nil
	}
	return rows[0]
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value = strings.TrimSpace(value); value != "" {
			return value
		}
	}
	return ""
}

func sessionJudgeModel(app core.App, atID string) string {
	at, err := app.FindRecordById("assignment_tasks", atID)
	if err != nil {
		return ""
	}
	run, err := app.FindRecordById("runs", at.GetString("run"))
	if err != nil {
		return ""
	}
	session, err := app.FindRecordById("sessions", run.GetString("session"))
	if err != nil {
		return ""
	}
	return session.GetString("judge_model")
}

func Temperature(app core.App) *float64 {
	row := settingsRow(app)
	if row == nil {
		return nil
	}
	var temperature *float64
	if row.UnmarshalJSONField("judge_temperature", &temperature) != nil {
		return nil
	}
	return temperature
}

func JudgeModel(app core.App, atID, override string) string {
	var settingsModel string
	if row := settingsRow(app); row != nil {
		settingsModel = row.GetString("judge_model")
	}
	return firstNonEmpty(override, sessionJudgeModel(app, atID), settingsModel, config.From(app.Store()).JudgeModel, config.DefaultJudgeModel)
}

func ConfirmModel(app core.App, judgeModel string) string {
	var settingsModel string
	if row := settingsRow(app); row != nil {
		settingsModel = row.GetString("judge_confirm_model")
	}
	return firstNonEmpty(settingsModel, config.From(app.Store()).JudgeConfirmModel, judgeModel, config.DefaultJudgeModel)
}

func JudgeSettings(app core.App, atID string, job *core.Record) Settings {
	return Settings{Model: JudgeModel(app, atID, payloadOf(job).Model), Temperature: Temperature(app)}
}

package web

import (
	"github.com/pocketbase/pocketbase/core"

	"github.com/Barney241/agentmark/internal/registry"
)

type Viewer struct {
	ParticipantID string
	Name          string
	SessionCode   string
}

type ViewerLookup func(e *core.RequestEvent) *Viewer

var Viewers = registry.NewSlot[ViewerLookup](func(*core.RequestEvent) *Viewer { return nil })

func currentViewer(e *core.RequestEvent) *Viewer { return Viewers.Get()(e) }

func (v *Viewer) watches(sessionCode string) bool {
	return v != nil && v.SessionCode != "" && v.SessionCode == sessionCode
}

func (v *Viewer) owns(app core.App, report *core.Record) bool {
	if v == nil {
		return false
	}
	run, err := app.FindRecordById("runs", report.GetString("run"))
	return err == nil && run.GetString("participant") == v.ParticipantID
}

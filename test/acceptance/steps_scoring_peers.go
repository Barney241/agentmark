package acceptance

import (
	"fmt"
	"time"

	"github.com/cucumber/godog"
	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/types"

	"github.com/Barney241/agentmark/internal/apptest"
	"github.com/Barney241/agentmark/internal/grade"
	"github.com/Barney241/agentmark/internal/model"
	"github.com/Barney241/agentmark/internal/score"
)

type peerState struct {
	assignments []*core.Record
	flagged     map[string]model.FlagKind
}

func (w *world) registerScoringPeers(sc *godog.ScenarioContext) {
	sc.Step(`^4 submissions of the task pass the gate, one with a confirmed test_tamper and one with a confirmed judge injection$`, w.peersWithManipulation)
	sc.Step(`^only the 2 clean ones count as peers, too few for a session median$`, w.manipulatedPeersExcluded)
}

func (w *world) peersWithManipulation() error {
	if err := w.sync(); err != nil {
		return err
	}
	task, err := w.app.FindFirstRecordByFilter("tasks", "active = true", nil)
	if err != nil {
		return err
	}
	w.peers = peerState{flagged: map[string]model.FlagKind{}}
	return w.withT(func(t *testingT) {
		session := apptest.Save(t, w.app, "sessions", map[string]any{"code": "PEER-GATE", "title": "Peers", "status": "open", "n_tasks": 1})
		for i, name := range []string{"Ada", "Bob", "Cyd", "Dee"} {
			participant := apptest.Save(t, w.app, "participants", map[string]any{"session": session.Id, "email": fmt.Sprintf("peer%d@example.com", i), "display_name": name})
			run := apptest.Save(t, w.app, "runs", map[string]any{"session": session.Id, "participant": participant.Id, "status": "finished", "started_at": time.Now().UTC().Add(-time.Hour)})
			at := apptest.Save(t, w.app, "assignment_tasks", map[string]any{
				"run": run.Id, "task": task.Id, "content_hash": task.GetString("content_hash"), "position": 1, "status": "graded",
				"task_token": fmt.Sprintf("amt_peer%d", i), "canary_token": fmt.Sprintf("can_peer%d", i),
			})
			insertSubmissionWithoutGrading(t, w.app, at.Id)
			apptest.Save(t, w.app, "results", map[string]any{
				"assignment_task": at.Id,
				"stage":           model.Stages{Rules: model.StageDone, Tests: model.StageDone, Metrics: model.StageDone, Judge: model.StageDone, Score: model.StageDone},
				"tests":           model.TestResults{Passed: 9, Total: 9, BuildOK: true, Applied: true},
				"metrics":         model.TaskMetrics{CostUSD: 1.0 + float64(i), ActiveS: 600},
				"scores":          model.Scores{Correctness: score.MaxCorrectness, Penalties: []model.Penalty{}},
			})
			w.peers.assignments = append(w.peers.assignments, at)
		}
		for at, kind := range map[*core.Record]model.FlagKind{w.peers.assignments[2]: model.FlagTamper, w.peers.assignments[3]: model.FlagInjection} {
			apptest.Save(t, w.app, "flags", map[string]any{"assignment_task": at.Id, "kind": string(kind), "status": string(model.FlagConfirmed)})
			w.peers.flagged[at.Id] = kind
		}
	})
}

func (w *world) manipulatedPeersExcluded() error {
	ada := w.peers.assignments[0].Id
	medians, err := score.PeerMedians(w.app, ada)
	if err != nil {
		return err
	}
	if medians.Source == score.MediansPeers {
		return fmt.Errorf("medians came from peers although only 2 clean submissions pass the gate")
	}
	for atID, kind := range w.peers.flagged {
		flag, err := grade.FindFlag(w.app, atID, kind)
		if err != nil || flag == nil {
			return fmt.Errorf("flag %s on %s: %v", kind, atID, err)
		}
		flag.Set("status", string(model.FlagDismissed))
		if err := w.app.Save(flag); err != nil {
			return err
		}
	}
	medians, err = score.PeerMedians(w.app, ada)
	if err != nil {
		return err
	}
	if medians.Source != score.MediansPeers || medians.CostUSD != 2.5 {
		return fmt.Errorf("with the flags dismissed all 4 should be peers, got %+v", medians)
	}
	return nil
}

func insertSubmissionWithoutGrading(t *testingT, app core.App, atID string) {
	now := types.NowDateTime().String()
	_, err := app.DB().Insert("submissions", dbx.Params{"id": core.GenerateDefaultRandomId(), "assignment_task": atID, "received_at": now, "created": now, "updated": now}).Execute()
	if err != nil {
		t.Fatal(err)
	}
}

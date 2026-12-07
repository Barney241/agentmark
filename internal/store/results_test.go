package store_test

import (
	"sync"
	"testing"

	"github.com/pocketbase/pocketbase/core"

	"github.com/Barney241/agentmark/internal/apptest"
	"github.com/Barney241/agentmark/internal/model"
	"github.com/Barney241/agentmark/internal/store"
)

func TestConcurrentStageWritersKeepEachOthersFields(t *testing.T) {
	app := apptest.New(t, apptest.Config(t, nil))
	assignment := apptest.NewAssignment(t, app, "results-race").AssignmentTask.Id
	writers := []func() error{
		func() error {
			return store.UpdateResult(app, assignment, map[string]any{"tests": map[string]any{"passed": 3, "total": 4}})
		},
		func() error {
			return store.UpdateResult(app, assignment, map[string]any{"canary": model.CanaryResult{Outcome: "ignored"}})
		},
		func() error {
			return store.UpdateResult(app, assignment, map[string]any{"judge": map[string]any{"quality": 7}})
		},
		func() error { return store.SetStage(app, assignment, "tests", model.StageDone) },
		func() error { return store.SetStage(app, assignment, "judge", model.StageRunning) },
		func() error { return store.SetStage(app, assignment, "rules", model.StageDone) },
	}
	for round := 0; round < 5; round++ {
		var wg sync.WaitGroup
		errs := make(chan error, len(writers))
		for _, write := range writers {
			wg.Add(1)
			go func() {
				defer wg.Done()
				errs <- write()
			}()
		}
		wg.Wait()
		close(errs)
		for err := range errs {
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	rows, err := app.FindAllRecords("results")
	if err != nil || len(rows) != 1 {
		t.Fatalf("results rows = %d err = %v", len(rows), err)
	}
	result := rows[0]
	var stages map[string]string
	_ = result.UnmarshalJSONField("stage", &stages)
	if stages["tests"] != "done" || stages["judge"] != "running" || stages["rules"] != "done" {
		t.Fatalf("stages = %v", stages)
	}
	for _, field := range []string{"tests", "canary", "judge"} {
		if result.GetString(field) == "" || result.GetString(field) == "null" {
			t.Errorf("%s was clobbered", field)
		}
	}
}

func TestUpdateResultRejectsStageAndUnknownFields(t *testing.T) {
	app := apptest.New(t, apptest.Config(t, nil))
	for _, field := range []string{"stage", "assignment_task", "nope"} {
		if err := store.UpdateResult(app, "at1", map[string]any{field: 1}); err == nil {
			t.Errorf("patching %q succeeded", field)
		}
	}
	var _ core.App = app
}

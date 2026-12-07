package api_test

import (
	"errors"
	"slices"
	"testing"

	pbcore "github.com/pocketbase/pocketbase/core"

	"github.com/Barney241/agentmark/internal/api"
	"github.com/Barney241/agentmark/internal/apptest"
	"github.com/Barney241/agentmark/internal/model"
)

type taskRow struct {
	id, tier, area string
	stack          []string
	active         bool
}

var selectionTasks = []taskRow{
	{"auth-a", "easy", "backend", []string{"go"}, true},
	{"auth-b", "medium", "backend", []string{"go"}, true},
	{"auth-c", "hard", "backend", []string{"go", "sql"}, true},
	{"ui-a", "easy", "frontend", []string{"react"}, true},
	{"ui-b", "medium", "frontend", []string{"react"}, true},
	{"old", "easy", "backend", []string{"go"}, false},
}

func seedTasks(t *testing.T) (*apptest.App, map[string]string) {
	t.Helper()
	app := apptest.New(t, apptest.Config(t, nil))
	ids := map[string]string{}
	for _, row := range selectionTasks {
		record := apptest.Save(t, app, "tasks", map[string]any{
			"task_id": row.id, "title": row.id, "tier": row.tier, "area": row.area, "stack": row.stack, "active": row.active,
			"minutes": 10, "grade": "tests", "content_hash": "h-" + row.id, "short_hash": row.id,
		})
		ids[row.id] = record.Id
	}
	return app, ids
}

func taskIDs(records []*pbcore.Record) []string {
	ids := make([]string, 0, len(records))
	for _, record := range records {
		ids = append(ids, record.GetString("task_id"))
	}
	return ids
}

func TestSelectTasksIsDeterministicPerSeedAndHonoursTierMix(t *testing.T) {
	app, _ := seedTasks(t)
	sel := api.Selection{NTasks: 3, Seed: "s1", TierMix: map[string]int{"easy": 1, "hard": 1}}
	first, err := api.SelectTasks(app, sel, nil)
	if err != nil {
		t.Fatal(err)
	}
	again, err := api.SelectTasks(app, sel, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(taskIDs(first), taskIDs(again)) {
		t.Fatalf("same seed picked %v then %v", taskIDs(first), taskIDs(again))
	}
	tiers := map[string]int{}
	for _, task := range first {
		tiers[task.GetString("tier")]++
		if task.GetString("task_id") == "old" {
			t.Fatal("inactive task selected")
		}
	}
	if tiers["easy"] < 1 || tiers["hard"] != 1 || len(first) != 3 {
		t.Fatalf("picked %v", taskIDs(first))
	}
}

func TestSelectTasksFiltersByTagsPoolAndTrack(t *testing.T) {
	app, ids := seedTasks(t)
	backend, err := api.SelectTasks(app, api.Selection{NTasks: 3, Seed: "x", TagFilter: map[string][]string{"area": {"backend"}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	picked := taskIDs(backend)
	slices.Sort(picked)
	if !slices.Equal(picked, []string{"auth-a", "auth-b", "auth-c"}) {
		t.Fatalf("backend filter picked %v", picked)
	}
	pooled, err := api.SelectTasks(app, api.Selection{NTasks: 2, Seed: "x", TaskPool: []string{ids["ui-a"], ids["auth-c"], ids["old"]}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	picked = taskIDs(pooled)
	slices.Sort(picked)
	if !slices.Equal(picked, []string{"auth-c", "ui-a"}) {
		t.Fatalf("pool picked %v", picked)
	}
	track := &model.Track{Key: "fe", Area: []string{"frontend"}, Stack: []string{"react"}}
	tracked, err := api.SelectTasks(app, api.Selection{NTasks: 2, Seed: "x"}, track)
	if err != nil {
		t.Fatal(err)
	}
	for _, task := range tracked {
		if task.GetString("area") != "frontend" {
			t.Fatalf("track picked %v", taskIDs(tracked))
		}
	}
}

func TestSelectTasksExplainsShortfalls(t *testing.T) {
	app, _ := seedTasks(t)
	cases := map[string]api.Selection{
		"no backend task with tier hard":               {NTasks: 2, Seed: "x", TierMix: map[string]int{"hard": 2}, TagFilter: map[string][]string{"area": {"backend"}}},
		"only 2 frontend tasks match, session needs 3": {NTasks: 3, Seed: "x", TagFilter: map[string][]string{"area": {"frontend"}}},
		"tier_mix asks for 3 tasks, n_tasks is 2":      {NTasks: 2, Seed: "x", TierMix: map[string]int{"easy": 2, "medium": 1}},
	}
	for want, sel := range cases {
		_, err := api.SelectTasks(app, sel, nil)
		var selection *api.SelectionError
		if !errors.As(err, &selection) || selection.Reason != want {
			t.Errorf("got %v, want %q", err, want)
		}
	}
}

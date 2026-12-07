package api

import (
	"encoding/hex"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"

	"github.com/Barney241/agentmark/internal/model"
)

var tierOrder = []string{"easy", "medium", "hard"}

type SelectionError struct{ Reason string }

func (e *SelectionError) Error() string { return e.Reason }

type Selection struct {
	NTasks    int
	Seed      string
	TierMix   map[string]int
	TaskPool  []string
	TagFilter map[string][]string
}

func SelectionOf(session *core.Record) Selection {
	sel := Selection{
		NTasks:   session.GetInt("n_tasks"),
		Seed:     session.GetString("seed"),
		TaskPool: session.GetStringSlice("task_pool"),
	}
	_ = session.UnmarshalJSONField("tier_mix", &sel.TierMix)
	_ = session.UnmarshalJSONField("tag_filter", &sel.TagFilter)
	return sel
}

func TrackOf(session *core.Record, key string) (model.Track, bool) {
	var tracks []model.Track
	_ = session.UnmarshalJSONField("tracks", &tracks)
	for _, track := range tracks {
		if track.Key == key {
			return track, true
		}
	}
	return model.Track{}, false
}

func TrackKeys(session *core.Record) []string {
	var tracks []model.Track
	_ = session.UnmarshalJSONField("tracks", &tracks)
	keys := make([]string, 0, len(tracks))
	for _, track := range tracks {
		keys = append(keys, track.Key)
	}
	return keys
}

func SelectTasks(app core.App, sel Selection, track *model.Track) ([]*core.Record, error) {
	pool, err := candidatePool(app, sel.TaskPool)
	if err != nil {
		return nil, err
	}
	areas := sel.TagFilter["area"]
	stacks := sel.TagFilter["stack"]
	pool = filterTasks(pool, areas, stacks)
	if track != nil {
		pool = filterTasks(pool, track.Area, track.Stack)
		areas = append(slices.Clone(areas), track.Area...)
	}
	sortBySeed(pool, sel.Seed)
	picked := make([]*core.Record, 0, sel.NTasks)
	used := map[string]bool{}
	for _, tier := range tierOrder {
		want := sel.TierMix[tier]
		for _, task := range pool {
			if want == 0 {
				break
			}
			if task.GetString("tier") == tier && !used[task.Id] {
				picked = append(picked, task)
				used[task.Id] = true
				want--
			}
		}
		if want > 0 {
			return nil, &SelectionError{Reason: fmt.Sprintf("no %stask with tier %s", areaLabel(areas), tier)}
		}
	}
	for _, task := range pool {
		if len(picked) >= sel.NTasks {
			break
		}
		if !used[task.Id] {
			picked = append(picked, task)
			used[task.Id] = true
		}
	}
	if len(picked) < sel.NTasks {
		return nil, &SelectionError{Reason: fmt.Sprintf("only %d %stasks match, session needs %d", len(picked), areaLabel(areas), sel.NTasks)}
	}
	if len(picked) > sel.NTasks {
		return nil, &SelectionError{Reason: fmt.Sprintf("tier_mix asks for %d tasks, n_tasks is %d", len(picked), sel.NTasks)}
	}
	return picked, nil
}

func areaLabel(areas []string) string {
	if len(areas) == 0 {
		return ""
	}
	return strings.Join(areas, "/") + " "
}

func candidatePool(app core.App, ids []string) ([]*core.Record, error) {
	if len(ids) == 0 {
		return app.FindRecordsByFilter("tasks", "active = true", "task_id", 0, 0)
	}
	records, err := app.FindRecordsByIds("tasks", ids)
	if err != nil {
		return nil, err
	}
	active := records[:0]
	for _, record := range records {
		if record.GetBool("active") {
			active = append(active, record)
		}
	}
	return active, nil
}

func filterTasks(tasks []*core.Record, areas, stacks []string) []*core.Record {
	var kept []*core.Record
	for _, task := range tasks {
		if len(areas) > 0 && !slices.Contains(areas, task.GetString("area")) {
			continue
		}
		if len(stacks) > 0 {
			var taskStack []string
			_ = task.UnmarshalJSONField("stack", &taskStack)
			if !slices.ContainsFunc(stacks, func(s string) bool { return slices.Contains(taskStack, s) }) {
				continue
			}
		}
		kept = append(kept, task)
	}
	return kept
}

func sortBySeed(tasks []*core.Record, seed string) {
	rank := map[string]string{}
	for _, task := range tasks {
		rank[task.Id] = hex.EncodeToString(keyedDigest([]byte(seed), "pick", task.GetString("task_id")))
	}
	sort.SliceStable(tasks, func(i, j int) bool { return rank[tasks[i].Id] < rank[tasks[j].Id] })
}

func findTaskRecord(app core.App, taskID string) (*core.Record, error) {
	return app.FindFirstRecordByFilter("tasks", "task_id = {:id}", dbx.Params{"id": taskID})
}

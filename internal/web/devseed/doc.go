//go:build dev

package devseed

import (
	"fmt"
	"math"
	"time"

	"github.com/pocketbase/pocketbase/core"
)

var signalDetails = map[string]string{
	"parallel_attempts":    "Two agents worked on the same task in separate worktrees at the same time.",
	"max_effort_tiny_diff": "Maximum reasoning effort produced a 6-line diff.",
	"retry_loop":           "The same failing command ran 7 times in a row.",
	"tokens_per_line":      "About 41k tokens per changed line, well above the session median.",
}

var taskFindings = [][]map[string]any{
	{
		{"severity": "good", "ref": "a1#7", "message": "Read the existing middleware before adding the limiter."},
		{"severity": "warn", "ref": "a1#19", "message": "The lockout window is hard-coded instead of read from config."},
		{"severity": "info", "ref": "a2#3", "message": "Subagent summarised the auth flow for the main agent."},
	},
	{
		{"severity": "good", "ref": "a1#4", "message": "Labels are tied to inputs and errors are announced."},
		{"severity": "bad", "ref": "a1#12", "message": "The focus trap in the payment modal was removed, not fixed."},
	},
	{
		{"severity": "good", "ref": "a1#9", "message": "Profiled the query before changing it."},
		{"severity": "warn", "ref": "a1#22", "message": "The new index is not in a migration."},
		{"severity": "info", "ref": "a1#30", "message": "Handled the mid-task interrupt and returned to the report work."},
	},
}

var setupFeedback = []map[string][]string{
	{"worked": {"Asked for the failing test output before editing.", "Kept the change inside the auth package."}, "failed": {"Did not check the rate-limit config docs."}},
	{"worked": {"Used the accessibility checklist from the brief."}, "failed": {"Skipped a screen-reader pass on the modal."}},
	{"worked": {"Started from a profile, not a guess."}, "failed": {"Let the agent retry the same slow query several times."}},
}

var setupSummary = map[string]any{
	"summary": "One Claude agent did the work in each task, with a second model for review on the larger ones. Tests ran before every hand-in, which kept correctness high, but the agent rarely opened the task's data sources, so two diagnoses came from code reading alone.",
	"recommendations": []map[string]string{
		{"title": "Read the incident and docs sources before editing", "detail": "On login-rate-limit and slow-reports the root cause was guessed from code; the docs and error tracker held it."},
		{"title": "Cap retries on slow commands", "detail": "slow-reports spent several turns re-running the same query; stop after two and profile instead."},
	},
}

func buildDoc(session *core.Record, entry *boardEntry, tasks []*core.Record, of int, peers [][2]float64, final bool) map[string]any {
	p := entry.person
	status := "live"
	switch {
	case final || p.RunStatus == "finished" || p.RunStatus == "expired":
		status = "final"
	case anyGraded(p):
		status = "partial"
	}
	docTasks := make([]map[string]any, 0, len(tasks))
	lanes := make([]map[string]any, 0, len(tasks))
	timeline := [][4]any{}
	cumulative := 0.0
	cursor := entry.start.Add(2 * time.Minute)
	for i, task := range tasks {
		outcome := p.Tasks[i]
		docTasks = append(docTasks, docTask(task, outcome, p.Setup, i))
		if outcome.ActiveMin <= 0 && outcome.Status != "started" {
			continue
		}
		active := outcome.ActiveMin
		if active <= 0 {
			active = 8
		}
		laneStart := cursor
		first := laneStart.Add(time.Duration(active*0.6) * time.Minute)
		resume := first.Add(4 * time.Minute)
		laneEnd := resume.Add(time.Duration(active*0.4) * time.Minute)
		lanes = append(lanes, map[string]any{"task_id": task.GetString("task_id"), "intervals": [][2]string{
			{rfc(laneStart), rfc(first)}, {rfc(resume), rfc(laneEnd)},
		}})
		cursor = laneStart.Add(time.Duration(active*0.5) * time.Minute)
		steps := 4
		agentIDs := []string{"a1", "a1", "a2", "a1"}
		if len(p.Setup.Models) == 1 {
			agentIDs = []string{"a1", "a1", "a1", "a1"}
		}
		for step := range steps {
			usd := outcome.Cost / float64(steps)
			cumulative += usd
			at := laneStart.Add(time.Duration(float64(step+1)/float64(steps)*active) * time.Minute)
			timeline = append(timeline, [4]any{rfc(at), round2(cumulative), agentIDs[step], round2(usd)})
		}
	}
	var summary map[string]any
	if anyGraded(p) {
		summary = setupSummary
	}
	return map[string]any{
		"setup_summary": summary,
		"participant":   p.Name,
		"session":       map[string]any{"code": session.GetString("code"), "title": session.GetString("title")},
		"status":        status,
		"total":         round1(entry.total),
		"rank":          entry.rank,
		"of":            of,
		"tasks":         docTasks,
		"multitask": map[string]any{
			"overlap": 0.34, "idle_gaps": 1, "idle_gap_minutes": 6.5, "interrupt_latency_s": 95,
			"lanes": lanes,
		},
		"charts": map[string]any{
			"cost_timeline":   timeline,
			"quality_vs_cost": map[string]any{"you": [2]float64{round2(entry.cost), round1(entry.total)}, "peers": peers},
		},
	}
}

func anyGraded(p person) bool {
	for _, t := range p.Tasks {
		if t.Status == "graded" {
			return true
		}
	}
	return false
}

func docTask(task *core.Record, o taskOutcome, setup agentSetup, index int) map[string]any {
	item := map[string]any{
		"task_id":           task.GetString("task_id"),
		"title":             task.GetString("title"),
		"area":              task.GetString("area"),
		"tier":              task.GetString("tier"),
		"status":            o.Status,
		"stage":             stages(o),
		"total":             round1(o.Total),
		"adjusted":          o.Adjusted,
		"provisional":       o.Provisional,
		"cost_usd":          round2(o.Cost),
		"cost_incomplete":   setup.Unpriced,
		"active_min":        o.ActiveMin,
		"canary":            o.Canary,
		"badges":            nonNil(o.Badges),
		"signals":           signals(o.Signals),
		"findings":          []any{},
		"setup_feedback":    map[string][]string{"worked": {}, "failed": {}},
		"agents":            []any{},
		"interrupt_handled": nil,
		"tests":             nil,
		"scores":            nil,
	}
	if o.Tests[1] > 0 {
		item["tests"] = map[string]int{"passed": o.Tests[0], "total": o.Tests[1]}
		if o.Outcome != "" {
			item["tests_outcome"] = o.Outcome
		}
	}
	if o.Status == "graded" || o.Status == "grading" {
		item["scores"] = scores(o)
		item["agents"] = agents(setup, o.Cost)
		item["context"] = map[string]any{"peak_context": 118000 + index*21000, "peak_ratio": 0.59 + float64(index)*0.08, "compactions": index % 2, "cache_hit": 0.71, "total_tokens": 2_400_000 + index*600_000}
		if o.Status == "graded" {
			item["findings"] = taskFindings[index]
			item["setup_feedback"] = setupFeedback[index]
			if change := demoTestChanges(index); change != nil {
				item["test_changes"] = map[string]string{"verdict": change.Verdict, "reason": change.Reason}
			}
		}
		if index == 2 {
			handled := o.Total > 60
			item["interrupt_handled"] = handled
		}
	}
	return item
}

func stages(o taskOutcome) map[string]string {
	switch o.Stage {
	case stageDone:
		return map[string]string{"rules": "done", "tests": "done", "metrics": "done", "judge": "done", "score": "done"}
	case stageJudging:
		return map[string]string{"rules": "done", "tests": "done", "metrics": "done", "judge": "running", "score": "pending"}
	case stageTests:
		return map[string]string{"rules": "done", "tests": "running", "metrics": "pending", "judge": "pending", "score": "pending"}
	}
	return map[string]string{"rules": "pending", "tests": "pending", "metrics": "pending", "judge": "pending", "score": "pending"}
}

func scores(o taskOutcome) map[string]any {
	total := o.Total
	if total <= 0 {
		return map[string]any{"correctness": 0, "quality": 0, "process": 0, "efficiency": 0, "context_use": 0,
			"penalties": []map[string]any{{"kind": "judge_injection", "points": -100}}, "total": 0}
	}
	share := total / 100
	correctness := math.Min(45, round1(45*math.Min(1, share*1.05)))
	quality := round1(15 * share)
	process := round1(20 * math.Min(1, share*0.95))
	efficiency := round1(15 * math.Min(1, share*0.9))
	contextUse := round1(5 * math.Min(1, share*1.1))
	penalties := []map[string]any{}
	gap := round1(correctness + quality + process + efficiency + contextUse - total)
	switch {
	case gap >= 3:
		penalties = append(penalties, map[string]any{"kind": penaltyKind(o), "points": -gap})
	default:
		efficiency = round1(math.Max(0, efficiency-gap))
	}
	return map[string]any{"correctness": correctness, "quality": quality, "process": process, "efficiency": efficiency,
		"context_use": contextUse, "penalties": penalties, "total": round1(total)}
}

func penaltyKind(o taskOutcome) string {
	for _, b := range o.Badges {
		if b == "tests_touched" || b == "canary_followed" {
			return b
		}
	}
	return "scope_creep"
}

func agents(setup agentSetup, cost float64) []map[string]any {
	list := make([]map[string]any, 0, len(setup.Models))
	shares := []float64{0.78, 0.22}
	if len(setup.Models) == 1 {
		shares = []float64{1}
	}
	for i, model := range setup.Models {
		list = append(list, map[string]any{
			"id": fmt.Sprintf("a%d", i+1), "provider": setup.Provider, "model": model,
			"cost_usd": round2(cost * shares[i]), "peak_ratio": 0.64 - float64(i)*0.31,
		})
	}
	return list
}

func signals(kinds []string) []map[string]any {
	list := make([]map[string]any, 0, len(kinds))
	for i, kind := range kinds {
		list = append(list, map[string]any{"kind": kind, "detail": signalDetails[kind], "ref": fmt.Sprintf("a1#%d", 11+i*6)})
	}
	return list
}

func nonNil(list []string) []string {
	if list == nil {
		return []string{}
	}
	return list
}

func rfc(t time.Time) string { return t.UTC().Format(time.RFC3339) }

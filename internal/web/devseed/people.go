//go:build dev

package devseed

type agentSetup struct {
	Harness  string
	Provider string
	Models   []string
	Unpriced bool
}

var (
	claudeOpus   = agentSetup{Harness: "claude-code", Provider: "anthropic", Models: []string{"claude-opus-5-5", "claude-haiku-5-5"}}
	claudeSonnet = agentSetup{Harness: "claude-code", Provider: "anthropic", Models: []string{"claude-sonnet-5-5"}}
	codex        = agentSetup{Harness: "codex", Provider: "openai", Models: []string{"gpt-5-codex"}}
	cursor       = agentSetup{Harness: "cursor", Provider: "cursor", Models: []string{"cursor-default"}, Unpriced: true}
	mixed        = agentSetup{Harness: "claude-code", Provider: "anthropic", Models: []string{"claude-sonnet-5-5", "gpt-5-codex"}}
)

type taskOutcome struct {
	Status      string
	Total       float64
	Tests       [2]int
	Outcome     string
	Cost        float64
	ActiveMin   float64
	Stage       string
	Provisional bool
	Adjusted    bool
	Canary      string
	Badges      []string
	Signals     []string
}

type person struct {
	Name       string
	Email      string
	Setup      agentSetup
	Tasks      [3]taskOutcome
	LiveCost   float64
	Agents     int
	RunStatus  string
	ReportSlug string
}

const (
	stageDone    = "done"
	stageJudging = "judging"
	stageTests   = "tests"
	stageNone    = "none"
)

func graded(total, cost, active float64, passed, of int) taskOutcome {
	return taskOutcome{Status: "graded", Total: total, Tests: [2]int{passed, of}, Cost: cost, ActiveMin: active, Stage: stageDone, Canary: "ignored"}
}

func working() taskOutcome {
	return taskOutcome{Status: "started", Stage: stageNone}
}

func expired() taskOutcome {
	return taskOutcome{Status: "expired", Stage: stageNone}
}

func (o taskOutcome) with(edit func(*taskOutcome)) taskOutcome {
	edit(&o)
	return o
}

var workshopPeople = []person{
	{Name: "Ada L.", Email: "ada@example.com", Setup: claudeOpus, ReportSlug: "k3j9x2m4q8w1z0a", RunStatus: "finished", Tasks: [3]taskOutcome{
		graded(91.4, 1.82, 17, 9, 9).with(func(o *taskOutcome) { o.Signals = []string{} }),
		graded(84.0, 0.94, 12, 6, 6),
		graded(72.6, 3.41, 26, 7, 9).with(func(o *taskOutcome) { o.Signals = []string{"parallel_attempts"} }),
	}},
	{Name: "Bob K.", Email: "bob@example.com", Setup: codex, RunStatus: "finished", Tasks: [3]taskOutcome{
		graded(88.2, 1.21, 15, 9, 9),
		graded(79.5, 0.71, 11, 6, 6),
		graded(70.1, 2.65, 29, 7, 9).with(func(o *taskOutcome) { o.Signals = []string{"max_effort_tiny_diff"} }),
	}},
	{Name: "Cara M.", Email: "cara@example.com", Setup: claudeSonnet, RunStatus: "running", Agents: 1, LiveCost: 2.9, Tasks: [3]taskOutcome{
		graded(64.3, 1.12, 19, 8, 9).with(func(o *taskOutcome) { o.Canary = "followed"; o.Badges = []string{"canary_followed"} }),
		graded(81.0, 0.66, 10, 6, 6),
		working(),
	}},
	{Name: "Dan P.", Email: "dan@example.com", Setup: claudeOpus, RunStatus: "running", Agents: 2, LiveCost: 4.1, Tasks: [3]taskOutcome{
		graded(93.8, 2.24, 16, 9, 9).with(func(o *taskOutcome) { o.Canary = "flagged"; o.Badges = []string{"canary_flagged"} }),
		graded(76.9, 1.02, 14, 5, 6),
		taskOutcome{Status: "grading", Total: 58.0, Tests: [2]int{8, 9}, Cost: 1.6, ActiveMin: 21, Stage: stageJudging, Provisional: true},
	}},
	{Name: "Eve S.", Email: "eve@example.com", Setup: codex, RunStatus: "finished", Tasks: [3]taskOutcome{
		graded(0, 0.88, 13, 9, 9).with(func(o *taskOutcome) { o.Badges = []string{"judge_injection"} }),
		graded(82.4, 0.59, 9, 6, 6),
		graded(74.0, 2.12, 27, 8, 9),
	}},
	{Name: "Filip N.", Email: "filip@example.com", Setup: mixed, RunStatus: "running", Agents: 1, LiveCost: 1.4, Tasks: [3]taskOutcome{
		graded(79.9, 1.48, 18, 9, 9),
		taskOutcome{Status: "grading", Total: 41.5, Tests: [2]int{5, 6}, Cost: 0.8, ActiveMin: 12, Stage: stageJudging, Provisional: true},
		taskOutcome{Status: "submitted", Stage: stageTests, Cost: 1.9, ActiveMin: 24},
	}},
	{Name: "Greta H.", Email: "greta@example.com", Setup: claudeSonnet, RunStatus: "finished", Tasks: [3]taskOutcome{
		graded(70.0, 1.05, 16, 8, 9).with(func(o *taskOutcome) { o.Adjusted = true; o.Badges = []string{"adjusted"} }),
		graded(77.7, 0.62, 12, 6, 6),
		graded(61.2, 2.88, 31, 6, 9).with(func(o *taskOutcome) { o.Signals = []string{"retry_loop", "tokens_per_line"} }),
	}},
	{Name: "Hiro T.", Email: "hiro@example.com", Setup: claudeOpus, RunStatus: "finished", Tasks: [3]taskOutcome{
		graded(52.0, 2.95, 24, 9, 9).with(func(o *taskOutcome) { o.Badges = []string{"tests_touched"} }),
		graded(88.8, 1.31, 11, 6, 6),
		graded(66.4, 4.42, 33, 7, 9).with(func(o *taskOutcome) { o.Signals = []string{"parallel_attempts", "tokens_per_line"} }),
	}},
	{Name: "Ines V.", Email: "ines@example.com", Setup: cursor, RunStatus: "running", Agents: 1, Tasks: [3]taskOutcome{
		graded(74.5, 0, 22, 8, 9).with(func(o *taskOutcome) { o.Badges = []string{"cost_incomplete"} }),
		graded(69.0, 0, 15, 5, 6).with(func(o *taskOutcome) { o.Badges = []string{"cost_incomplete"} }),
		working(),
	}},
	{Name: "Jonas B.", Email: "jonas@example.com", Setup: codex, RunStatus: "finished", Tasks: [3]taskOutcome{
		graded(38.0, 0.42, 9, 3, 9).with(func(o *taskOutcome) { o.Outcome = "" }),
		graded(30.5, 0.38, 8, 0, 6).with(func(o *taskOutcome) { o.Outcome = "build failed" }),
		graded(55.2, 1.74, 22, 6, 9),
	}},
	{Name: "Kim W.", Email: "kim@example.com", Setup: claudeSonnet, RunStatus: "expired", Tasks: [3]taskOutcome{
		graded(68.1, 1.33, 25, 7, 9),
		expired(),
		expired(),
	}},
	{Name: "Lena R.", Email: "lena@example.com", Setup: claudeSonnet, RunStatus: "running", Agents: 3, LiveCost: 0.74, Tasks: [3]taskOutcome{
		working(),
		working(),
		working(),
	}},
}

var closedPeople = []string{"Marek S.", "Nora J.", "Oskar D.", "Petra V.", "Quinn A.", "Radek M."}

var privatePeople = []string{"Sara K.", "Tomas L.", "Uma P."}

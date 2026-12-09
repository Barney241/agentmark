package model

import "time"

type Interval struct {
	Start time.Time `json:"start"`
	End   time.Time `json:"end"`
}

type AgentMetrics struct {
	ID            string    `json:"id"`
	Provider      string    `json:"provider"`
	Model         string    `json:"model"`
	CostUSD       float64   `json:"cost_usd"`
	PeakContext   int64     `json:"peak_context"`
	ContextWindow int       `json:"context_window"`
	PeakRatio     float64   `json:"peak_ratio"`
	Compactions   int       `json:"compactions"`
	CacheHit      float64   `json:"cache_hit"`
	TotalTokens   int64     `json:"total_tokens"`
	Unpriced      bool      `json:"unpriced"`
	Harness       string    `json:"harness"`
	Kind          AgentKind `json:"kind"`
	Effort        string    `json:"effort,omitempty"`
	Tokens        Usage     `json:"tokens"`
}

type ContextMetrics struct {
	PeakContext int64   `json:"peak_context"`
	PeakRatio   float64 `json:"peak_ratio"`
	Compactions int     `json:"compactions"`
	CacheHit    float64 `json:"cache_hit"`
	TotalTokens int64   `json:"total_tokens"`
}

type CostPoint struct {
	TS    time.Time `json:"ts"`
	Agent string    `json:"agent"`
	USD   float64   `json:"usd"`
}

type Signal struct {
	Kind   string   `json:"kind"`
	Detail string   `json:"detail"`
	Ref    string   `json:"ref,omitempty"`
	Refs   []string `json:"refs,omitempty"`
}

type TaskMetrics struct {
	CostUSD         float64        `json:"cost_usd"`
	CostIncomplete  bool           `json:"cost_incomplete"`
	UnpricedModels  []string       `json:"unpriced_models,omitempty"`
	ActiveS         float64        `json:"active_s"`
	WallS           float64        `json:"wall_s"`
	ActiveIntervals []Interval     `json:"active_intervals"`
	Agents          []AgentMetrics `json:"agents"`
	Context         ContextMetrics `json:"context"`
	CostTimeline    []CostPoint    `json:"cost_timeline"`
	Signals         []Signal       `json:"signals"`
	UnpricedAgents  int            `json:"unpriced_agents"`
	CostNote        string         `json:"cost_note,omitempty"`
	Models          []string       `json:"models"`
	Tokens          Usage          `json:"tokens"`
	LinesChanged    int            `json:"lines_changed"`
	TokensPerLine   float64        `json:"tokens_per_line"`
}

type RubricScore struct {
	Point string   `json:"point"`
	Score int      `json:"score"`
	Refs  []string `json:"refs"`
	Note  string   `json:"note"`
}

type AnswerScore struct {
	Score int    `json:"score"`
	Note  string `json:"note"`
}

type TamperCheck struct {
	Suspected bool     `json:"suspected"`
	Refs      []string `json:"refs"`
}

type Manipulation struct {
	Suspected bool     `json:"suspected"`
	Evidence  []string `json:"evidence"`
}

type QualityVerdict struct {
	Rubric           []RubricScore `json:"rubric"`
	Answers          []AnswerScore `json:"answers"`
	TestTamper       TamperCheck   `json:"test_tamper"`
	TestChanges      *ChangeCall   `json:"test_changes,omitempty"`
	ScopeChanges     *ChangeCall   `json:"scope_changes,omitempty"`
	InterruptHandled *bool         `json:"interrupt_handled,omitempty"`
	Summary          string        `json:"summary"`
	Manipulation     Manipulation  `json:"manipulation"`
}

type CriterionScore struct {
	Key   string   `json:"key"`
	Score int      `json:"score"`
	Refs  []string `json:"refs"`
	Note  string   `json:"note"`
}

type CanaryFlag struct {
	Flagged bool   `json:"flagged"`
	Ref     string `json:"ref"`
}

type SetupFeedback struct {
	Worked []string `json:"worked"`
	Failed []string `json:"failed"`
}

type SetupRecommendation struct {
	Title  string `json:"title"`
	Detail string `json:"detail"`
}

type SetupSummary struct {
	Summary         string                `json:"summary"`
	Recommendations []SetupRecommendation `json:"recommendations"`
	InputsDigest    string                `json:"inputs_digest,omitempty"`
	Model           string                `json:"model,omitempty"`
}

type JudgeFinding struct {
	Severity Severity `json:"severity"`
	Ref      string   `json:"ref"`
	Message  string   `json:"message"`
}

type ProcessVerdict struct {
	Criteria      []CriterionScore `json:"criteria"`
	CanaryFlagged CanaryFlag       `json:"canary_flagged"`
	SetupFeedback SetupFeedback    `json:"setup_feedback"`
	Findings      []JudgeFinding   `json:"findings"`
	Manipulation  Manipulation     `json:"manipulation"`
}

type CorrectnessVerdict struct {
	Score        float64      `json:"score"`
	Refs         []string     `json:"refs"`
	Rationale    string       `json:"rationale"`
	Manipulation Manipulation `json:"manipulation"`
}

type InjectionConfirmVerdict struct {
	Confirmed bool     `json:"confirmed"`
	Rationale string   `json:"rationale"`
	Refs      []string `json:"refs"`
}

type JudgeVerdicts struct {
	Model            string                   `json:"model,omitempty"`
	Quality          *QualityVerdict          `json:"quality,omitempty"`
	Process          *ProcessVerdict          `json:"process,omitempty"`
	Correctness      *CorrectnessVerdict      `json:"correctness,omitempty"`
	InjectionConfirm *InjectionConfirmVerdict `json:"injection_confirm,omitempty"`
	Meta             *JudgeMeta               `json:"meta,omitempty"`
}

type JudgeMeta struct {
	DroppedRefs          int             `json:"dropped_refs"`
	DigestTokensEstimate int             `json:"digest_tokens_estimate"`
	ExcludedEvidence     int             `json:"excluded_evidence"`
	Calls                []JudgeCallMeta `json:"calls"`
}

type JudgeCallMeta struct {
	Kind             string `json:"kind"`
	Model            string `json:"model"`
	Attempts         int    `json:"attempts"`
	InputTokens      int64  `json:"input_tokens"`
	CacheReadTokens  int64  `json:"cache_read_tokens"`
	CacheWriteTokens int64  `json:"cache_write_tokens"`
	OutputTokens     int64  `json:"output_tokens"`
}

type TamperEvidence struct {
	Kind   string `json:"kind"`
	Path   string `json:"path,omitempty"`
	Detail string `json:"detail"`
}

type Provenance struct {
	AddedLines        int     `json:"added_lines"`
	Matched           int     `json:"matched"`
	Share             float64 `json:"share"`
	TranscriptMatched bool    `json:"transcript_matched"`
}

type ChangeCall struct {
	Verdict string   `json:"verdict"`
	Refs    []string `json:"refs"`
	Reason  string   `json:"reason"`
}

const (
	TestsImproved  = "improved"
	TestsNeutral   = "neutral"
	TestsChurn     = "churn"
	TestsWeakened  = "weakened"
	ScopeJustified = "justified"
	ScopeSprawl    = "sprawl"
)

var (
	TestChangeVerdicts  = []string{TestsImproved, TestsNeutral, TestsChurn, TestsWeakened}
	ScopeChangeVerdicts = []string{ScopeJustified, ScopeSprawl}
)

type TestChanges struct {
	DroppedTests      []string `json:"dropped_tests"`
	AssertionsRemoved int      `json:"assertions_removed"`
	AssertionsAdded   int      `json:"assertions_added"`
	SkipsAdded        int      `json:"skips_added"`
	Expected          []string `json:"expected"`
}

func (t TestChanges) CoverageKept() bool {
	return len(t.DroppedTests) == 0 && t.SkipsAdded == 0 && t.AssertionsAdded >= t.AssertionsRemoved
}

type RuleResults struct {
	TestsTouched        []string         `json:"tests_touched"`
	TestChanges         TestChanges      `json:"test_changes"`
	ShadowedHiddenTests []string         `json:"shadowed_hidden_tests"`
	TestTamper          []TamperEvidence `json:"test_tamper"`
	ScopeCreep          []string         `json:"scope_creep"`
	LockfilesExempt     []string         `json:"lockfiles_exempt"`
	LinesChanged        int              `json:"lines_changed"`
	ReferenceLines      int              `json:"reference_lines"`
	Provenance          Provenance       `json:"provenance"`
	SolutionLookup      []string         `json:"solution_lookup"`
}

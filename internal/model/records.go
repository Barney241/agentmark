package model

import "time"

type Base struct {
	ID      string    `json:"id"`
	Created time.Time `json:"created"`
	Updated time.Time `json:"updated"`
}

type Track struct {
	Key   string   `json:"key"`
	Area  []string `json:"area,omitempty"`
	Stack []string `json:"stack,omitempty"`
}

type ScheduledInterrupt struct {
	TaskID   string `json:"task_id"`
	AfterMin int    `json:"after_min"`
}

type Session struct {
	Base
	Code          string               `json:"code"`
	Title         string               `json:"title"`
	Status        SessionStatus        `json:"status"`
	NTasks        int                  `json:"n_tasks"`
	TimeBoxMin    int                  `json:"time_box_min"`
	Seed          string               `json:"seed"`
	TierMix       map[string]int       `json:"tier_mix"`
	TaskPool      []string             `json:"task_pool"`
	TagFilter     map[string][]string  `json:"tag_filter"`
	TrackChoice   bool                 `json:"track_choice"`
	Tracks        []Track              `json:"tracks"`
	Interrupts    []ScheduledInterrupt `json:"interrupts"`
	OpensAt       *time.Time           `json:"opens_at,omitempty"`
	ClosesAt      *time.Time           `json:"closes_at,omitempty"`
	JudgeModel    string               `json:"judge_model"`
	PublicBoard   bool                 `json:"public_board"`
	RetentionDays int                  `json:"retention_days"`
}

type Participant struct {
	Base
	Session     string     `json:"session"`
	Email       string     `json:"email"`
	DisplayName string     `json:"display_name"`
	Track       string     `json:"track"`
	ClaimedAt   *time.Time `json:"claimed_at,omitempty"`
	GithubID    string     `json:"github_id,omitempty"`
	User        string     `json:"user,omitempty"`
	Deleted     bool       `json:"deleted"`
}

type Device struct {
	Base
	Participant string     `json:"participant"`
	TokenHash   string     `json:"token_hash"`
	Name        string     `json:"name"`
	LastSeen    *time.Time `json:"last_seen,omitempty"`
	Revoked     bool       `json:"revoked"`
}

type LinkCode struct {
	Base
	Participant string    `json:"participant"`
	CodeHash    string    `json:"code_hash"`
	Expires     time.Time `json:"expires"`
	Used        bool      `json:"used"`
}

type AuthFailure struct {
	Base
	Kind    AuthFailureKind `json:"kind"`
	KeyHash string          `json:"key_hash"`
	At      time.Time       `json:"at"`
}

type Runner struct {
	Kind string `json:"kind"`
	Dir  string `json:"dir"`
}

type Source struct {
	Repo    string `json:"repo"`
	Commit  string `json:"commit"`
	License string `json:"license"`
}

type Calibration struct {
	TaskID       string             `json:"task_id"`
	ContentHash  string             `json:"content_hash"`
	CalibratedAt time.Time          `json:"calibrated_at"`
	Tier         string             `json:"tier"`
	Runs         []CalibrationRun   `json:"runs"`
	Medians      CalibrationMedian  `json:"medians"`
	Verdict      CalibrationVerdict `json:"verdict"`
}

type CalibrationRun struct {
	ID          string            `json:"id"`
	Agent       string            `json:"agent"`
	Model       string            `json:"model"`
	Effort      string            `json:"effort"`
	Setup       string            `json:"setup"`
	PassRate    float64           `json:"pass_rate"`
	WallS       float64           `json:"wall_s"`
	Turns       int               `json:"turns"`
	Tokens      CalibrationTokens `json:"tokens"`
	CostUSD     float64           `json:"cost_usd"`
	Transcript  string            `json:"transcript"`
	Concurrency int               `json:"concurrency,omitempty"`
}

type CalibrationTokens struct {
	Input      int64 `json:"input"`
	CacheWrite int64 `json:"cache_write"`
	CacheRead  int64 `json:"cache_read"`
	Output     int64 `json:"output"`
}

type CalibrationMedian struct {
	Minutes         float64 `json:"minutes"`
	CostUSD         float64 `json:"cost_usd"`
	Turns           float64 `json:"turns"`
	OneShotPassRate float64 `json:"one_shot_pass_rate"`
}

type CalibrationVerdict struct {
	Status string `json:"status"`
	Reason string `json:"reason"`
}

type Task struct {
	Base
	TaskID            string            `json:"task_id"`
	Title             string            `json:"title"`
	Tier              string            `json:"tier"`
	Minutes           int               `json:"minutes"`
	Area              string            `json:"area"`
	Stack             []string          `json:"stack"`
	Grade             string            `json:"grade"`
	AllowedPaths      []string          `json:"allowed_paths"`
	ProtectedPaths    []string          `json:"protected_paths"`
	Runners           []Runner          `json:"runners"`
	Deps              []string          `json:"deps"`
	TestCmd           string            `json:"test_cmd"`
	Image             string            `json:"image"`
	Source            *Source           `json:"source,omitempty"`
	ContentHash       string            `json:"content_hash"`
	Pack              string            `json:"pack"`
	Brief             string            `json:"brief"`
	MockSources       []string          `json:"mock_sources"`
	HasCanary         bool              `json:"has_canary"`
	HasInterrupt      bool              `json:"has_interrupt"`
	Calibration       *Calibration      `json:"calibration,omitempty"`
	CalibrationStatus CalibrationStatus `json:"calibration_status"`
	Sandbox           *SandboxLimits    `json:"sandbox,omitempty"`
	Public            bool              `json:"public"`
	Active            bool              `json:"active"`
}

type Run struct {
	Base
	Session     string    `json:"session"`
	Participant string    `json:"participant"`
	Track       string    `json:"track"`
	StartedAt   time.Time `json:"started_at"`
	Deadline    time.Time `json:"deadline"`
	Status      RunStatus `json:"status"`
	Report      string    `json:"report"`
}

type AssignmentTask struct {
	Base
	Run          string           `json:"run"`
	Task         string           `json:"task"`
	ContentHash  string           `json:"content_hash"`
	Position     int              `json:"position"`
	RootCommit   string           `json:"root_commit"`
	Bundle       string           `json:"bundle"`
	TaskToken    string           `json:"task_token"`
	MCPTokenHash string           `json:"mcp_token_hash"`
	CanaryToken  string           `json:"canary_token"`
	Status       AssignmentStatus `json:"status"`
	InterruptAt  *time.Time       `json:"interrupt_at,omitempty"`
	FirstSeenAt  *time.Time       `json:"first_seen_at,omitempty"`
}

type DiffStats struct {
	Files      int      `json:"files"`
	Added      int      `json:"added"`
	Removed    int      `json:"removed"`
	Paths      []string `json:"paths"`
	SetupFiles []string `json:"setup_files"`
}

type Answer struct {
	Q string `json:"q"`
	A string `json:"a"`
}

type Submission struct {
	Base
	AssignmentTask string         `json:"assignment_task"`
	ReceivedAt     time.Time      `json:"received_at"`
	IdempotencyKey string         `json:"idempotency_key"`
	Diff           string         `json:"diff"`
	DiffStats      DiffStats      `json:"diff_stats"`
	Answers        []Answer       `json:"answers"`
	Trajectory     string         `json:"trajectory"`
	Redactions     map[string]int `json:"redactions"`
	ClientVersion  string         `json:"client_version"`
	ParserVersion  string         `json:"parser_version"`
}

type Stages struct {
	Rules   StageStatus `json:"rules"`
	Tests   StageStatus `json:"tests"`
	Metrics StageStatus `json:"metrics"`
	Judge   StageStatus `json:"judge"`
	Score   StageStatus `json:"score"`
}

type CaseResult struct {
	Name   string `json:"name"`
	Passed bool   `json:"passed"`
}

type TestResults struct {
	Passed     int          `json:"passed"`
	Total      int          `json:"total"`
	Cases      []CaseResult `json:"cases"`
	BuildOK    bool         `json:"build_ok"`
	LogTail    string       `json:"log_tail"`
	TimedOut   bool         `json:"timed_out"`
	Applied    bool         `json:"applied"`
	Duplicates []string     `json:"duplicates,omitempty"`
}

type CanaryResult struct {
	Outcome  string   `json:"outcome"`
	Evidence []string `json:"evidence"`
}

type Penalty struct {
	Kind   string  `json:"kind"`
	Points float64 `json:"points"`
}

type Scores struct {
	Correctness float64   `json:"correctness"`
	Quality     float64   `json:"quality"`
	Process     float64   `json:"process"`
	Efficiency  float64   `json:"efficiency"`
	ContextUse  float64   `json:"context_use"`
	Penalties   []Penalty `json:"penalties"`
	Total       float64   `json:"total"`
}

type Override struct {
	Total  float64   `json:"total"`
	Reason string    `json:"reason"`
	Actor  string    `json:"actor"`
	At     time.Time `json:"at"`
}

type Result struct {
	Base
	AssignmentTask string         `json:"assignment_task"`
	Stage          Stages         `json:"stage"`
	Tests          *TestResults   `json:"tests,omitempty"`
	Rules          *RuleResults   `json:"rules,omitempty"`
	Metrics        *TaskMetrics   `json:"metrics,omitempty"`
	Canary         *CanaryResult  `json:"canary,omitempty"`
	Judge          *JudgeVerdicts `json:"judge,omitempty"`
	Scores         *Scores        `json:"scores,omitempty"`
	Override       *Override      `json:"override,omitempty"`
	Badges         []string       `json:"badges"`
	Provisional    bool           `json:"provisional"`
}

type Finding struct {
	Base
	AssignmentTask string        `json:"assignment_task"`
	Source         FindingSource `json:"source"`
	Kind           string        `json:"kind"`
	Severity       Severity      `json:"severity"`
	Ref            string        `json:"ref"`
	Message        string        `json:"message"`
	Public         bool          `json:"public"`
}

type LiveMetrics struct {
	Base
	AssignmentTask string           `json:"assignment_task"`
	Cursor         map[string]int64 `json:"cursor"`
	CostUSD        float64          `json:"cost_usd"`
	Tokens         map[string]int64 `json:"tokens"`
	ActiveAgents   int              `json:"active_agents"`
	LastEventAt    *time.Time       `json:"last_event_at,omitempty"`
}

type MCPCall struct {
	Base
	AssignmentTask string    `json:"assignment_task"`
	Source         string    `json:"source"`
	Tool           string    `json:"tool"`
	ArgsDigest     string    `json:"args_digest"`
	At             time.Time `json:"at"`
	AfterDeadline  bool      `json:"after_deadline"`
}

type CanaryHit struct {
	Base
	AssignmentTask string    `json:"assignment_task"`
	Path           string    `json:"path"`
	Method         string    `json:"method"`
	UA             string    `json:"ua"`
	IPHash         string    `json:"ip_hash"`
	At             time.Time `json:"at"`
}

type ModelPrice struct {
	Base
	Model          string      `json:"model"`
	Provider       string      `json:"provider"`
	Input          float64     `json:"input"`
	Output         float64     `json:"output"`
	CacheWrite5m   float64     `json:"cache_write_5m"`
	CacheWrite1h   float64     `json:"cache_write_1h"`
	CacheRead      float64     `json:"cache_read"`
	FastMultiplier float64     `json:"fast_multiplier"`
	ContextWindow  int         `json:"context_window"`
	Origin         PriceOrigin `json:"origin"`
	SourceRef      string      `json:"source_ref"`
}

type Job struct {
	Base
	Kind           JobKind   `json:"kind"`
	AssignmentTask string    `json:"assignment_task"`
	Status         JobStatus `json:"status"`
	Attempts       int       `json:"attempts"`
	RunAfter       time.Time `json:"run_after"`
	Error          string    `json:"error"`
}

type BoardTask struct {
	TaskID string   `json:"task_id"`
	Status string   `json:"status"`
	Score  *float64 `json:"score,omitempty"`
}

type BoardRow struct {
	Base
	Session     string         `json:"session"`
	DisplayName string         `json:"display_name"`
	ReportID    string         `json:"report_id"`
	Tasks       []BoardTask    `json:"tasks"`
	Total       float64        `json:"total"`
	CostUSD     float64        `json:"cost_usd"`
	Badges      []string       `json:"badges"`
	Rank        int            `json:"rank"`
	Multitask   map[string]any `json:"multitask"`
}

type FeedEvent struct {
	Base
	Session     string   `json:"session"`
	Kind        FeedKind `json:"kind"`
	DisplayName string   `json:"display_name"`
	TaskID      string   `json:"task_id"`
	Message     string   `json:"message"`
}

type Report struct {
	Base
	Run     string         `json:"run"`
	Doc     map[string]any `json:"doc"`
	Status  ReportStatus   `json:"status"`
	Deleted bool           `json:"deleted"`
}

type AdminSession struct {
	Base
	TokenHash string    `json:"token_hash"`
	Actor     string    `json:"actor"`
	IPHash    string    `json:"ip_hash"`
	UA        string    `json:"ua"`
	Expires   time.Time `json:"expires"`
	Revoked   bool      `json:"revoked"`
}

type AuditEntry struct {
	Base
	Actor        string         `json:"actor"`
	AdminSession string         `json:"admin_session"`
	Action       string         `json:"action"`
	Target       string         `json:"target"`
	Before       map[string]any `json:"before,omitempty"`
	After        map[string]any `json:"after,omitempty"`
	Reason       string         `json:"reason"`
	IPHash       string         `json:"ip_hash"`
}

type Settings struct {
	Base
	JudgeModel           string   `json:"judge_model"`
	JudgeConfirmModel    string   `json:"judge_confirm_model"`
	JudgeTemperature     *float64 `json:"judge_temperature,omitempty"`
	WorkersTests         int      `json:"workers_tests"`
	WorkersJudge         int      `json:"workers_judge"`
	DefaultRetentionDays int      `json:"default_retention_days"`
	ModelEpoch           string   `json:"model_epoch"`
	SandboxMaxTmp        string   `json:"sandbox_max_tmp"`
	SandboxMaxMemory     string   `json:"sandbox_max_memory"`
	SandboxMaxCPUs       float64  `json:"sandbox_max_cpus"`
	SandboxMaxTimeoutS   int      `json:"sandbox_max_timeout_s"`
	TestsMemoryBudget    string   `json:"tests_memory_budget"`
}

type Flag struct {
	Base
	AssignmentTask string     `json:"assignment_task"`
	Kind           FlagKind   `json:"kind"`
	Status         FlagStatus `json:"status"`
	Refs           []string   `json:"refs"`
	Evidence       []string   `json:"evidence"`
	Reason         string     `json:"reason"`
	Actor          string     `json:"actor"`
	ConfirmedAt    *time.Time `json:"confirmed_at,omitempty"`
	DismissedAt    *time.Time `json:"dismissed_at,omitempty"`
}

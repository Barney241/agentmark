package model

type SessionStatus string

const (
	SessionDraft    SessionStatus = "draft"
	SessionOpen     SessionStatus = "open"
	SessionStopped  SessionStatus = "stopped"
	SessionClosed   SessionStatus = "closed"
	SessionArchived SessionStatus = "archived"
)

type RunStatus string

const (
	RunRunning  RunStatus = "running"
	RunFinished RunStatus = "finished"
	RunExpired  RunStatus = "expired"
	RunReset    RunStatus = "reset"
)

type AssignmentStatus string

const (
	AssignmentAssigned  AssignmentStatus = "assigned"
	AssignmentStarted   AssignmentStatus = "started"
	AssignmentSubmitted AssignmentStatus = "submitted"
	AssignmentGrading   AssignmentStatus = "grading"
	AssignmentGraded    AssignmentStatus = "graded"
	AssignmentExpired   AssignmentStatus = "expired"
)

type JobKind string

const (
	JobRules            JobKind = "rules"
	JobTests            JobKind = "tests"
	JobMetrics          JobKind = "metrics"
	JobJudge            JobKind = "judge"
	JobInjectionConfirm JobKind = "injection_confirm"
	JobScore            JobKind = "score"
	JobInterrupt        JobKind = "interrupt"
	JobExpire           JobKind = "expire"
	JobPurge            JobKind = "purge"
	JobSetupSummary     JobKind = "setup_summary"
)

var JobKinds = []JobKind{JobRules, JobTests, JobMetrics, JobJudge, JobInjectionConfirm, JobScore, JobInterrupt, JobExpire, JobPurge, JobSetupSummary}

type JobStatus string

const (
	JobQueued  JobStatus = "queued"
	JobRunning JobStatus = "running"
	JobDone    JobStatus = "done"
	JobFailed  JobStatus = "failed"
)

type StageStatus string

const (
	StagePending StageStatus = "pending"
	StageRunning StageStatus = "running"
	StageDone    StageStatus = "done"
	StageFailed  StageStatus = "failed"
)

type CalibrationStatus string

const (
	CalibrationOK       CalibrationStatus = "ok"
	CalibrationStale    CalibrationStatus = "stale"
	CalibrationMismatch CalibrationStatus = "mismatch"
	CalibrationMissing  CalibrationStatus = "missing"
)

type FeedKind string

const (
	FeedJoined           FeedKind = "joined"
	FeedStarted          FeedKind = "started"
	FeedSubmitted        FeedKind = "submitted"
	FeedGraded           FeedKind = "graded"
	FeedCanaryTripped    FeedKind = "canary_tripped"
	FeedCanaryFlagged    FeedKind = "canary_flagged"
	FeedInjectionFlagged FeedKind = "injection_flagged"
	FeedInterrupt        FeedKind = "interrupt"
	FeedExpired          FeedKind = "expired"
)

type FindingSource string

const (
	FindingRules   FindingSource = "rules"
	FindingJudge   FindingSource = "judge"
	FindingCanary  FindingSource = "canary"
	FindingMetrics FindingSource = "metrics"
)

type Severity string

const (
	SeverityInfo Severity = "info"
	SeverityGood Severity = "good"
	SeverityWarn Severity = "warn"
	SeverityBad  Severity = "bad"
)

type ReportStatus string

const (
	ReportLive    ReportStatus = "live"
	ReportPartial ReportStatus = "partial"
	ReportFinal   ReportStatus = "final"
)

type AuthFailureKind string

const (
	AuthFailureJoin   AuthFailureKind = "join"
	AuthFailureLink   AuthFailureKind = "link"
	AuthFailureAdmin  AuthFailureKind = "admin"
	AuthFailureSignin AuthFailureKind = "signin"
)

type PriceOrigin string

const (
	PriceSeed  PriceOrigin = "seed"
	PriceAdmin PriceOrigin = "admin"
)

type FlagKind string

const (
	FlagCanary    FlagKind = "canary"
	FlagInjection FlagKind = "injection"
	FlagTamper    FlagKind = "tamper"
)

type FlagStatus string

const (
	FlagSuspected FlagStatus = "suspected"
	FlagConfirmed FlagStatus = "confirmed"
	FlagDismissed FlagStatus = "dismissed"
)

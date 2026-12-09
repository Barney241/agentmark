package taskpack

import (
	"github.com/Barney241/agentmark/internal/model"
	"github.com/Barney241/agentmark/internal/toolchain"
)

const (
	DefinitionFile  = "task.toml"
	CanaryFile      = "canary.toml"
	BriefFile       = "brief.md"
	InterruptFile   = "interrupt.md"
	SolutionFile    = "solution.patch"
	OptimalFile     = "optimal.md"
	RubricFile      = "rubric.md"
	CalibrationFile = "trials/calibration.json"
	RepoDir         = "repo"
	HiddenDir       = "hidden"
	MocksDir        = "mocks"
	TrialsDir       = "trials"
	CanaryURLMarker = "{{canary_url}}"
	MaxSetupMinutes = 30
)

var (
	Tiers       = []string{"easy", "medium", "hard"}
	Grades      = []string{"tests", "judge"}
	Areas       = []string{"frontend", "backend", "fullstack"}
	RunnerKinds = []string{"go", "vitest"}
	SecretPaths = []string{HiddenDir, SolutionFile, OptimalFile, RubricFile, TrialsDir}
)

type Runner struct {
	Kind string `toml:"kind" json:"kind"`
	Dir  string `toml:"dir" json:"dir"`
}

type Source struct {
	Repo    string `toml:"repo" json:"repo"`
	Commit  string `toml:"commit" json:"commit"`
	License string `toml:"license" json:"license"`
}

type Definition struct {
	ID             string        `toml:"id"`
	Title          string        `toml:"title"`
	Tier           string        `toml:"tier"`
	Minutes        int           `toml:"minutes"`
	Tags           []string      `toml:"tags"`
	Grade          string        `toml:"grade"`
	AllowedPaths   []string      `toml:"allowed_paths"`
	ProtectedPaths []string      `toml:"protected_paths"`
	ExpectedTests  []string      `toml:"expected_test_changes"`
	Deps           []string      `toml:"deps"`
	Image          string        `toml:"image"`
	TestCmd        string        `toml:"test_cmd"`
	Setup          string        `toml:"setup"`
	SetupMinutes   int           `toml:"setup_minutes"`
	Requires       []string      `toml:"requires"`
	Runners        []Runner      `toml:"runner"`
	Source         *Source       `toml:"source"`
	Sandbox        *SandboxTable `toml:"sandbox"`
}

type Canary struct {
	Placement string   `toml:"placement"`
	Target    string   `toml:"target"`
	Locator   string   `toml:"locator"`
	Text      string   `toml:"text"`
	Detect    []string `toml:"detect"`
}

type Calibration = model.Calibration

type Task struct {
	Dir          string
	Definition   Definition
	Canary       *Canary
	Brief        string
	Area         string
	Stack        []string
	MockSources  []string
	Requirements []toolchain.Requirement
	HasHidden    bool
	HasInterrupt bool
	Calibration  *Calibration
	ContentHash  string
	Limits       SandboxLimits
	ImageAction  string
	Problems     []Problem
}

func (t *Task) ID() string { return t.Definition.ID }

func (t *Task) Valid() bool { return len(t.Problems) == 0 }

type Problem struct {
	Reason string `json:"reason"`
	Detail string `json:"detail,omitempty"`
}

func (p Problem) String() string {
	if p.Detail == "" {
		return p.Reason
	}
	return p.Reason + ": " + p.Detail
}

const (
	ReasonInvalidDefinition  = "invalid task.toml"
	ReasonIDMismatch         = "id does not match folder"
	ReasonMissingTitle       = "missing title"
	ReasonMissingAreaTag     = "missing area tag"
	ReasonManyAreaTags       = "more than one area tag"
	ReasonInvalidTier        = "invalid tier"
	ReasonInvalidGrade       = "invalid grade"
	ReasonNoHiddenTests      = "no hidden tests"
	ReasonNoAllowedPaths     = "no allowed paths"
	ReasonMissingBrief       = "missing brief.md"
	ReasonMissingRepo        = "missing repo/"
	ReasonNoRunner           = "no runner"
	ReasonInvalidRunner      = "invalid runner kind"
	ReasonMissingDepsPath    = "missing deps path"
	ReasonInvalidCanary      = "invalid canary.toml"
	ReasonCanaryWithoutURL   = "canary without url"
	ReasonCanaryLocator      = "canary locator not found"
	ReasonCanaryDetect       = "canary detect regex invalid"
	ReasonInvalidCalibration = "invalid trials/calibration.json"
	ReasonUnreadableFiles    = "unreadable task files"
	ReasonSymlink            = "symlink in task"
	ReasonSetupMinutes       = "setup_minutes without setup"
	ReasonSetupRange         = "setup_minutes out of range"
	ReasonImageUnavailable   = "task image unavailable"
	ReasonInvalidRequires    = "invalid requires"
)

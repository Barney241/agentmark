package taskpack

import (
	"context"
	"errors"
	"sync"
)

var ErrNotImplemented = errors.New("not implemented yet")

type Case struct {
	Name   string `json:"name"`
	Runner string `json:"runner"`
	Dir    string `json:"dir"`
}

type RunnerOutput struct {
	Runner   Runner
	Stdout   []byte
	Files    map[string][]byte
	ExitCode int
	TimedOut bool
}

type CaseOutcome struct {
	Case
	Passed bool   `json:"passed"`
	Reason string `json:"reason,omitempty"`
}

type Outcome struct {
	Expected int           `json:"expected"`
	Passed   int           `json:"passed"`
	Cases    []CaseOutcome `json:"cases"`
	BuildOK  bool          `json:"build_ok"`
}

func (o Outcome) CorrectnessRatio() float64 {
	if !o.BuildOK || o.Expected == 0 {
		return 0
	}
	return float64(o.Passed) / float64(o.Expected)
}

type Scorer interface {
	ExpectedCases(task *Task) ([]Case, error)
	Score(expected []Case, outputs []RunnerOutput) (Outcome, error)
}

type ValidationReport struct {
	TaskID   string    `json:"task_id"`
	Problems []Problem `json:"problems"`
}

type Validator interface {
	Validate(ctx context.Context, task *Task) (ValidationReport, error)
}

type unimplementedScorer struct{}

func (unimplementedScorer) ExpectedCases(*Task) ([]Case, error) { return nil, ErrNotImplemented }

func (unimplementedScorer) Score([]Case, []RunnerOutput) (Outcome, error) {
	return Outcome{}, ErrNotImplemented
}

type unimplementedValidator struct{}

func (unimplementedValidator) Validate(context.Context, *Task) (ValidationReport, error) {
	return ValidationReport{}, ErrNotImplemented
}

var (
	mu               sync.RWMutex
	currentScorer    Scorer    = unimplementedScorer{}
	currentValidator Validator = unimplementedValidator{}
)

func UseScorer(s Scorer) {
	mu.Lock()
	defer mu.Unlock()
	currentScorer = s
}

func DefaultScorer() Scorer {
	mu.RLock()
	defer mu.RUnlock()
	return currentScorer
}

func UseValidator(v Validator) {
	mu.Lock()
	defer mu.Unlock()
	currentValidator = v
}

func DefaultValidator() Validator {
	mu.RLock()
	defer mu.RUnlock()
	return currentValidator
}

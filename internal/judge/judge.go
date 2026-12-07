package judge

import (
	"context"
	"encoding/json"

	"github.com/Barney241/agentmark/internal/registry"
)

type Kind string

const (
	KindQuality          Kind = "quality"
	KindProcess          Kind = "process"
	KindCorrectness      Kind = "correctness"
	KindInjectionConfirm Kind = "injection_confirm"
)

type Request struct {
	Kind             Kind
	Model            string
	AssignmentTaskID string
	TaskID           string
	CachedPrefix     string
	Body             string
}

type Verdict struct {
	Kind  Kind
	Model string
	Raw   json.RawMessage
}

type Judge interface {
	Judge(ctx context.Context, request Request) (Verdict, error)
}

type noopJudge struct{}

func (noopJudge) Judge(context.Context, Request) (Verdict, error) {
	return Verdict{}, registry.ErrNotImplemented
}

var Default = registry.NewSlot[Judge](noopJudge{})

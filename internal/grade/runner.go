package grade

import (
	"context"
	"io"
	"time"

	"github.com/Barney241/agentmark/internal/registry"
	"github.com/Barney241/agentmark/taskpack"
)

type Spec struct {
	JobID     string
	Image     string
	Workspace io.Reader
	Runners   []taskpack.Runner
	Deps      []string
	Timeout   time.Duration
}

type Run struct {
	Outputs  []taskpack.RunnerOutput
	BuildOK  bool
	TimedOut bool
	LogTail  string
}

type Runner interface {
	Run(ctx context.Context, spec Spec) (Run, error)
}

type noopRunner struct{}

func (noopRunner) Run(context.Context, Spec) (Run, error) { return Run{}, registry.ErrNotImplemented }

var Default = registry.NewSlot[Runner](noopRunner{})

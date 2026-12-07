package grade

import (
	"context"
	"time"

	"github.com/Barney241/agentmark/internal/registry"
	"github.com/Barney241/agentmark/taskpack"
)

const (
	SandboxTimeout      = 300 * time.Second
	SolutionTimeLimit   = SandboxTimeout / 2
	SandboxUser         = "65532:65532"
	WorkTmpfs           = "rw,exec,nosuid,size=192m,mode=1777"
	TmpTmpfs            = "rw,exec,nosuid,size=320m,mode=1777"
	SandboxMemory       = 1 << 30
	SandboxNanoCPUs     = 1_000_000_000
	SandboxPids         = 256
	SandboxLogCap       = 1 << 20
	captureSlack        = 4 << 10
	LogTailLines        = 40
	sandboxStderrCap    = 256 << 10
	removalGraceTimeout = 30 * time.Second
)

var SandboxEnv = []string{
	"HOME=/tmp",
	"XDG_CACHE_HOME=/tmp/cache",
	"GOCACHE=/tmp/go-build",
	"npm_config_cache=/tmp/npm",
	"CI=1",
	"NO_COLOR=1",
	"FORCE_COLOR=0",
}

type Spec struct {
	JobID     string
	Image     string
	Workspace []byte
	Plan      taskpack.Plan
	Deps      []string
	Env       []string
	Timeout   time.Duration
}

type Run struct {
	Outputs  []taskpack.RunnerOutput
	TimedOut bool
	ExitCode int
	LogTail  string
	Elapsed  time.Duration
}

type Runner interface {
	Run(ctx context.Context, spec Spec) (Run, error)
}

type noopRunner struct{}

func (noopRunner) Run(context.Context, Spec) (Run, error) { return Run{}, registry.ErrNotImplemented }

var Default = registry.NewSlot[Runner](noopRunner{})

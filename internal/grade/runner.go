package grade

import (
	"context"
	"strconv"
	"time"

	"github.com/Barney241/agentmark/internal/registry"
	"github.com/Barney241/agentmark/taskpack"
)

const (
	SandboxUser         = "65532:65532"
	WorkTmpfs           = "rw,exec,nosuid,size=192m,mode=1777"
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
	Limits    taskpack.SandboxLimits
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

func SolutionTimeLimit(limits taskpack.SandboxLimits) time.Duration {
	return limits.OrDefaults(taskpack.DefaultSandboxLimits).Timeout() / 2
}

func TmpTmpfs(limits taskpack.SandboxLimits) string {
	return "rw,exec,nosuid,size=" + strconv.FormatInt(limits.TmpBytes, 10) + ",mode=1777"
}

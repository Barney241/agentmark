package harness

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
)

func Prepare(ctx context.Context, repoRoot, tasksDir string, keep bool) (Config, func(), error) {
	work, err := os.MkdirTemp("", "agentmark-e2e-")
	if err != nil {
		return Config{}, nil, err
	}
	cleanup := func() {
		if keep {
			fmt.Fprintf(os.Stderr, "kept %s\n", work)
			return
		}
		_ = os.RemoveAll(work)
	}
	tasks, err := filepath.Abs(tasksDir)
	if err != nil {
		cleanup()
		return Config{}, nil, err
	}
	bins, err := Build(ctx, repoRoot, filepath.Join(work, "bin"), "e2e")
	if err != nil {
		cleanup()
		return Config{}, nil, err
	}
	return Config{RepoRoot: repoRoot, TasksDir: tasks, WorkRoot: work, Binaries: bins}, cleanup, nil
}

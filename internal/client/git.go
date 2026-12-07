package client

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

const gitWait = 2 * time.Minute

type Git struct {
	Dir      string
	ExtraEnv []string
}

func (g Git) Run(ctx context.Context, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, gitWait)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", append([]string{"-c", "core.hooksPath=" + os.DevNull, "-c", "core.pager=cat", "-c", "color.ui=false"}, args...)...)
	cmd.Dir = g.Dir
	cmd.Env = append(os.Environ(), append([]string{"GIT_TERMINAL_PROMPT=0", "GIT_LITERAL_PATHSPECS=1", "LC_ALL=C"}, g.ExtraEnv...)...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return stdout.String(), fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return stdout.String(), nil
}

func RootCommit(ctx context.Context, dir string) (string, error) {
	out, err := Git{Dir: dir}.Run(ctx, "rev-list", "--max-parents=0", "HEAD")
	if err != nil {
		return "", err
	}
	roots := strings.Fields(out)
	if len(roots) != 1 {
		return "", fmt.Errorf("%s has %d root commits, expected 1", dir, len(roots))
	}
	return roots[0], nil
}

func TopLevel(ctx context.Context, dir string) (string, error) {
	out, err := Git{Dir: dir}.Run(ctx, "rev-parse", "--show-toplevel")
	return strings.TrimSpace(out), err
}

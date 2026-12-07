package grade

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

const (
	gitAuthorName  = "agentmark"
	gitAuthorEmail = "tasks@agentmark.invalid"
)

type gitRepo struct {
	dir   string
	index string
}

func (g gitRepo) env() []string {
	env := []string{
		"GIT_DIR=" + g.dir,
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL=/dev/null",
		"HOME=" + g.dir,
		"GIT_AUTHOR_NAME=" + gitAuthorName, "GIT_AUTHOR_EMAIL=" + gitAuthorEmail,
		"GIT_COMMITTER_NAME=" + gitAuthorName, "GIT_COMMITTER_EMAIL=" + gitAuthorEmail,
		"PATH=" + os.Getenv("PATH"),
	}
	if g.index != "" {
		env = append(env, "GIT_INDEX_FILE="+g.index)
	}
	return env
}

func (g gitRepo) run(ctx context.Context, stdin []byte, extraEnv []string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-c", "safe.directory=*", "-c", "core.autocrlf=false"}, args...)...)
	cmd.Env = append(g.env(), extraEnv...)
	cmd.Dir = g.dir
	if stdin != nil {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return stdout.Bytes(), fmt.Errorf("git %s: %w: %s", args[0], err, strings.TrimSpace(stderr.String()))
	}
	return stdout.Bytes(), nil
}

func (g gitRepo) line(ctx context.Context, args ...string) (string, error) {
	out, err := g.run(ctx, nil, nil, args...)
	return strings.TrimSpace(string(out)), err
}

func newBareRepo(ctx context.Context, dir string) (gitRepo, error) {
	cmd := exec.CommandContext(ctx, "git", "init", "-q", "--bare", dir)
	cmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null")
	if out, err := cmd.CombinedOutput(); err != nil {
		return gitRepo{}, fmt.Errorf("git init: %w: %s", err, out)
	}
	return gitRepo{dir: dir}, nil
}

type treeEntry struct {
	mode string
	sha  string
	path string
}

func (g gitRepo) lsTree(ctx context.Context, treeish string) (map[string]treeEntry, error) {
	out, err := g.run(ctx, nil, nil, "ls-tree", "-r", "-z", "--full-tree", treeish)
	if err != nil {
		return nil, err
	}
	return parseEntries(out, false), nil
}

func (g gitRepo) lsIndex(ctx context.Context) (map[string]treeEntry, error) {
	out, err := g.run(ctx, nil, nil, "ls-files", "-s", "-z")
	if err != nil {
		return nil, err
	}
	return parseEntries(out, true), nil
}

func parseEntries(out []byte, fromIndex bool) map[string]treeEntry {
	entries := map[string]treeEntry{}
	for _, record := range strings.Split(string(out), "\x00") {
		meta, path, ok := strings.Cut(record, "\t")
		if !ok {
			continue
		}
		fields := strings.Fields(meta)
		if fromIndex && len(fields) >= 2 {
			entries[path] = treeEntry{mode: fields[0], sha: fields[1], path: path}
		} else if len(fields) >= 3 {
			entries[path] = treeEntry{mode: fields[0], sha: fields[2], path: path}
		}
	}
	return entries
}

package grade

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/Barney241/agentmark/taskpack"
)

const hiddenFileMode = "100644"

type Origin struct {
	repo       gitRepo
	RootCommit string
	cleanup    func()
}

func (o *Origin) Close() {
	if o != nil && o.cleanup != nil {
		o.cleanup()
	}
}

func OriginFromBundle(ctx context.Context, bundlePath, rootCommit string) (*Origin, error) {
	origin, err := newOrigin(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := origin.repo.run(ctx, nil, nil, "bundle", "unbundle", bundlePath); err != nil {
		origin.Close()
		return nil, err
	}
	if _, err := origin.repo.line(ctx, "cat-file", "-e", rootCommit+"^{commit}"); err != nil {
		origin.Close()
		return nil, fmt.Errorf("root commit %s not in bundle: %w", rootCommit, err)
	}
	origin.RootCommit = rootCommit
	return origin, nil
}

func OriginFromGitDir(ctx context.Context, gitDir, rootCommit string) (*Origin, error) {
	origin, err := newOrigin(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := origin.repo.run(ctx, nil, nil, "fetch", "-q", "--no-tags", gitDir, rootCommit); err != nil {
		origin.Close()
		return nil, err
	}
	origin.RootCommit = rootCommit
	return origin, nil
}

func OriginFromDir(ctx context.Context, dir string) (*Origin, error) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	origin, err := newOrigin(ctx)
	if err != nil {
		return nil, err
	}
	repo := origin.repo
	repo.index = filepath.Join(origin.repo.dir, "import-index")
	if _, err := repo.run(ctx, nil, []string{"GIT_WORK_TREE=" + dir}, "-C", dir, "add", "-A", "--", "."); err != nil {
		origin.Close()
		return nil, err
	}
	tree, err := repo.line(ctx, "write-tree")
	if err != nil {
		origin.Close()
		return nil, err
	}
	date := []string{"GIT_AUTHOR_DATE=2026-01-01T00:00:00Z", "GIT_COMMITTER_DATE=2026-01-01T00:00:00Z"}
	commit, err := repo.run(ctx, nil, date, "commit-tree", tree, "-m", "agentmark: root")
	if err != nil {
		origin.Close()
		return nil, err
	}
	origin.RootCommit = strings.TrimSpace(string(commit))
	return origin, nil
}

func newOrigin(ctx context.Context) (*Origin, error) {
	dir, err := os.MkdirTemp("", "agentmark-origin-")
	if err != nil {
		return nil, err
	}
	repo, err := newBareRepo(ctx, dir)
	if err != nil {
		os.RemoveAll(dir)
		return nil, err
	}
	return &Origin{repo: repo, cleanup: func() { os.RemoveAll(dir) }}, nil
}

type WorkspaceRequest struct {
	Diff           []byte
	ProtectedPaths []string
	Hidden         []taskpack.HiddenFile
}

type Workspace struct {
	Tar        []byte
	Applied    bool
	ApplyError string
	Paths      []string
	Restored   []string
}

func (w Workspace) HasDir(dir string) bool {
	prefix := strings.TrimSuffix(dir, "/") + "/"
	for _, path := range w.Paths {
		if strings.HasPrefix(path, prefix) {
			return true
		}
	}
	return false
}

func (o *Origin) Build(ctx context.Context, request WorkspaceRequest) (Workspace, error) {
	indexDir, err := os.MkdirTemp("", "agentmark-index-")
	if err != nil {
		return Workspace{}, err
	}
	defer os.RemoveAll(indexDir)
	repo := o.repo
	repo.index = filepath.Join(indexDir, "index")
	if _, err := repo.run(ctx, nil, nil, "read-tree", o.RootCommit); err != nil {
		return Workspace{}, err
	}
	workspace := Workspace{Applied: true}
	if len(bytes.TrimSpace(request.Diff)) > 0 {
		if _, err := repo.run(ctx, request.Diff, nil, "apply", "--cached", "--whitespace=nowarn", "-"); err != nil {
			workspace.Applied = false
			workspace.ApplyError = err.Error()
			return workspace, nil
		}
		if problem, err := o.appliedChangeProblem(ctx, repo, request.Diff); err != nil || problem != "" {
			if err != nil {
				return Workspace{}, err
			}
			workspace.Applied = false
			workspace.ApplyError = problem
			return workspace, nil
		}
	}
	restored, err := o.resetProtected(ctx, repo, request.ProtectedPaths)
	if err != nil {
		return Workspace{}, err
	}
	workspace.Restored = restored
	if err := addHidden(ctx, repo, request.Hidden); err != nil {
		return Workspace{}, err
	}
	tree, err := repo.line(ctx, "write-tree")
	if err != nil {
		return Workspace{}, err
	}
	entries, err := repo.lsTree(ctx, tree)
	if err != nil {
		return Workspace{}, err
	}
	for path := range entries {
		workspace.Paths = append(workspace.Paths, path)
	}
	sort.Strings(workspace.Paths)
	tar, err := repo.run(ctx, nil, nil, "archive", "--format=tar", "--mtime="+time.Unix(0, 0).UTC().Format(time.RFC3339), tree)
	if err != nil {
		return Workspace{}, err
	}
	workspace.Tar = tar
	return workspace, nil
}

var unsafeEntryModes = map[string]string{"120000": "a symlink", "160000": "a submodule"}

func (o *Origin) appliedChangeProblem(ctx context.Context, repo gitRepo, diff []byte) (string, error) {
	if problem := DiffIntegrityProblem(diff); problem != "" {
		return problem, nil
	}
	raw, err := repo.run(ctx, nil, nil, "diff", "--cached", "--raw", "--no-renames", "-z", o.RootCommit)
	if err != nil {
		return "", err
	}
	applied := map[string]bool{}
	fields := strings.Split(strings.TrimSuffix(string(raw), "\x00"), "\x00")
	for i := 0; i+1 < len(fields); i += 2 {
		meta := strings.Fields(strings.TrimPrefix(fields[i], ":"))
		path := fields[i+1]
		if len(meta) >= 2 {
			if kind, unsafe := unsafeEntryModes[meta[1]]; unsafe {
				return fmt.Sprintf("diff adds %s at %s", kind, path), nil
			}
		}
		applied[path] = true
	}
	parsed := map[string]bool{}
	for _, change := range ParseDiff(diff) {
		for _, path := range change.Paths() {
			parsed[path] = true
		}
	}
	for path := range applied {
		if !parsed[path] {
			return fmt.Sprintf("diff changes %s under a path the diff headers do not name", path), nil
		}
	}
	return "", nil
}

func (o *Origin) resetProtected(ctx context.Context, repo gitRepo, patterns []string) ([]string, error) {
	if len(patterns) == 0 {
		return nil, nil
	}
	root, err := repo.lsTree(ctx, o.RootCommit)
	if err != nil {
		return nil, err
	}
	index, err := repo.lsIndex(ctx)
	if err != nil {
		return nil, err
	}
	candidates := map[string]bool{}
	for path := range root {
		candidates[path] = true
	}
	for path := range index {
		candidates[path] = true
	}
	var restored []string
	var info strings.Builder
	for path := range candidates {
		if !MatchAny(patterns, path) {
			continue
		}
		original, inRoot := root[path]
		current, inIndex := index[path]
		switch {
		case inRoot && (!inIndex || current.sha != original.sha || current.mode != original.mode):
			fmt.Fprintf(&info, "%s %s\t%s\n", original.mode, original.sha, path)
			restored = append(restored, path)
		case !inRoot && inIndex:
			fmt.Fprintf(&info, "0 %s\t%s\n", strings.Repeat("0", len(current.sha)), path)
			restored = append(restored, path)
		}
	}
	if info.Len() > 0 {
		if _, err := repo.run(ctx, []byte(info.String()), nil, "update-index", "--index-info"); err != nil {
			return nil, err
		}
	}
	sort.Strings(restored)
	return restored, nil
}

func addHidden(ctx context.Context, repo gitRepo, files []taskpack.HiddenFile) error {
	if len(files) == 0 {
		return nil
	}
	var info strings.Builder
	for _, file := range files {
		sha, err := repo.run(ctx, file.Content, nil, "hash-object", "-w", "--stdin")
		if err != nil {
			return err
		}
		fmt.Fprintf(&info, "%s %s\t%s\n", hiddenFileMode, strings.TrimSpace(string(sha)), file.Path)
	}
	_, err := repo.run(ctx, []byte(info.String()), nil, "update-index", "--add", "--index-info")
	return err
}

func (o *Origin) RootPaths(ctx context.Context) (map[string]bool, error) {
	entries, err := o.repo.lsTree(ctx, o.RootCommit)
	if err != nil {
		return nil, err
	}
	paths := make(map[string]bool, len(entries))
	for path := range entries {
		paths[path] = true
	}
	return paths, nil
}

func (o *Origin) Contains(ctx context.Context, value string) bool {
	_, err := o.repo.run(ctx, nil, nil, "grep", "-q", "-F", "-e", value, o.RootCommit, "--")
	return err == nil
}

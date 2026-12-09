package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/filesystem"

	"github.com/Barney241/agentmark/internal/canary"
	"github.com/Barney241/agentmark/internal/mcptools"
	"github.com/Barney241/agentmark/internal/model"
	"github.com/Barney241/agentmark/internal/registry/routes"
	"github.com/Barney241/agentmark/internal/taskreg"
	"github.com/Barney241/agentmark/taskpack"
)

const (
	TaskMDFile       = "TASK.md"
	TaskJSONFile     = ".agentmark/task.json"
	bundleBranch     = "main"
	commitAuthor     = "agentmark"
	commitEmail      = "tasks@agentmark.invalid"
	gitCommandWait   = 60 * time.Second
	bundleFileName   = "task.bundle"
	bundleContentTyp = "application/x-git-bundle"
)

func init() {
	routes.Register(routes.Route{Audience: routes.Participant, Method: http.MethodGet, Path: "/api/am/assignments/{id}/bundle", Handle: getBundle})
}

type TaskJSON struct {
	Server           string `json:"server"`
	SessionCode      string `json:"session_code"`
	AssignmentTaskID string `json:"assignment_task_id"`
	TaskID           string `json:"task_id"`
	TaskToken        string `json:"task_token"`
}

type bundleInput struct {
	snapshotDir string
	task        *taskpack.Task
	taskMD      string
	taskJSON    TaskJSON
	canaryURL   string
	startedAt   time.Time
	message     string
}

type builtBundle struct {
	data       []byte
	rootCommit string
}

func buildBundle(ctx context.Context, in bundleInput) (builtBundle, error) {
	work, err := os.MkdirTemp("", "agentmark-bundle-")
	if err != nil {
		return builtBundle{}, err
	}
	defer os.RemoveAll(work)
	tree := filepath.Join(work, "tree")
	if err := copyRepo(filepath.Join(in.snapshotDir, taskpack.RepoDir), tree); err != nil {
		return builtBundle{}, err
	}
	rendered, err := canary.DefaultRenderer.Get().Render(in.task, in.canaryURL)
	if err != nil {
		return builtBundle{}, fmt.Errorf("render canary: %w", err)
	}
	for rel, content := range rendered.RepoFiles {
		if err := writeTreeFile(tree, rel, content); err != nil {
			return builtBundle{}, err
		}
	}
	taskJSON, err := json.MarshalIndent(in.taskJSON, "", "  ")
	if err != nil {
		return builtBundle{}, err
	}
	if err := writeTreeFile(tree, TaskMDFile, []byte(in.taskMD)); err != nil {
		return builtBundle{}, err
	}
	if err := writeTreeFile(tree, TaskJSONFile, append(taskJSON, '\n')); err != nil {
		return builtBundle{}, err
	}
	stamp := fmt.Sprintf("@%d +0000", in.startedAt.Unix())
	git := gitRunner{dir: tree, env: []string{
		"GIT_AUTHOR_NAME=" + commitAuthor, "GIT_AUTHOR_EMAIL=" + commitEmail, "GIT_AUTHOR_DATE=" + stamp,
		"GIT_COMMITTER_NAME=" + commitAuthor, "GIT_COMMITTER_EMAIL=" + commitEmail, "GIT_COMMITTER_DATE=" + stamp,
	}}
	bundlePath := filepath.Join(work, bundleFileName)
	steps := [][]string{
		{"init", "-q", "-b", bundleBranch},
		{"add", "-A", "-f"},
		{"commit", "-q", "--no-verify", "--no-gpg-sign", "-m", in.message},
		{"bundle", "create", "-q", bundlePath, bundleBranch},
	}
	for _, args := range steps {
		if _, err := git.run(ctx, args...); err != nil {
			return builtBundle{}, err
		}
	}
	head, err := git.run(ctx, "rev-parse", "HEAD")
	if err != nil {
		return builtBundle{}, err
	}
	data, err := os.ReadFile(bundlePath)
	if err != nil {
		return builtBundle{}, err
	}
	return builtBundle{data: data, rootCommit: strings.TrimSpace(head)}, nil
}

type gitRunner struct {
	dir string
	env []string
}

func (g gitRunner) run(ctx context.Context, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, gitCommandWait)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = g.dir
	cmd.Env = append(isolatedGitEnv(), g.env...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("git %s: %w: %s", args[0], err, strings.TrimSpace(stderr.String()))
	}
	return stdout.String(), nil
}

func isolatedGitEnv() []string {
	env := []string{"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull, "GIT_TERMINAL_PROMPT=0", "HOME=" + os.TempDir()}
	if path := os.Getenv("PATH"); path != "" {
		env = append(env, "PATH="+path)
	}
	return env
}

func writeTreeFile(root, rel string, content []byte) error {
	target := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	return os.WriteFile(target, content, 0o644)
}

func copyRepo(src, dst string) error {
	return filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			if d.Name() == ".git" {
				return filepath.SkipDir
			}
			return os.MkdirAll(target, 0o755)
		}
		if !d.Type().IsRegular() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		mode := os.FileMode(0o644)
		if info.Mode()&0o111 != 0 {
			mode = 0o755
		}
		in, err := os.Open(path)
		if err != nil {
			return err
		}
		defer in.Close()
		out, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
		if err != nil {
			return err
		}
		if _, err := io.Copy(out, in); err != nil {
			out.Close()
			return err
		}
		return out.Close()
	})
}

func snapshotDir(app core.App, taskRecord *core.Record, contentHash string) string {
	return taskreg.SnapshotDir(app.DataDir(), taskRecord.GetString("task_id"), contentHash)
}

func loadSnapshot(ctx context.Context, dir string) (*taskpack.Task, error) {
	return taskpack.LoadTask(ctx, dir, taskpack.Options{})
}

func ensureBundle(ctx context.Context, app core.App, session, run, assignment, taskRecord *core.Record) error {
	if assignment.GetString("root_commit") != "" && assignment.GetString("bundle") != "" {
		return nil
	}
	dir := snapshotDir(app, taskRecord, assignment.GetString("content_hash"))
	task, err := loadSnapshot(ctx, dir)
	if err != nil {
		return err
	}
	doc, err := taskDocFor(app, assignment, taskRecord)
	if err != nil {
		return err
	}
	taskID := taskRecord.GetString("task_id")
	built, err := buildBundle(ctx, bundleInput{
		snapshotDir: dir,
		task:        task,
		taskMD:      doc.render(),
		taskJSON: TaskJSON{
			Server: publicURL(app), SessionCode: session.GetString("code"),
			AssignmentTaskID: assignment.Id, TaskID: taskID, TaskToken: assignment.GetString("task_token"),
		},
		canaryURL: publicURL(app) + "/c/" + assignment.GetString("canary_token"),
		startedAt: run.GetDateTime("started_at").Time(),
		message: fmt.Sprintf("agentmark: %s\n\nAssignment: %s\nSeed: %s",
			taskID, assignment.Id, seedTag(session.GetString("seed"), assignment.Id)),
	})
	if err != nil {
		return err
	}
	file, err := filesystem.NewFileFromBytes(built.data, bundleFileName)
	if err != nil {
		return err
	}
	assignment.Set("bundle", file)
	assignment.Set("root_commit", built.rootCommit)
	return app.Save(assignment)
}

func taskDocFor(app core.App, assignment, taskRecord *core.Record) (taskDoc, error) {
	mcpToken, err := MCPToken(app, assignment.Id)
	if err != nil {
		return taskDoc{}, err
	}
	var sources, protected []string
	_ = taskRecord.UnmarshalJSONField("mock_sources", &sources)
	_ = taskRecord.UnmarshalJSONField("protected_paths", &protected)
	return taskDoc{
		Brief:          taskRecord.GetString("brief"),
		TaskToken:      assignment.GetString("task_token"),
		MCPURL:         publicURL(app) + "/mcp",
		MCPToken:       mcpToken,
		Tools:          MCPTools(sources),
		Datasets:       mcptools.Datasets(sources),
		ProtectedPaths: protected,
	}, nil
}

func getBundle(e *core.RequestEvent) error {
	participant := authedParticipant(e)
	assignment, _, err := ownedAssignment(e.App, participant, e.Request.PathValue("id"))
	if err != nil || assignment.GetString("bundle") == "" {
		return fail(e, http.StatusNotFound, ErrNotFound, "not found")
	}
	fsys, err := e.App.NewFilesystem()
	if err != nil {
		return e.InternalServerError("", err)
	}
	defer fsys.Close()
	reader, err := fsys.GetReader(assignment.BaseFilesPath() + "/" + assignment.GetString("bundle"))
	if err != nil {
		return e.InternalServerError("", err)
	}
	defer reader.Close()
	if assignment.GetString("status") == string(model.AssignmentAssigned) {
		assignment.Set("status", string(model.AssignmentStarted))
		assignment.Set("first_seen_at", now())
		if err := e.App.Save(assignment); err != nil {
			return e.InternalServerError("", err)
		}
	}
	return e.Stream(http.StatusOK, bundleContentTyp, reader)
}

func ownedAssignment(app core.App, participant *core.Record, assignmentID string) (*core.Record, *core.Record, error) {
	assignment, err := app.FindRecordById("assignment_tasks", assignmentID)
	if err != nil {
		return nil, nil, err
	}
	run, err := app.FindRecordById("runs", assignment.GetString("run"))
	if err != nil {
		return nil, nil, err
	}
	if run.GetString("participant") != participant.Id || run.GetString("status") == string(model.RunReset) {
		return nil, nil, fmt.Errorf("assignment %s not owned", assignmentID)
	}
	return assignment, run, nil
}

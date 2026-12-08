package client

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const (
	TaskFile       = "TASK.md"
	MetaDir        = ".agentmark"
	TaskJSONFile   = ".agentmark/task.json"
	sessionDirPref = "agentmark-"
	bundleBranch   = "main"
)

type TaskJSON struct {
	Server           string `json:"server"`
	SessionCode      string `json:"session_code"`
	AssignmentTaskID string `json:"assignment_task_id"`
	TaskID           string `json:"task_id"`
	TaskToken        string `json:"task_token"`
}

type Outcome string

const (
	Cloned    Outcome = "cloned"
	Unchanged Outcome = "unchanged"
	Foreign   Outcome = "foreign"
)

type Materialized struct {
	Task    StartTask
	Dir     string
	Outcome Outcome
}

func SessionDir(base, code string) string {
	return filepath.Join(base, sessionDirPref+code)
}

func TaskDirName(position int, taskID string) string {
	return strconv.Itoa(position) + "-" + taskID
}

type Workspace struct {
	Client *Client
	Base   string
	Code   string
}

func (w Workspace) Materialize(ctx context.Context, tasks []StartTask) ([]Materialized, error) {
	root, err := filepath.Abs(SessionDir(w.Base, w.Code))
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		return nil, err
	}
	results := make([]Materialized, 0, len(tasks))
	for _, task := range tasks {
		dir := filepath.Join(root, TaskDirName(task.Position, task.TaskID))
		outcome, err := w.materializeTask(ctx, task, dir)
		if err != nil {
			return results, fmt.Errorf("%s: %w", filepath.Base(dir), err)
		}
		results = append(results, Materialized{Task: task, Dir: dir, Outcome: outcome})
	}
	return results, nil
}

func (w Workspace) materializeTask(ctx context.Context, task StartTask, dir string) (Outcome, error) {
	if _, err := os.Stat(dir); err == nil {
		root, err := RootCommit(ctx, dir)
		if err != nil || root != task.RootCommit {
			return Foreign, nil
		}
		return Unchanged, writeTaskDoc(dir, task.TaskMD)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	if err := w.clone(ctx, task, dir); err != nil {
		os.RemoveAll(dir)
		return "", err
	}
	return Cloned, nil
}

func (w Workspace) clone(ctx context.Context, task StartTask, dir string) error {
	bundle, err := os.CreateTemp("", "agentmark-*.bundle")
	if err != nil {
		return err
	}
	defer os.Remove(bundle.Name())
	if err := w.Client.Bundle(ctx, task.BundleURL, bundle); err != nil {
		bundle.Close()
		return fmt.Errorf("download bundle: %w", err)
	}
	if err := bundle.Close(); err != nil {
		return err
	}
	if _, err := (Git{Dir: filepath.Dir(dir)}).Run(ctx, "clone", "-q", "-b", bundleBranch, bundle.Name(), dir); err != nil {
		return err
	}
	if _, err := (Git{Dir: dir}).Run(ctx, "remote", "remove", "origin"); err != nil {
		return err
	}
	root, err := RootCommit(ctx, dir)
	if err != nil {
		return err
	}
	if root != task.RootCommit {
		return fmt.Errorf("bundle root %s does not match the server's %s", root, task.RootCommit)
	}
	return writeTaskDoc(dir, task.TaskMD)
}

func writeTaskDoc(dir, content string) error {
	if content == "" {
		return nil
	}
	return os.WriteFile(filepath.Join(dir, TaskFile), []byte(content), 0o644)
}

func ReadTaskJSON(dir string) (TaskJSON, error) {
	var meta TaskJSON
	raw, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(TaskJSONFile)))
	if err != nil {
		return meta, err
	}
	return meta, json.Unmarshal(raw, &meta)
}

type LocalTask struct {
	Dir  string
	Root string
	Meta TaskJSON
}

func FindLocalTask(ctx context.Context, cwd string) (LocalTask, bool) {
	top, err := TopLevel(ctx, cwd)
	if err != nil || top == "" {
		return LocalTask{}, false
	}
	meta, err := ReadTaskJSON(top)
	if err != nil || meta.AssignmentTaskID == "" {
		return LocalTask{}, false
	}
	root, err := RootCommit(ctx, top)
	if err != nil {
		return LocalTask{}, false
	}
	return LocalTask{Dir: top, Root: root, Meta: meta}, true
}

func LocateTaskDir(ctx context.Context, cwd string, task StatusTask) (string, bool) {
	name := TaskDirName(task.Position, task.TaskID)
	candidates := []string{filepath.Join(cwd, name), filepath.Join(filepath.Dir(cwd), name)}
	if top, err := TopLevel(ctx, cwd); err == nil && top != "" {
		candidates = append(candidates, filepath.Join(filepath.Dir(top), name))
	}
	for _, candidate := range candidates {
		if root, err := RootCommit(ctx, candidate); err == nil && root == task.RootCommit {
			return candidate, true
		}
	}
	return "", false
}

func SiblingTaskDirs(sessionDir string) []string {
	entries, err := os.ReadDir(sessionDir)
	if err != nil {
		return nil
	}
	var dirs []string
	for _, entry := range entries {
		if entry.IsDir() && strings.Contains(entry.Name(), "-") {
			dirs = append(dirs, filepath.Join(sessionDir, entry.Name()))
		}
	}
	return dirs
}

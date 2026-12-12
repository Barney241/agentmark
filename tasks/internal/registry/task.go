package registry

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"time"

	"github.com/Barney241/agentmark/tasks/internal/scoring"
)

var (
	Tiers     = []string{"easy", "medium", "hard"}
	AreaTags  = []string{"frontend", "backend", "fullstack"}
	Graders   = []string{"tests"}
	TaskFiles = []string{"task.toml", "brief.md", "solution.patch", "optimal.md", "rubric.md", "go.mod"}
	TaskDirs  = []string{"repo", "hidden"}
)

type Source struct {
	Repo    string
	Commit  string
	License string
}

type Task struct {
	Dir            string
	ID             string
	Title          string
	Tier           string
	Minutes        int
	Tags           []string
	Grade          string
	AllowedPaths   []string
	ProtectedPaths []string
	Deps           []string
	Runners        []scoring.Runner
	Sandbox        scoring.Limits
	TestCmd        string
	Image          string
	Setup          string
	SetupMinutes   int
	Source         *Source
}

func (t Task) Path(parts ...string) string {
	return filepath.Join(append([]string{t.Dir}, parts...)...)
}

func Discover(root string) ([]Task, error) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, err
	}
	var tasks []Task
	for _, entry := range entries {
		manifest := filepath.Join(root, entry.Name(), "task.toml")
		if !entry.IsDir() || !fileExists(manifest) {
			continue
		}
		task, err := Load(filepath.Join(root, entry.Name()))
		if err != nil {
			return nil, fmt.Errorf("%s: %w", entry.Name(), err)
		}
		tasks = append(tasks, task)
	}
	sort.Slice(tasks, func(i, j int) bool { return tasks[i].ID < tasks[j].ID })
	return tasks, nil
}

func Load(dir string) (Task, error) {
	raw, err := os.ReadFile(filepath.Join(dir, "task.toml"))
	if err != nil {
		return Task{}, err
	}
	document, err := ParseTOML(string(raw))
	if err != nil {
		return Task{}, err
	}
	root := document.Root()
	task := Task{
		Dir:            dir,
		ID:             root.String("id"),
		Title:          root.String("title"),
		Tier:           root.String("tier"),
		Minutes:        root.Int("minutes"),
		Tags:           root.Strings("tags"),
		Grade:          root.String("grade"),
		AllowedPaths:   root.Strings("allowed_paths"),
		ProtectedPaths: root.Strings("protected_paths"),
		Deps:           root.Strings("deps"),
		TestCmd:        root.String("test_cmd"),
		Image:          root.String("image"),
		Setup:          root.String("setup"),
		SetupMinutes:   root.Int("setup_minutes"),
	}
	for _, runner := range document.ArrayTables["runner"] {
		task.Runners = append(task.Runners, scoring.Runner{Kind: runner.String("kind"), Dir: runner.String("dir"), Suite: runner.Strings("suite")})
	}
	task.Sandbox = scoring.DefaultLimits
	if sandbox, ok := document.Table("sandbox"); ok {
		task.Sandbox = sandboxLimits(sandbox)
	}
	if source, ok := document.Table("source"); ok {
		task.Source = &Source{
			Repo:    source.String("repo"),
			Commit:  source.String("commit"),
			License: source.String("license"),
		}
	}
	return task, nil
}

func (t Task) Validate() error {
	var problems []error
	require := func(ok bool, format string, args ...any) {
		if !ok {
			problems = append(problems, fmt.Errorf(format, args...))
		}
	}
	require(t.ID == filepath.Base(t.Dir), "id %q must match folder %q", t.ID, filepath.Base(t.Dir))
	require(t.Title != "", "title is required")
	require(slices.Contains(Tiers, t.Tier), "tier %q must be one of %v", t.Tier, Tiers)
	require(t.Minutes >= 15 && t.Minutes <= 30, "minutes %d must be within 15-30", t.Minutes)
	require(slices.Contains(Graders, t.Grade), "grade %q must be one of %v", t.Grade, Graders)
	require(len(t.AllowedPaths) > 0, "allowed_paths is required")
	require(t.TestCmd != "", "test_cmd is required")
	require(t.Image != "", "image is required")
	require(t.Setup != "", "setup is required (the command the CLI runs at join, before the timer)")
	require(t.SetupMinutes >= 1 && t.SetupMinutes <= 15, "setup_minutes %d must be within 1-15", t.SetupMinutes)
	require(len(t.Runners) > 0, "at least one [[runner]] is required")
	for _, runner := range t.Runners {
		require(runner.Kind == scoring.KindGo || runner.Kind == scoring.KindVitest, "runner kind %q must be go or vitest", runner.Kind)
		require(dirExists(t.Path("repo", runner.Dir)), "runner dir %q missing in repo/", runner.Dir)
	}
	for _, protected := range t.ProtectedPaths {
		require(fileExists(t.Path("repo", protected)), "protected path %q missing in repo/", protected)
	}
	if err := t.sandboxError(); err != nil {
		problems = append(problems, err)
	}
	require(validSize(t.Sandbox.Tmp, maxSandboxTmpMB), "sandbox tmp %q must be a size like 512m or 2g, at most 3g", t.Sandbox.Tmp)
	require(validSize(t.Sandbox.Memory, maxSandboxMemoryMB), "sandbox memory %q must be a size like 512m or 2g, at most 4g", t.Sandbox.Memory)
	require(t.Sandbox.CPUs >= 1 && t.Sandbox.CPUs <= maxSandboxCPUs, "sandbox cpus %d must be within 1-%d", t.Sandbox.CPUs, maxSandboxCPUs)
	require(t.Sandbox.Timeout >= time.Second && t.Sandbox.Timeout <= maxSandboxTimeout, "sandbox timeout_s %d must be within 1-%d", int(t.Sandbox.Timeout.Seconds()), int(maxSandboxTimeout.Seconds()))
	pnpmWorkspace := fileExists(t.Path("repo", "pnpm-lock.yaml"))
	for _, dep := range t.Deps {
		require(pnpmWorkspace || fileExists(t.Path("repo", filepath.Dir(dep), "package-lock.json")), "dep %q needs a package-lock.json next to it, or a pnpm-lock.yaml at the root of repo/", dep)
	}
	require(len(t.Deps) == 0 || fileExists(t.Path("Dockerfile")), "tasks with deps need a Dockerfile that bakes them under /deps")
	areas := 0
	for _, tag := range t.Tags {
		if slices.Contains(AreaTags, tag) {
			areas++
		}
	}
	require(areas == 1, "tags %v must contain exactly one of %v", t.Tags, AreaTags)
	require(len(t.Tags) >= 2, "tags %v must include at least one stack tag", t.Tags)
	if t.Source != nil {
		require(t.Source.Repo != "" && t.Source.Commit != "" && t.Source.License != "", "source needs repo, commit and license")
	}
	for _, name := range TaskFiles {
		require(fileExists(t.Path(name)), "missing %s", name)
	}
	for _, name := range TaskDirs {
		require(dirExists(t.Path(name)), "missing %s/", name)
	}
	return errors.Join(problems...)
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

func dirExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

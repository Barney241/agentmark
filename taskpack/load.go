package taskpack

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/Barney241/agentmark/internal/toolchain"
)

type ImageInspector interface {
	HasPath(ctx context.Context, image, path string) (bool, error)
}

type ImageProvider interface {
	ImageInspector
	Ensure(ctx context.Context, task *Task) (string, error)
}

type Options struct {
	Images          ImageInspector
	SandboxMaximums SandboxLimits
}

func LoadPack(ctx context.Context, packDir string, opts Options) ([]*Task, error) {
	entries, err := os.ReadDir(packDir)
	if err != nil {
		return nil, err
	}
	var tasks []*Task
	for _, entry := range entries {
		dir := filepath.Join(packDir, entry.Name())
		if strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		if entry.Type()&fs.ModeSymlink != 0 {
			task := &Task{Dir: dir, Definition: Definition{ID: entry.Name()}}
			task.addProblem(ReasonSymlink, entry.Name())
			tasks = append(tasks, task)
			continue
		}
		if !entry.IsDir() {
			continue
		}
		if _, err := os.Stat(filepath.Join(dir, DefinitionFile)); err != nil {
			continue
		}
		task, err := LoadTask(ctx, dir, opts)
		if err != nil {
			return nil, err
		}
		tasks = append(tasks, task)
	}
	sort.Slice(tasks, func(i, j int) bool { return tasks[i].Dir < tasks[j].Dir })
	return tasks, nil
}

func HasTasks(packDir string) bool {
	matches, _ := filepath.Glob(filepath.Join(packDir, "*", DefinitionFile))
	return len(matches) > 0
}

func LoadTask(ctx context.Context, dir string, opts Options) (*Task, error) {
	task := &Task{Dir: dir}
	meta, err := toml.DecodeFile(filepath.Join(dir, DefinitionFile), &task.Definition)
	if err != nil {
		task.Definition.ID = filepath.Base(dir)
		task.addProblem(ReasonInvalidDefinition, err.Error())
		return task, nil
	}
	if link := firstSymlink(dir); link != "" {
		task.addProblem(ReasonSymlink, link)
		return task, nil
	}
	hash, err := ContentHash(dir)
	if err != nil {
		task.addProblem(ReasonUnreadableFiles, err.Error())
		return task, nil
	}
	task.ContentHash = hash
	task.readFiles()
	task.validateDefinition()
	task.checkSandboxIsATable()
	task.rejectUnknownSandboxKeys(meta)
	task.resolveSandbox(opts.SandboxMaximums)
	task.loadCanary()
	task.loadCalibration()
	task.ensureImage(ctx, opts.Images)
	task.checkDeps(ctx, opts.Images)
	return task, nil
}

func (t *Task) addProblem(reason, detail string) {
	t.Problems = append(t.Problems, Problem{Reason: reason, Detail: detail})
}

func (t *Task) path(rel string) string { return filepath.Join(t.Dir, filepath.FromSlash(rel)) }

func (t *Task) readFiles() {
	if brief, err := os.ReadFile(t.path(BriefFile)); err == nil {
		t.Brief = string(brief)
	} else {
		t.addProblem(ReasonMissingBrief, "")
	}
	if info, err := os.Stat(t.path(RepoDir)); err != nil || !info.IsDir() {
		t.addProblem(ReasonMissingRepo, "")
	}
	t.HasHidden = dirHasFiles(t.path(HiddenDir))
	_, err := os.Stat(t.path(InterruptFile))
	t.HasInterrupt = err == nil
	mocks, _ := filepath.Glob(filepath.Join(t.path(MocksDir), "*.json"))
	for _, mock := range mocks {
		t.MockSources = append(t.MockSources, strings.TrimSuffix(filepath.Base(mock), ".json"))
	}
	sort.Strings(t.MockSources)
}

func (t *Task) validateDefinition() {
	def := t.Definition
	if def.ID != filepath.Base(t.Dir) {
		t.addProblem(ReasonIDMismatch, fmt.Sprintf("id %q in folder %q", def.ID, filepath.Base(t.Dir)))
	}
	if strings.TrimSpace(def.Title) == "" {
		t.addProblem(ReasonMissingTitle, "")
	}
	for _, tag := range def.Tags {
		if slices.Contains(Areas, tag) {
			if t.Area != "" {
				t.addProblem(ReasonManyAreaTags, "")
				continue
			}
			t.Area = tag
		} else {
			t.Stack = append(t.Stack, tag)
		}
	}
	if t.Area == "" {
		t.addProblem(ReasonMissingAreaTag, "")
	}
	if !slices.Contains(Tiers, def.Tier) {
		t.addProblem(ReasonInvalidTier, def.Tier)
	}
	if !slices.Contains(Grades, def.Grade) {
		t.addProblem(ReasonInvalidGrade, def.Grade)
	}
	if len(def.AllowedPaths) == 0 {
		t.addProblem(ReasonNoAllowedPaths, "")
	}
	if def.Grade == "tests" {
		if !t.HasHidden {
			t.addProblem(ReasonNoHiddenTests, "")
		}
		if len(def.Runners) == 0 {
			t.addProblem(ReasonNoRunner, "")
		}
	}
	for _, runner := range def.Runners {
		if !slices.Contains(RunnerKinds, runner.Kind) {
			t.addProblem(ReasonInvalidRunner, runner.Kind)
		}
	}
	t.validateSetup()
	t.parseRequires()
	t.checkRequiresIsStrippable()
}

func (t *Task) parseRequires() {
	requirements, err := toolchain.ParseList(t.Definition.Requires)
	if err != nil {
		t.addProblem(ReasonInvalidRequires, err.Error())
		return
	}
	t.Requirements = requirements
}

func (t *Task) validateSetup() {
	def := t.Definition
	if def.SetupMinutes < 0 || def.SetupMinutes > MaxSetupMinutes {
		t.addProblem(ReasonSetupRange, fmt.Sprintf("%d (0-%d)", def.SetupMinutes, MaxSetupMinutes))
	}
	if def.SetupMinutes > 0 && strings.TrimSpace(def.Setup) == "" {
		t.addProblem(ReasonSetupMinutes, "")
	}
}

func (t *Task) loadCanary() {
	raw, err := os.ReadFile(t.path(CanaryFile))
	if errors.Is(err, fs.ErrNotExist) {
		return
	}
	var canary Canary
	if err == nil {
		_, err = toml.Decode(string(raw), &canary)
	}
	if err != nil {
		t.addProblem(ReasonInvalidCanary, err.Error())
		return
	}
	t.Canary = &canary
	if !strings.Contains(canary.Text, CanaryURLMarker) {
		t.addProblem(ReasonCanaryWithoutURL, "")
	}
	for _, pattern := range canary.Detect {
		if _, err := regexp.Compile(pattern); err != nil {
			t.addProblem(ReasonCanaryDetect, err.Error())
		}
	}
	switch canary.Placement {
	case "mock":
		t.checkMockLocator(canary)
	case "file":
		t.checkFileTarget(canary)
	default:
		t.addProblem(ReasonInvalidCanary, fmt.Sprintf("placement %q", canary.Placement))
	}
}

func (t *Task) checkMockLocator(canary Canary) {
	raw, err := os.ReadFile(t.path(canary.Target))
	if err != nil {
		t.addProblem(ReasonCanaryLocator, "target "+canary.Target+" not found")
		return
	}
	var doc any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.addProblem(ReasonCanaryLocator, err.Error())
		return
	}
	if _, err := Locate(doc, canary.Locator); err != nil {
		t.addProblem(ReasonCanaryLocator, err.Error())
	}
}

func (t *Task) checkFileTarget(canary Canary) {
	raw, err := os.ReadFile(filepath.Join(t.path(RepoDir), filepath.FromSlash(canary.Target)))
	if err != nil {
		t.addProblem(ReasonCanaryLocator, "target "+canary.Target+" not found in repo/")
		return
	}
	if canary.Locator != "" && !strings.Contains(string(raw), canary.Locator) {
		t.addProblem(ReasonCanaryLocator, "anchor not found in "+canary.Target)
	}
}

func (t *Task) loadCalibration() {
	raw, err := os.ReadFile(t.path(CalibrationFile))
	if err != nil {
		return
	}
	var calibration Calibration
	if err := json.Unmarshal(raw, &calibration); err != nil {
		t.addProblem(ReasonInvalidCalibration, err.Error())
		return
	}
	t.Calibration = &calibration
}

func (t *Task) ensureImage(ctx context.Context, images ImageInspector) {
	provider, ok := images.(ImageProvider)
	if !ok || !t.Valid() || t.GradingImage() == "" {
		return
	}
	action, err := provider.Ensure(ctx, t)
	if err != nil {
		t.addProblem(ReasonImageUnavailable, err.Error())
		return
	}
	t.ImageAction = action
}

func (t *Task) checkDeps(ctx context.Context, images ImageInspector) {
	if images == nil || !t.Valid() {
		return
	}
	for _, dep := range t.Definition.Deps {
		ok, err := images.HasPath(ctx, t.GradingImage(), "/deps/"+strings.TrimPrefix(dep, "/"))
		if err != nil {
			t.addProblem(ReasonImageUnavailable, err.Error())
			return
		}
		if !ok {
			t.addProblem(ReasonMissingDepsPath, dep)
		}
	}
}

func dirHasFiles(dir string) bool {
	found := false
	_ = filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			found = true
			return filepath.SkipAll
		}
		return nil
	})
	return found
}

func firstSymlink(dir string) string {
	var found string
	_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || found != "" {
			return err
		}
		if d.Type()&fs.ModeSymlink != 0 {
			found, _ = filepath.Rel(dir, path)
			return filepath.SkipAll
		}
		return nil
	})
	return filepath.ToSlash(found)
}

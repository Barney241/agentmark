package acceptance

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/cucumber/godog"

	"github.com/Barney241/agentmark/internal/grade"
	"github.com/Barney241/agentmark/internal/model"
	"github.com/Barney241/agentmark/internal/packtest"
	"github.com/Barney241/agentmark/taskpack"
)

const (
	thresholdRunCount    = 20
	defaultPassingMinute = 15
)

type calibrationState struct {
	runs           []model.CalibrationRun
	passingMinutes float64
	tier           string
	trial          grade.TrialDir
	calibration    *model.Calibration
	hash           string
}

func (w *world) registerCalibration(sc *godog.ScenarioContext) {
	c := &w.calibration
	sc.Step(`^the trial harness prepares a run for "([^"]*)"$`, w.prepareTrial)
	sc.Step(`^the temp dir outside the agentmark checkout contains only repo/, TASK\.md from brief\.md and the mock fixtures as files$`, w.trialHasOnlyMaterials)
	sc.Step(`^it has a fresh root commit like a participant's$`, w.trialHasRootCommit)
	sc.Step(`^it contains no hidden/, solution\.patch, optimal\.md, rubric\.md or trials/$`, w.trialHasNoSecrets)

	sc.Step(`^one-shot runs where ([\d.]+) pass at least 80% of hidden tests in a median of (\d+) minutes and the reference solution passes$`, c.oneShotRuns)
	sc.Step(`^(no guided run|a guided run passes|no guided run passes)$`, c.guidedRuns)
	sc.Step(`^a claimed tier "([^"]*)" gets verdict "([^"]*)"$`, c.claimedTierVerdict)

	sc.Step(`^an? (easy|medium|hard) task whose median wall time of passing runs is (\d+) minutes$`, c.tierWithPassingMinutes)
	sc.Step(`^the verdict is "([^"]*)" with reason "([^"]*)"$`, c.verdictWithReason)
	sc.Step(`^the time target does not cause a mismatch$`, c.verdictIsOK)
	sc.Step(`^only 2 one-shot runs from one model$`, c.twoRunsOneModel)

	sc.Step(`^calibrated_at is (\d+) days ago$`, c.calibratedDaysAgo)
	sc.Step(`^status is "([^"]*)"$`, c.statusIs)

	sc.Step(`^the admin marks a new model generation in settings$`, w.markNewModelGeneration)
	sc.Step(`^every task's calibration becomes "([^"]*)"$`, w.everyCalibrationIs)
}

func (w *world) prepareTrial(taskID string) error {
	var task *taskpack.Task
	err := w.withT(func(t *testingT) {
		dir := packtest.CopyExample(t, w.packDir, taskID)
		loaded, err := taskpack.LoadTask(context.Background(), dir, taskpack.Options{})
		if err != nil {
			t.Fatal(err)
		}
		task = loaded
	})
	if err != nil {
		return err
	}
	workRoot := filepath.Join(w.root, "trials")
	trial, err := grade.StageTrial(context.Background(), task, workRoot, "r1")
	w.calibration.trial = trial
	return err
}

func trialFiles(workdir string) ([]string, error) {
	var files []string
	err := filepath.WalkDir(workdir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(workdir, path)
		if entry.IsDir() && rel == ".git" {
			return filepath.SkipDir
		}
		if !entry.IsDir() {
			files = append(files, filepath.ToSlash(rel))
		}
		return nil
	})
	return files, err
}

func (w *world) trialHasOnlyMaterials() error {
	trial := w.calibration.trial
	if strings.HasPrefix(trial.Root, packtest.RepoRoot()) {
		return fmt.Errorf("trial dir %s is inside the agentmark checkout", trial.Root)
	}
	files, err := trialFiles(trial.Workdir)
	if err != nil {
		return err
	}
	repoFiles, err := trialFiles(filepath.Join(packtest.ExamplesDir(), packtest.ExampleTaskID, taskpack.RepoDir))
	if err != nil {
		return err
	}
	allowed := map[string]bool{grade.TrialTaskFile: true}
	for _, file := range repoFiles {
		allowed[file] = true
	}
	mocks := 0
	for _, file := range files {
		switch {
		case strings.HasPrefix(file, grade.TrialMocksDir+"/"):
			mocks++
		case !allowed[file]:
			return fmt.Errorf("unexpected file %s in the trial dir", file)
		}
	}
	if mocks == 0 {
		return fmt.Errorf("no mock fixtures in the trial dir: %v", files)
	}
	brief, err := os.ReadFile(filepath.Join(trial.Workdir, grade.TrialTaskFile))
	if err != nil {
		return err
	}
	source, err := os.ReadFile(filepath.Join(packtest.ExamplesDir(), packtest.ExampleTaskID, taskpack.BriefFile))
	if err != nil {
		return err
	}
	if !strings.HasPrefix(string(brief), strings.TrimRight(string(source), "\n")) {
		return fmt.Errorf("TASK.md does not start with brief.md")
	}
	return nil
}

func (w *world) trialHasRootCommit() error {
	root, err := w.calibration.trial.RootCommit(context.Background())
	if err != nil {
		return err
	}
	if len(strings.Fields(root)) != 1 || len(root) != 40 {
		return fmt.Errorf("want exactly one root commit, got %q", root)
	}
	diff, err := w.calibration.trial.Diff(context.Background())
	if err != nil || len(diff) != 0 {
		return fmt.Errorf("fresh trial has changes: %q %v", diff, err)
	}
	return nil
}

func (w *world) trialHasNoSecrets() error {
	files, err := trialFiles(w.calibration.trial.Root)
	if err != nil {
		return err
	}
	for _, file := range files {
		for _, secret := range []string{"hidden/", taskpack.SolutionFile, taskpack.OptimalFile, taskpack.RubricFile, "trials/"} {
			if strings.Contains(file, secret) {
				return fmt.Errorf("trial dir contains %s", file)
			}
		}
	}
	return nil
}

func calibrationRun(id, modelName, setup string, passRate, minutes float64) model.CalibrationRun {
	return model.CalibrationRun{ID: id, Agent: "claude-code", Model: modelName, Setup: setup, PassRate: passRate, WallS: minutes * 60}
}

func oneShotSet(rate float64, passingMinutes float64) []model.CalibrationRun {
	passing := int(rate*thresholdRunCount + 0.5)
	runs := make([]model.CalibrationRun, 0, thresholdRunCount)
	for i := 0; i < thresholdRunCount; i++ {
		modelName := []string{"model-a", "model-b"}[i%2]
		passRate := 0.2
		if i < passing {
			passRate = 1
		}
		runs = append(runs, calibrationRun(fmt.Sprintf("r%d", i+1), modelName, grade.SetupOneShot, passRate, passingMinutes))
	}
	return runs
}

func (c *calibrationState) oneShotRuns(rate, minutes float64) error {
	c.runs = oneShotSet(rate, minutes)
	c.passingMinutes = minutes
	return nil
}

func (c *calibrationState) guidedRuns(kind string) error {
	switch kind {
	case "a guided run passes":
		c.runs = append(c.runs, calibrationRun("g1", "model-a", grade.SetupGuided, 1, c.passingMinutes))
	case "no guided run passes":
		c.runs = append(c.runs, calibrationRun("g1", "model-a", grade.SetupGuided, 0.3, c.passingMinutes))
	}
	return nil
}

func (c *calibrationState) verdict(tier string) model.CalibrationVerdict {
	return taskpack.Verdict(taskpack.VerdictInput{Tier: tier, Runs: c.runs, ReferencePasses: true})
}

func (c *calibrationState) claimedTierVerdict(tier, want string) error {
	if got := c.verdict(tier); got.Status != want {
		return fmt.Errorf("tier %s verdict %+v, want %s", tier, got, want)
	}
	return nil
}

func (c *calibrationState) tierWithPassingMinutes(tier string, minutes int) error {
	rates := map[string]float64{"easy": 0.8, "medium": 0.5, "hard": 0.9}
	c.tier = tier
	c.runs = oneShotSet(rates[tier], float64(minutes))
	return nil
}

func (c *calibrationState) verdictWithReason(status, reason string) error {
	got := c.verdict(c.tier)
	if got.Status != status || got.Reason != reason {
		return fmt.Errorf("verdict %+v, want %s %q", got, status, reason)
	}
	return nil
}

func (c *calibrationState) verdictIsOK() error {
	return c.verdictWithReasonPrefix(taskpack.VerdictOK)
}

func (c *calibrationState) verdictWithReasonPrefix(status string) error {
	if got := c.verdict(c.tier); got.Status != status {
		return fmt.Errorf("verdict %+v, want %s", got, status)
	}
	return nil
}

func (c *calibrationState) twoRunsOneModel() error {
	c.tier = "easy"
	c.runs = []model.CalibrationRun{
		calibrationRun("r1", "model-a", grade.SetupOneShot, 1, defaultPassingMinute),
		calibrationRun("r2", "model-a", grade.SetupOneShot, 1, defaultPassingMinute),
	}
	return nil
}

func (c *calibrationState) calibratedDaysAgo(days int) error {
	c.hash = "hash"
	c.calibration = &model.Calibration{ContentHash: c.hash, CalibratedAt: time.Now().UTC().AddDate(0, 0, -days), Verdict: model.CalibrationVerdict{Status: taskpack.VerdictOK}}
	return nil
}

func (c *calibrationState) statusIs(want string) error {
	if got := taskpack.CalibrationStatus(c.calibration, c.hash, time.Now().UTC(), ""); string(got) != want {
		return fmt.Errorf("status %s, want %s", got, want)
	}
	return nil
}

func (w *world) markNewModelGeneration() error {
	if err := w.calibratedTask(packtest.ExampleTaskID); err != nil {
		return err
	}
	settings, err := w.app.FindFirstRecordByFilter("settings", "id != ''")
	if err != nil {
		return err
	}
	settings.Set("model_epoch", time.Now().UTC().AddDate(0, 0, 1).Format(taskpack.ModelEpochLayout))
	return w.app.Save(settings)
}

func (w *world) everyCalibrationIs(want string) error {
	records, err := w.app.FindAllRecords("tasks")
	if err != nil {
		return err
	}
	calibrated := 0
	for _, record := range records {
		if record.GetString("calibration_status") == string(model.CalibrationMissing) {
			continue
		}
		calibrated++
		if got := record.GetString("calibration_status"); got != want {
			return fmt.Errorf("task %s calibration %s, want %s", record.GetString("task_id"), got, want)
		}
	}
	if calibrated == 0 {
		return fmt.Errorf("no calibrated task to check")
	}
	return nil
}

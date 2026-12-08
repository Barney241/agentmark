package acceptance

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/http/httptest"
	"os"
	"path/filepath"

	"github.com/cucumber/godog"

	"github.com/Barney241/agentmark/internal/apptest"
	"github.com/Barney241/agentmark/internal/config"
	"github.com/Barney241/agentmark/internal/registry/routes"
	"github.com/Barney241/agentmark/internal/taskreg"
)

type world struct {
	root            string
	packDir         string
	examplesDir     string
	dataDir         string
	env             map[string]string
	app             *apptest.App
	syncResult      taskreg.Result
	response        *httptest.ResponseRecorder
	responses       []*httptest.ResponseRecorder
	taskID          string
	lastHash        string
	packCommit      string
	treeBefore      map[string]string
	startErr        error
	compose         *composeProject
	cleanups        []func()
	traj            *transcriptWorld
	pricing         *costWorld
	loopState       *loopWorld
	site            *webWorld
	scoring         scoringState
	peers           peerState
	lookup          lookupState
	calibration     calibrationState
	grading         gradingState
	mockState       *mocksWorld
	installState    *installWorld
	judge           judgeState
	trialRunsState  *trialRunsState
	webSessionState *webSessionWorld
}

func newWorld() *world { return &world{} }

func (w *world) register(sc *godog.ScenarioContext) {
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		return ctx, w.setUp()
	})
	sc.After(func(ctx context.Context, _ *godog.Scenario, err error) (context.Context, error) {
		w.tearDown()
		return ctx, nil
	})
	w.registerLive(sc)
	w.registerDeployment(sc)
	w.registerGradingUpload(sc)
	w.registerGrading(sc)
	w.registerSandbox(sc)
	w.registerTaskRegistry(sc)
	w.registerTaskImages(sc)
	w.registerTranscripts(sc)
	w.registerCost(sc)
	w.registerPrivacy(sc)
	w.registerAdmin(sc)
	w.registerAdminTasks(sc)
	w.registerSubmission(sc)
	w.registerIdentity(sc)
	w.registerNameJoin(sc)
	w.registerSessions(sc)
	w.registerMaterials(sc)
	w.registerGuide(sc)
	w.registerMCP(sc)
	w.registerCanary(sc)
	w.registerPrivacyLoop(sc)
	w.registerWeb(sc)
	w.registerScoring(sc)
	w.registerScoringPeers(sc)
	w.registerSolutionLookup(sc)
	w.registerCalibration(sc)
	w.registerTrialRuns(sc)
	w.registerInstall(sc)
	w.registerJudge(sc)
	w.registerWebSession(sc)
}

func (w *world) setUp() error {
	root, err := os.MkdirTemp("", "agentmark-acceptance-")
	if err != nil {
		return err
	}
	w.root = root
	w.packDir = filepath.Join(root, "tasks")
	w.examplesDir = filepath.Join(root, "examples")
	w.dataDir = filepath.Join(root, "pb_data")
	w.env = map[string]string{
		"AGENTMARK_PUBLIC_URL":   "http://localhost:8090",
		"AGENTMARK_TASKS_DIR":    w.packDir,
		"AGENTMARK_EXAMPLES_DIR": w.examplesDir,
		"DOCKER_HOST":            "unix:///nonexistent/docker.sock",
		"AGENTMARK_ADMIN_SECRET": apptest.TestAdminSecret,
	}
	for _, dir := range []string{w.packDir, w.examplesDir, w.dataDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	return copyExamples(w.examplesDir)
}

func (w *world) tearDown() {
	for i := len(w.cleanups) - 1; i >= 0; i-- {
		w.cleanups[i]()
	}
	if w.app != nil {
		_ = w.app.ResetBootstrapState()
	}
	routes.ClearGuard(routes.Admin)
	setWritable(w.root, true)
	_ = os.RemoveAll(w.root)
	*w = world{}
}

func (w *world) config() (config.Config, error) {
	cfg, err := config.LoadConfig(func(key string) string { return w.env[key] })
	cfg.Version = "acceptance"
	return cfg, err
}

func (w *world) boot() error {
	if w.app != nil {
		return nil
	}
	cfg, err := w.config()
	if err != nil {
		return err
	}
	return w.readOnly(func() error {
		app, err := apptest.Boot(w.dataDir, cfg)
		w.app = app
		return err
	})
}

func (w *world) sync() error {
	if err := w.boot(); err != nil {
		return err
	}
	return w.readOnly(func() error {
		result, err := taskreg.Sync(context.Background(), w.app)
		w.syncResult = result
		return err
	})
}

func (w *world) readOnly(run func() error) error {
	setWritable(w.packDir, false)
	setWritable(w.examplesDir, false)
	defer setWritable(w.packDir, true)
	defer setWritable(w.examplesDir, true)
	return run()
}

func setWritable(root string, writable bool) {
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.Type()&fs.ModeSymlink != 0 {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		mode := info.Mode().Perm()
		if writable {
			mode |= 0o200
		} else {
			mode &^= 0o222
		}
		_ = os.Chmod(path, mode)
		return nil
	})
}

func (w *world) taskRecordJSON(taskID string) (string, error) {
	record, err := w.app.FindFirstRecordByData("tasks", "task_id", taskID)
	if err != nil {
		return "", fmt.Errorf("task %q not in registry: %w", taskID, err)
	}
	raw, err := record.MarshalJSON()
	return string(raw), err
}

var errNotSynced = errors.New("tasks were not synced")

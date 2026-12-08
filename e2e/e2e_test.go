package e2e_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Barney241/agentmark/e2e/fixture"
	"github.com/Barney241/agentmark/e2e/harness"
	"github.com/Barney241/agentmark/internal/packtest"
)

const (
	enableEnv   = "AGENTMARK_E2E"
	fixturesEnv = "AGENTMARK_E2E_FIXTURES"
	tasksEnv    = "AGENTMARK_TASKS_DIR"
	judgeEnv    = "AGENTMARK_E2E_JUDGE"
	e2eTimeout  = 30 * time.Minute
)

func envOr(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}

func fixturesDir() string {
	return envOr(fixturesEnv, filepath.Join(packtest.RepoRoot(), "e2e", "fixtures"))
}

func TestEveryFixtureIsSealedGoldenAndImpersonal(t *testing.T) {
	fixtures, err := fixture.Discover(fixturesDir())
	if err != nil {
		t.Fatal(err)
	}
	if len(fixtures) == 0 {
		t.Fatalf("no fixtures under %s", fixturesDir())
	}
	identity := fixture.CurrentIdentity()
	for _, fx := range fixtures {
		t.Run(fx.Name(), func(t *testing.T) {
			if err := fixture.VerifyManifest(fx.Dir); err != nil {
				t.Error(err)
			}
			if err := fx.CheckGolden(); err != nil {
				t.Error(err)
			}
			if err := fixture.ScanPersonal(fx.Dir, identity); err != nil {
				t.Error(err)
			}
			if !fx.HasExpected() {
				t.Errorf("%s has no %s", fx.Name(), fixture.ExpectedFile)
			}
		})
	}
}

func TestEndToEnd(t *testing.T) {
	if os.Getenv(enableEnv) != "1" {
		t.Skipf("set %s=1 to run the end-to-end suite (needs docker)", enableEnv)
	}
	ctx, cancel := context.WithTimeout(context.Background(), e2eTimeout)
	defer cancel()
	all, err := fixture.Discover(fixturesDir())
	if err != nil {
		t.Fatal(err)
	}
	fixtures := fixture.OnePerTask(all)
	cfg, cleanup, err := harness.Prepare(ctx, packtest.RepoRoot(), envOr(tasksEnv, filepath.Join(packtest.RepoRoot(), "examples", "tasks")), false)
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	mode := envOr(judgeEnv, harness.JudgeReplay)
	judge, err := harness.StartJudge(mode, cfg.TasksDir, fixtures, "")
	if err != nil {
		t.Fatal(err)
	}
	defer judge.Close()
	cfg.ServerEnv, cfg.NoJudge, cfg.Log = judge.Env, mode == harness.JudgeNone, testWriter{t}
	outcome, err := harness.Run(ctx, cfg, &harness.Replay{Fixtures: fixtures, Log: t.Logf})
	if err != nil {
		t.Fatal(err)
	}
	for _, task := range outcome.Tasks {
		t.Logf("%s: total %.2f tests %d/%d", task.TaskID, task.Expected.Total, task.Expected.Tests.Passed, task.Expected.Tests.Total)
	}
	t.Logf("report %s, board total %.2f rank %d", outcome.ReportURL, outcome.Board.Total, outcome.Board.Rank)
	if err := judge.Report(); err != nil {
		t.Fatal(err)
	}
}

type testWriter struct{ t *testing.T }

func (w testWriter) Write(p []byte) (int, error) {
	w.t.Log(string(p))
	return len(p), nil
}

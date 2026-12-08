package acceptance

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/cucumber/godog"

	"github.com/Barney241/agentmark/internal/packtest"
)

const (
	summaryFileEnv = "AGENTMARK_ACCEPTANCE_SUMMARY"
	verboseEnv     = "AGENTMARK_ACCEPTANCE_VERBOSE"
)

func TestFeatures(t *testing.T) {
	summary := newSummary()
	var output io.Writer = io.Discard
	if os.Getenv(verboseEnv) == "1" {
		output = os.Stdout
	}
	suite := godog.TestSuite{
		Name: "agentmark",
		ScenarioInitializer: func(sc *godog.ScenarioContext) {
			summary.track(sc)
			newWorld().register(sc)
		},
		Options: &godog.Options{
			Format:   "pretty",
			Output:   output,
			Paths:    []string{filepath.Join(packtest.RepoRoot(), "features")},
			Strict:   false,
			TestingT: t,
		},
	}
	status := suite.Run()
	removeCLI()
	removeReleaseFixture()
	report := summary.render()
	fmt.Print("\n" + report)
	if path := os.Getenv(summaryFileEnv); path != "" {
		if err := os.WriteFile(path, []byte(summary.markdown()), 0o644); err != nil {
			t.Errorf("write %s: %v", path, err)
		}
	}
	if status != 0 {
		t.Fatalf("acceptance suite failed (status %d)", status)
	}
}

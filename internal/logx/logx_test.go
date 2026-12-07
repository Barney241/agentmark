package logx_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/pocketbase/pocketbase/core"

	"github.com/Barney241/agentmark/internal/logx"
)

func TestStatusLinesReachTheConsole(t *testing.T) {
	app := core.NewBaseApp(core.BaseAppConfig{DataDir: t.TempDir()})
	var out bytes.Buffer
	restore := logx.SetOutput(&out)
	defer restore()
	logx.Warn(app, "grading disabled: no docker")
	if !strings.Contains(out.String(), `msg="grading disabled: no docker"`) || !strings.Contains(out.String(), "level=WARN") {
		t.Fatalf("console output = %q", out.String())
	}
}

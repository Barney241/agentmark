package taskreg_test

import (
	"context"
	"slices"
	"testing"

	"github.com/Barney241/agentmark/internal/apptest"
	"github.com/Barney241/agentmark/internal/packtest"
	"github.com/Barney241/agentmark/internal/taskreg"
	"github.com/Barney241/agentmark/taskpack"
)

func TestSyncStoresEffectiveLimitsAndRejectsLimitsAboveTheServerMaximum(t *testing.T) {
	examples := t.TempDir()
	taskDir := packtest.CopyExample(t, examples, packtest.ExampleTaskID)
	app := apptest.New(t, apptest.Config(t, map[string]string{"AGENTMARK_EXAMPLES_DIR": examples}))
	stored := func() taskpack.SandboxLimits {
		record, err := app.FindFirstRecordByData("tasks", "task_id", packtest.ExampleTaskID)
		if err != nil {
			t.Fatal(err)
		}
		var limits taskpack.SandboxLimits
		if err := record.UnmarshalJSONField(taskpack.SandboxKey, &limits); err != nil {
			t.Fatal(err)
		}
		return limits
	}
	if got := stored(); got != taskpack.DefaultSandboxLimits {
		t.Fatalf("default limits = %+v", got)
	}
	packtest.Replace(t, taskDir, "task.toml", "[[runner]]", "[sandbox]\nmemory = \"2g\"\ncpus = 2\n\n[[runner]]")
	result, err := taskreg.Sync(context.Background(), app)
	if err != nil || !slices.Contains(result.Updated, packtest.ExampleTaskID) {
		t.Fatalf("sync = %+v err=%v", result, err)
	}
	if got := stored(); got.MemoryBytes != 2<<30 || got.CPUs != 2 || got.TmpBytes != taskpack.DefaultSandboxLimits.TmpBytes {
		t.Fatalf("limits = %+v", got)
	}

	settings, err := app.FindFirstRecordByFilter("settings", "id != ''")
	if err != nil {
		t.Fatal(err)
	}
	settings.Set("sandbox_max_memory", "1g")
	if err := app.Save(settings); err != nil {
		t.Fatal(err)
	}
	result, err = taskreg.Sync(context.Background(), app)
	if err != nil || len(result.Rejected) != 1 || !slices.Equal(result.Rejected[0].Reasons, []string{taskpack.ReasonSandboxAboveMax}) {
		t.Fatalf("sync = %+v err=%v", result, err)
	}
	if !slices.Contains(result.Deactivated, packtest.ExampleTaskID) {
		t.Fatalf("over-limit task stays active: %+v", result)
	}
	settings.Set("tests_memory_budget", "plenty")
	if err := app.Save(settings); err == nil {
		t.Fatal("an unparseable memory budget was saved")
	}
}

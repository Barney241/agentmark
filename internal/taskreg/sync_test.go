package taskreg_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/Barney241/agentmark/internal/apptest"
	"github.com/Barney241/agentmark/internal/config"
	"github.com/Barney241/agentmark/internal/packtest"
	"github.com/Barney241/agentmark/internal/taskreg"
)

func TestMissingTaskSourceNeverDeactivatesTasks(t *testing.T) {
	examples := t.TempDir()
	packtest.CopyExample(t, examples, packtest.ExampleTaskID)
	cfg := apptest.Config(t, map[string]string{"AGENTMARK_EXAMPLES_DIR": examples})
	app := apptest.New(t, cfg)
	task, err := app.FindFirstRecordByData("tasks", "task_id", packtest.ExampleTaskID)
	if err != nil || !task.GetBool("active") {
		t.Fatalf("hello-api not active after boot: %v", err)
	}

	cfg.TasksDir = filepath.Join(t.TempDir(), "missing")
	cfg.ExamplesDir = filepath.Join(t.TempDir(), "missing")
	config.Put(app.Store(), cfg)
	if _, err := taskreg.Sync(context.Background(), app); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("sync with no source: err = %v", err)
	}
	task, err = app.FindFirstRecordByData("tasks", "task_id", packtest.ExampleTaskID)
	if err != nil || !task.GetBool("active") {
		t.Fatalf("hello-api was deactivated by a missing source: %v", err)
	}
}

func TestConcurrentSyncsDoNotFail(t *testing.T) {
	examples := t.TempDir()
	packtest.CopyExample(t, examples, packtest.ExampleTaskID)
	app := apptest.New(t, apptest.Config(t, map[string]string{"AGENTMARK_EXAMPLES_DIR": examples}))
	packtest.Write(t, filepath.Join(examples, packtest.ExampleTaskID), "repo/doc.go", "package helloapi\n")
	errs := make(chan error, 4)
	for range 4 {
		go func() {
			_, err := taskreg.Sync(context.Background(), app)
			errs <- err
		}()
	}
	for range 4 {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}
}

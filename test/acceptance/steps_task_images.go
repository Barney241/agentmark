package acceptance

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"

	"github.com/cucumber/godog"

	"github.com/Barney241/agentmark/internal/packtest"
	"github.com/Barney241/agentmark/internal/taskreg"
	"github.com/Barney241/agentmark/taskpack"
)

type availableImages struct{}

func (availableImages) HasPath(context.Context, string, string) (bool, error) { return true, nil }

func (availableImages) Ensure(context.Context, *taskpack.Task) (string, error) { return "", nil }

type unreachableDocker struct{}

var errDockerUnreachable = errors.New("Cannot connect to the Docker daemon at unix:///var/run/docker.sock")

func (unreachableDocker) HasPath(context.Context, string, string) (bool, error) {
	return false, errDockerUnreachable
}

func (unreachableDocker) Ensure(context.Context, *taskpack.Task) (string, error) {
	return "", errDockerUnreachable
}

func (w *world) registerTaskImages(sc *godog.ScenarioContext) {
	sc.Step(`^"([^"]*)" was synced while its image was available$`, w.syncedWithImage)
	sc.Step(`^a new task "([^"]*)" is added to the pack$`, w.newTaskInPack)
	sc.Step(`^its repo/ changes and Docker is unreachable while the images are checked during a sync$`, w.syncWithDockerDown)
	sc.Step(`^"([^"]*)" stays active on its last good content hash$`, w.keptOnLastGoodHash)
	sc.Step(`^the sync result lists it with reason "([^"]*)" and kept true$`, w.syncListsKept)
	sc.Step(`^"([^"]*)" is not added$`, w.taskNotAdded)
}

func (w *world) useImages(images taskpack.ImageInspector) {
	previous := taskreg.Images
	taskreg.Images = images
	w.cleanups = append(w.cleanups, func() { taskreg.Images = previous })
}

func (w *world) syncedWithImage(taskID string) error {
	if err := w.withT(func(t *testingT) { packtest.CopyExample(t, w.packDir, taskID) }); err != nil {
		return err
	}
	w.taskID = taskID
	w.useImages(availableImages{})
	if err := w.sync(); err != nil {
		return err
	}
	record, err := w.app.FindFirstRecordByData("tasks", "task_id", taskID)
	if err != nil || !record.GetBool("active") {
		return fmt.Errorf("%s not active after a healthy sync: %v", taskID, err)
	}
	w.lastHash = record.GetString("content_hash")
	return nil
}

func (w *world) newTaskInPack(taskID string) error {
	return w.withT(func(t *testingT) { packtest.CopyExample(t, w.packDir, taskID) })
}

func (w *world) syncWithDockerDown() error {
	if err := w.withT(func(t *testingT) {
		packtest.Write(t, filepath.Join(w.packDir, w.taskID), "repo/extra.go", "package helloapi\n")
	}); err != nil {
		return err
	}
	w.useImages(unreachableDocker{})
	return w.sync()
}

func (w *world) keptOnLastGoodHash(taskID string) error {
	record, err := w.app.FindFirstRecordByData("tasks", "task_id", taskID)
	if err != nil {
		return err
	}
	if !record.GetBool("active") || record.GetString("content_hash") != w.lastHash {
		return fmt.Errorf("%s active=%v hash=%s, want active on %s", taskID, record.GetBool("active"), record.GetString("content_hash"), w.lastHash)
	}
	if slices.Contains(w.syncResult.Deactivated, taskID) {
		return fmt.Errorf("%s listed as deactivated: %+v", taskID, w.syncResult)
	}
	return nil
}

func (w *world) syncListsKept(reason string) error {
	for _, rejection := range w.syncResult.Rejected {
		if rejection.TaskID == w.taskID && rejection.Kept && slices.Contains(rejection.Reasons, reason) {
			return nil
		}
	}
	return fmt.Errorf("rejections = %+v", w.syncResult.Rejected)
}

func (w *world) taskNotAdded(taskID string) error {
	if record, err := w.app.FindFirstRecordByData("tasks", "task_id", taskID); err == nil {
		return fmt.Errorf("%s was added with active=%v", taskID, record.GetBool("active"))
	}
	for _, rejection := range w.syncResult.Rejected {
		if rejection.TaskID == taskID && !rejection.Kept {
			return nil
		}
	}
	return fmt.Errorf("%s not rejected: %+v", taskID, w.syncResult.Rejected)
}

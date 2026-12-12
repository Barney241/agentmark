package main

import (
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"

	"github.com/Barney241/agentmark/tasks/internal/registry"
)

func rescoreAll(opts options, tasks []registry.Task) error {
	var failures []error
	for _, task := range tasks {
		if err := rescoreTask(opts, task); err != nil {
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}

func rescoreTask(opts options, task registry.Task) error {
	calibrationLock.Lock()
	defer calibrationLock.Unlock()
	record, err := task.LoadCalibration()
	if err != nil || len(record.Runs) == 0 {
		return err
	}
	for index, run := range record.Runs {
		root := filepath.Join(opts.workRoot, task.ID, run.ID)
		scoringDir := filepath.Join(root, "scoring")
		if _, err := os.Stat(filepath.Join(root, "repo")); err != nil {
			log.Printf("%s %s: workspace gone, keeping the recorded score", task.ID, run.ID)
			continue
		}
		if err := os.RemoveAll(scoringDir); err != nil {
			return err
		}
		score, err := scoreWorkspace(task, filepath.Join(root, "repo"), scoringDir)
		if err != nil {
			return err
		}
		record.Runs[index].Hidden = score
		record.Runs[index].PassRate = registry.Round2(score.Rate())
		record.Runs[index].AllPassed = score.Total > 0 && score.Passed == score.Total
		log.Printf("%s %s: hidden %d/%d (was %d/%d)", task.ID, run.ID, score.Passed, score.Total, run.Hidden.Passed, run.Hidden.Total)
	}
	return saveCalibration(task, record)
}

func summarizeAll(tasks []registry.Task) error {
	calibrationLock.Lock()
	defer calibrationLock.Unlock()
	var failures []error
	for _, task := range tasks {
		record, err := task.LoadCalibration()
		if err == nil && len(record.Runs) > 0 {
			err = saveCalibration(task, record)
		}
		if err != nil {
			failures = append(failures, fmt.Errorf("%s: %w", task.ID, err))
		}
	}
	return errors.Join(failures...)
}

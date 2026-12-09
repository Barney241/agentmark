package migrations

import (
	"slices"

	"github.com/pocketbase/pocketbase/core"
	m "github.com/pocketbase/pocketbase/migrations"
)

const (
	runsCollectionName = "runs"
	jobsCollectionName = "jobs"
	setupSummaryField  = "setup_summary"
	setupSummaryJob    = "setup_summary"
)

func init() {
	m.Register(addSetupSummary, removeSetupSummary)
}

func addSetupSummary(app core.App) error {
	runs, err := app.FindCollectionByNameOrId(runsCollectionName)
	if err != nil {
		return err
	}
	if runs.Fields.GetByName(setupSummaryField) == nil {
		runs.Fields.Add(jsonField(setupSummaryField))
	}
	if err := app.Save(runs); err != nil {
		return err
	}
	jobs, err := app.FindCollectionByNameOrId(jobsCollectionName)
	if err != nil {
		return err
	}
	if kind, ok := jobs.Fields.GetByName("kind").(*core.SelectField); ok && !slices.Contains(kind.Values, setupSummaryJob) {
		kind.Values = append(kind.Values, setupSummaryJob)
	}
	return app.Save(jobs)
}

func removeSetupSummary(app core.App) error {
	if jobs, err := app.FindCollectionByNameOrId(jobsCollectionName); err == nil {
		if kind, ok := jobs.Fields.GetByName("kind").(*core.SelectField); ok {
			kind.Values = slices.DeleteFunc(kind.Values, func(value string) bool { return value == setupSummaryJob })
		}
		if err := app.Save(jobs); err != nil {
			return err
		}
	}
	runs, err := app.FindCollectionByNameOrId(runsCollectionName)
	if err != nil {
		return nil
	}
	runs.Fields.RemoveByName(setupSummaryField)
	return app.Save(runs)
}

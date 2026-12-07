package migrations

import (
	"github.com/pocketbase/pocketbase/core"
	m "github.com/pocketbase/pocketbase/migrations"
)

const (
	defaultSandboxMaxTmp      = "3g"
	defaultSandboxMaxMemory   = "4g"
	defaultSandboxMaxCPUs     = 4
	defaultSandboxMaxTimeoutS = 600
	defaultTestsMemoryBudget  = "8g"
)

func init() {
	m.Register(addSandboxLimits, func(app core.App) error { return nil })
}

func addSandboxLimits(app core.App) error {
	if err := addMissingFields(app, "tasks", jsonField("sandbox")); err != nil {
		return err
	}
	if err := addMissingFields(app, "settings",
		text("sandbox_max_tmp"), text("sandbox_max_memory"), number("sandbox_max_cpus"),
		integer("sandbox_max_timeout_s"), text("tests_memory_budget"),
	); err != nil {
		return err
	}
	rows, err := app.FindAllRecords("settings")
	if err != nil {
		return err
	}
	for _, row := range rows {
		seedEmpty(row, "sandbox_max_tmp", defaultSandboxMaxTmp)
		seedEmpty(row, "sandbox_max_memory", defaultSandboxMaxMemory)
		seedEmpty(row, "sandbox_max_cpus", defaultSandboxMaxCPUs)
		seedEmpty(row, "sandbox_max_timeout_s", defaultSandboxMaxTimeoutS)
		seedEmpty(row, "tests_memory_budget", defaultTestsMemoryBudget)
		if err := app.Save(row); err != nil {
			return err
		}
	}
	return nil
}

func addMissingFields(app core.App, collectionName string, fields ...core.Field) error {
	collection, err := app.FindCollectionByNameOrId(collectionName)
	if err != nil {
		return err
	}
	for _, field := range fields {
		if collection.Fields.GetByName(field.GetName()) == nil {
			collection.Fields.Add(field)
		}
	}
	return app.Save(collection)
}

func seedEmpty(row *core.Record, field string, value any) {
	if row.GetString(field) == "" || row.GetString(field) == "0" {
		row.Set(field, value)
	}
}

package taskreg

import (
	validation "github.com/pocketbase/ozzo-validation/v4"
	"github.com/pocketbase/pocketbase/core"

	"github.com/Barney241/agentmark/taskpack"
)

var sandboxSizeSettings = []string{"sandbox_max_tmp", "sandbox_max_memory", "tests_memory_budget"}

func SandboxMaximums(app core.App) taskpack.SandboxLimits {
	settings, err := app.FindFirstRecordByFilter("settings", "id != ''")
	if err != nil {
		return taskpack.DefaultSandboxMaximums
	}
	maximums := taskpack.SandboxLimits{
		CPUs:     settings.GetFloat("sandbox_max_cpus"),
		TimeoutS: settings.GetInt("sandbox_max_timeout_s"),
	}
	maximums.TmpBytes, _ = taskpack.ParseSize(settings.GetString("sandbox_max_tmp"))
	maximums.MemoryBytes, _ = taskpack.ParseSize(settings.GetString("sandbox_max_memory"))
	return maximums.OrDefaults(taskpack.DefaultSandboxMaximums)
}

func bindSandboxSettings(app core.App) {
	app.OnRecordValidate("settings").BindFunc(func(e *core.RecordEvent) error {
		problems := validation.Errors{}
		for _, field := range sandboxSizeSettings {
			if value := e.Record.GetString(field); value != "" {
				if _, err := taskpack.ParseSize(value); err != nil {
					problems[field] = validation.NewError("validation_invalid_size", err.Error())
				}
			}
		}
		if len(problems) > 0 {
			return problems
		}
		return e.Next()
	})
}

func limitsChanged(record *core.Record, task *taskpack.Task) bool {
	var stored taskpack.SandboxLimits
	_ = record.UnmarshalJSONField(taskpack.SandboxKey, &stored)
	return stored != task.Limits
}

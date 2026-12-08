package judge

import (
	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/hook"

	"github.com/Barney241/agentmark/internal/grade"
	"github.com/Barney241/agentmark/internal/logx"
	"github.com/Barney241/agentmark/internal/model"
	"github.com/Barney241/agentmark/internal/registry/boot"
)

const (
	retentionBootOrder        = BootOrder + 1
	unconfirmedReason         = "not confirmed by injection_confirm"
	purgedUnconfirmedFinding  = "Possible grader-directed text was not confirmed as a judge injection; the quoted text was removed at retention."
	purgedScreenedFinding     = "The judge suspected grader-directed text that was screened out; the details were removed at retention."
	judgeQuotesScrubHandlerID = "agentmark.judge.scrub_quotes"
)

func init() {
	boot.Register(boot.Hook{Name: "judge.retention", Order: retentionBootOrder, Run: bindRetention})
}

func bindRetention(app core.App) error {
	app.OnRecordAfterUpdateSuccess("results").Bind(&hook.Handler[*core.RecordEvent]{Id: judgeQuotesScrubHandlerID, Func: func(e *core.RecordEvent) error {
		err := e.Next()
		if judgeCleared(e.Record) {
			if scrubErr := ScrubJudgeQuotes(e.App, e.Record.GetString("assignment_task")); scrubErr != nil {
				logx.Warn(e.App, "judge quotes not scrubbed", "assignment_task", e.Record.GetString("assignment_task"), "error", scrubErr.Error())
			}
		}
		return err
	}})
	return nil
}

func judgeCleared(result *core.Record) bool {
	return hasJudge(result.Original().GetString("judge")) && !hasJudge(result.GetString("judge"))
}

func hasJudge(raw string) bool { return raw != "" && raw != "null" }

func ScrubJudgeQuotes(app core.App, atID string) error {
	return app.RunInTransaction(func(tx core.App) error {
		flag, err := grade.FindFlag(tx, atID, model.FlagInjection)
		if err != nil {
			return err
		}
		if flag != nil {
			flag.Set("evidence", []string{})
			if flag.GetString("actor") == JudgeActor && model.FlagStatus(flag.GetString("status")) == model.FlagDismissed {
				flag.Set("reason", unconfirmedReason)
			}
			if err := tx.Save(flag); err != nil {
				return err
			}
		}
		return scrubFindings(tx, atID)
	})
}

func scrubFindings(app core.App, atID string) error {
	messages := map[string]string{FindingInjectionUnconfirmed: purgedUnconfirmedFinding, FindingInjectionScreened: purgedScreenedFinding}
	findings, err := app.FindRecordsByFilter("findings", "assignment_task = {:at} && source = {:source}", "", 0, 0,
		dbx.Params{"at": atID, "source": string(model.FindingJudge)})
	if err != nil {
		return err
	}
	for _, finding := range findings {
		message, scrub := messages[finding.GetString("kind")]
		if !scrub || finding.GetString("message") == message {
			continue
		}
		finding.Set("message", message)
		if err := app.Save(finding); err != nil {
			return err
		}
	}
	return nil
}

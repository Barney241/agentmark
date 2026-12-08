package judge

import (
	"context"
	"fmt"

	"github.com/pocketbase/pocketbase/core"

	"github.com/Barney241/agentmark/internal/model"
	"github.com/Barney241/agentmark/internal/registry/flagprov"
	"github.com/Barney241/agentmark/internal/score"
)

func init() {
	flagprov.Register(flagprov.Provider{Kind: model.FlagInjection, Dismissed: injectionDismissed})
}

func injectionDismissed(_ context.Context, app core.App, flag *core.Record) error {
	atID := flag.GetString("assignment_task")
	if _, err := score.ScoreAssignment(app, atID); err != nil {
		return fmt.Errorf("re-score after dismissing injection flag: %w", err)
	}
	if err := score.ProjectAssignment(app, atID); err != nil {
		return fmt.Errorf("re-project after dismissing injection flag: %w", err)
	}
	return nil
}

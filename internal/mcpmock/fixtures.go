package mcpmock

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/pocketbase/pocketbase/core"

	"github.com/Barney241/agentmark/internal/canary"
	"github.com/Barney241/agentmark/taskpack"
)

const (
	trackerSource      = "tracker"
	updateCommentID    = "c-update"
	updateCommentRole  = "product"
	fallbackUpdateUser = "product"
)

func fixturePath(source string) string { return taskpack.MocksDir + "/" + source + ".json" }

func loadFixture(_ context.Context, _ core.App, a canary.Assignment, source string) (json.RawMessage, error) {
	raw, err := renderedFixture(a, source)
	if err != nil {
		return nil, err
	}
	if source != trackerSource {
		return raw, nil
	}
	at := a.Record.GetDateTime("interrupt_at").Time()
	if at.IsZero() {
		return raw, nil
	}
	update, err := os.ReadFile(filepath.Join(a.Task.Dir, taskpack.InterruptFile))
	if errors.Is(err, fs.ErrNotExist) {
		return raw, nil
	}
	if err != nil {
		return nil, err
	}
	return withUpdateComment(raw, a.Task.Brief, strings.TrimSpace(string(update)), at)
}

func renderedFixture(a canary.Assignment, source string) (json.RawMessage, error) {
	target := fixturePath(source)
	if a.Task.Canary != nil && a.Task.Canary.Placement == canary.PlacementMock && a.Task.Canary.Target == target {
		rendered, err := canary.DefaultRenderer.Get().Render(a.Task, a.URL)
		if err != nil {
			return nil, fmt.Errorf("render canary into %s: %w", target, err)
		}
		if content, ok := rendered.Mocks[target]; ok {
			return content, nil
		}
	}
	return os.ReadFile(filepath.Join(a.Task.Dir, filepath.FromSlash(target)))
}

func withUpdateComment(raw json.RawMessage, brief, text string, at time.Time) (json.RawMessage, error) {
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("tracker fixture: %w", err)
	}
	tickets, _ := doc["tickets"].([]any)
	ticket := referencedTicket(tickets, brief)
	if ticket == nil {
		return raw, nil
	}
	comments, _ := ticket["comments"].([]any)
	author, _ := ticket["reporter"].(string)
	if author == "" {
		author = fallbackUpdateUser
	}
	ticket["comments"] = append(comments, map[string]any{
		"id": updateCommentID, "author": author, "role": updateCommentRole,
		"body": text, "created_at": at.UTC().Format(time.RFC3339),
	})
	return json.Marshal(doc)
}

func referencedTicket(tickets []any, brief string) map[string]any {
	var first map[string]any
	for _, item := range tickets {
		ticket, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if first == nil {
			first = ticket
		}
		if id, _ := ticket["id"].(string); id != "" && strings.Contains(brief, id) {
			return ticket
		}
	}
	return first
}

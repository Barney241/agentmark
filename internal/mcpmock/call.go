package mcpmock

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"

	"github.com/pocketbase/pocketbase/core"

	"github.com/Barney241/agentmark/internal/api"
)

type callParams struct {
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"`
}

type textContent struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type callResult struct {
	Content []textContent `json:"content"`
	IsError bool          `json:"isError"`
}

func (s session) callTool(ctx context.Context, params json.RawMessage) (any, error) {
	var in callParams
	if err := json.Unmarshal(params, &in); err != nil || in.Name == "" {
		return nil, &rpcError{Code: codeInvalidParams, Message: "tools/call needs a tool name"}
	}
	t, ok := lookupTool(in.Name, s.assignment.Task.MockSources)
	if !ok {
		return nil, &rpcError{Code: codeInvalidParams, Message: "unknown tool: " + in.Name}
	}
	args := arguments{}
	if len(in.Arguments) > 0 && string(in.Arguments) != "null" {
		if err := json.Unmarshal(in.Arguments, &args); err != nil {
			return nil, &rpcError{Code: codeInvalidParams, Message: "arguments must be an object"}
		}
	}
	source, err := t.sourceFor(args)
	if err != nil {
		return nil, &rpcError{Code: codeInvalidParams, Message: err.Error()}
	}
	t.Source = source
	fixture, err := loadFixture(ctx, s.app, s.assignment, source)
	if err != nil {
		return nil, err
	}
	output, toolErr := t.Handle(ctx, fixture, args)
	result := toolResult(output, toolErr)
	if err := s.logCall(t, args, !result.IsError); err != nil {
		return nil, err
	}
	return result, nil
}

func toolResult(output any, toolErr error) callResult {
	if toolErr != nil {
		return callResult{Content: []textContent{{Type: "text", Text: toolErr.Error()}}, IsError: true}
	}
	encoded, err := json.MarshalIndent(output, "", "  ")
	if err != nil {
		return callResult{Content: []textContent{{Type: "text", Text: "could not encode the result"}}, IsError: true}
	}
	return callResult{Content: []textContent{{Type: "text", Text: string(encoded)}}}
}

func (s session) logCall(t tool, args arguments, ok bool) error {
	collection, err := s.app.FindCollectionByNameOrId("mcp_calls")
	if err != nil {
		return err
	}
	at := api.Clock().UTC()
	record := core.NewRecord(collection)
	record.Set("assignment_task", s.assignment.Record.Id)
	record.Set("source", t.Source)
	record.Set("tool", t.Name)
	record.Set("args_digest", argsDigest(args))
	record.Set("at", at)
	record.Set("after_deadline", at.After(s.assignment.Run.GetDateTime("deadline").Time()))
	record.Set("ok", ok)
	return s.app.Save(record)
}

func argsDigest(args arguments) string {
	canonical, _ := json.Marshal(args)
	sum := sha256.Sum256(canonical)
	return hex.EncodeToString(sum[:])
}

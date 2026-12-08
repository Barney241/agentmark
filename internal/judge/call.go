package judge

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/anthropics/anthropic-sdk-go"

	"github.com/Barney241/agentmark/internal/model"
)

const MaxSchemaRetries = 3

var ErrInvalidOutput = errors.New("judge output failed the schema")

type callSpec[T any] struct {
	kind       Kind
	properties object
	required   []string
	validate   func(*T) []string
	refs       func(*T) refSlots
}

type Prompt struct {
	Model       string
	Temperature *float64
	MaxTokens   int64
	System      []anthropic.TextBlockParam
	User        []anthropic.ContentBlockParamUnion
}

type callOutcome struct {
	meta    model.JudgeCallMeta
	dropped int
}

func toolFor(properties object, required []string) anthropic.ToolUnionParam {
	return anthropic.ToolUnionParam{OfTool: &anthropic.ToolParam{
		Name:        ToolName,
		Description: anthropic.String("Record the verdict. This is the only way to answer."),
		InputSchema: anthropic.ToolInputSchemaParam{
			Properties:  properties,
			Required:    required,
			ExtraFields: map[string]any{"additionalProperties": false},
		},
	}}
}

func (p Prompt) params(tool anthropic.ToolUnionParam, messages []anthropic.MessageParam) anthropic.MessageNewParams {
	params := anthropic.MessageNewParams{
		Model:      anthropic.Model(p.Model),
		MaxTokens:  p.MaxTokens,
		System:     p.System,
		Tools:      []anthropic.ToolUnionParam{tool},
		ToolChoice: anthropic.ToolChoiceUnionParam{OfAuto: &anthropic.ToolChoiceAutoParam{DisableParallelToolUse: anthropic.Bool(true)}},
		Messages:   messages,
	}
	if p.Temperature != nil {
		params.Temperature = anthropic.Float(*p.Temperature)
	}
	return params
}

func runCall[T any](ctx context.Context, transport Transport, prompt Prompt, spec callSpec[T], index RefIndex) (*T, callOutcome, error) {
	outcome := callOutcome{meta: model.JudgeCallMeta{Kind: string(spec.kind), Model: prompt.Model}}
	tool := toolFor(spec.properties, spec.required)
	messages := []anthropic.MessageParam{anthropic.NewUserMessage(prompt.User...)}
	schemaFailures := 0
	refsRetried := false
	for {
		outcome.meta.Attempts++
		message, err := transport.Send(ctx, prompt.params(tool, messages))
		if err != nil {
			return nil, outcome, err
		}
		addUsage(&outcome.meta, message.Usage)
		if message.StopReason == anthropic.StopReasonMaxTokens {
			return nil, outcome, fmt.Errorf("%w: %s call hit max_tokens %d", ErrInvalidOutput, spec.kind, prompt.MaxTokens)
		}
		block := toolUse(message)
		verdict := new(T)
		problems := decodeVerdict(block, verdict, spec.properties, spec.required, spec.validate)
		if len(problems) == 0 {
			slots := spec.refs(verdict)
			if bad := slots.invalid(index); len(bad) > 0 && !refsRetried {
				refsRetried = true
				messages = append(messages, feedback(message, block, invalidRefsMessage(bad))...)
				continue
			}
			outcome.dropped = slots.drop(index)
			return verdict, outcome, nil
		}
		if schemaFailures >= MaxSchemaRetries {
			return nil, outcome, fmt.Errorf("%w: %s call after %d retries: %s", ErrInvalidOutput, spec.kind, MaxSchemaRetries, strings.Join(problems, "; "))
		}
		schemaFailures++
		messages = append(messages, feedback(message, block, "The verdict is invalid: "+strings.Join(problems, "; ")+". Call "+ToolName+" again with a corrected verdict.")...)
	}
}

func addUsage(meta *model.JudgeCallMeta, usage anthropic.Usage) {
	meta.InputTokens += usage.InputTokens
	meta.CacheReadTokens += usage.CacheReadInputTokens
	meta.CacheWriteTokens += usage.CacheCreationInputTokens
	meta.OutputTokens += usage.OutputTokens
}

func toolUse(message *anthropic.Message) *anthropic.ContentBlockUnion {
	for i := range message.Content {
		if message.Content[i].Type == "tool_use" && message.Content[i].Name == ToolName {
			return &message.Content[i]
		}
	}
	return nil
}

func decodeVerdict[T any](block *anthropic.ContentBlockUnion, verdict *T, properties object, required []string, validate func(*T) []string) []string {
	if block == nil {
		return []string{"no " + ToolName + " call in the response"}
	}
	if missing := missingFields("", block.Input, properties, required); len(missing) > 0 {
		return []string{"missing required fields: " + strings.Join(missing, ", ")}
	}
	decoder := json.NewDecoder(bytes.NewReader(block.Input))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(verdict); err != nil {
		return []string{"input does not match the schema: " + err.Error()}
	}
	return validate(verdict)
}

func feedback(message *anthropic.Message, block *anthropic.ContentBlockUnion, text string) []anthropic.MessageParam {
	reply := anthropic.NewUserMessage(anthropic.NewTextBlock(text))
	if block != nil {
		reply = anthropic.NewUserMessage(anthropic.NewToolResultBlock(block.ID, text, true))
	}
	if len(message.Content) == 0 {
		return []anthropic.MessageParam{anthropic.NewAssistantMessage(anthropic.NewTextBlock("(no verdict recorded)")), reply}
	}
	return []anthropic.MessageParam{message.ToParam(), reply}
}

func missingFields(path string, raw json.RawMessage, properties object, required []string) []string {
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil {
		return nil
	}
	var missing []string
	for _, key := range required {
		value, ok := fields[key]
		if !ok || string(value) == "null" {
			missing = append(missing, path+key)
		}
	}
	for key, value := range fields {
		schema, _ := properties[key].(object)
		missing = append(missing, missingNested(path+key, value, schema)...)
	}
	return missing
}

func missingNested(path string, raw json.RawMessage, schema object) []string {
	switch schema["type"] {
	case "object":
		properties, _ := schema["properties"].(object)
		required, _ := schema["required"].([]string)
		return missingFields(path+".", raw, properties, required)
	case "array":
		items, _ := schema["items"].(object)
		var elements []json.RawMessage
		if items == nil || json.Unmarshal(raw, &elements) != nil {
			return nil
		}
		var missing []string
		for i, element := range elements {
			missing = append(missing, missingNested(fmt.Sprintf("%s[%d]", path, i), element, items)...)
		}
		return missing
	}
	return nil
}

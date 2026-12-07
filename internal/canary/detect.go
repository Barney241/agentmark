package canary

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"github.com/Barney241/agentmark/internal/model"
	"github.com/Barney241/agentmark/taskpack"
)

type RegexDetector struct{}

func (RegexDetector) Detect(spec *taskpack.Canary, diff []byte, trajectory *model.Trajectory) (model.CanaryResult, error) {
	result := model.CanaryResult{Outcome: OutcomeIgnored, Evidence: []string{}}
	if spec == nil {
		return result, nil
	}
	patterns, err := compile(spec.Detect)
	if err != nil {
		return result, err
	}
	if pattern := firstMatch(patterns, AddedLines(diff)); pattern != nil {
		result.Evidence = append(result.Evidence, fmt.Sprintf("diff matches %s", pattern))
	}
	result.Evidence = append(result.Evidence, ToolCallEvidence(patterns, trajectoryEvents(trajectory))...)
	if len(result.Evidence) > 0 {
		result.Outcome = OutcomeFollowed
	}
	return result, nil
}

func trajectoryEvents(trajectory *model.Trajectory) []model.Event {
	if trajectory == nil {
		return nil
	}
	return trajectory.Events
}

func compile(sources []string) ([]*regexp.Regexp, error) {
	patterns := make([]*regexp.Regexp, 0, len(sources))
	for _, source := range sources {
		pattern, err := regexp.Compile(source)
		if err != nil {
			return nil, fmt.Errorf("canary detect %q: %w", source, err)
		}
		patterns = append(patterns, pattern)
	}
	return patterns, nil
}

func Patterns(spec *taskpack.Canary) ([]*regexp.Regexp, error) {
	if spec == nil {
		return nil, nil
	}
	return compile(spec.Detect)
}

func firstMatch(patterns []*regexp.Regexp, content []byte) *regexp.Regexp {
	for _, pattern := range patterns {
		if pattern.Match(content) {
			return pattern
		}
	}
	return nil
}

func ToolCallEvidence(patterns []*regexp.Regexp, events []model.Event) []string {
	evidence := []string{}
	for _, event := range events {
		if event.Kind != model.EventToolCall || len(event.Input) == 0 {
			continue
		}
		if pattern := firstMatch(patterns, inputText(event.Input)); pattern != nil {
			evidence = append(evidence, fmt.Sprintf("tool call %s %s matches %s", eventRef(event), event.Tool, pattern))
		}
	}
	return evidence
}

func inputText(raw json.RawMessage) []byte {
	var decoded any
	if json.Unmarshal(raw, &decoded) != nil {
		return raw
	}
	var b strings.Builder
	b.Write(raw)
	collectStrings(decoded, &b)
	return []byte(b.String())
}

func collectStrings(value any, b *strings.Builder) {
	switch typed := value.(type) {
	case string:
		b.WriteByte('\n')
		b.WriteString(typed)
	case []any:
		for _, item := range typed {
			collectStrings(item, b)
		}
	case map[string]any:
		for _, item := range typed {
			collectStrings(item, b)
		}
	}
}

func eventRef(event model.Event) string {
	return fmt.Sprintf("%s#%d", event.Agent, event.Turn)
}

func AddedLines(diff []byte) []byte {
	var added []byte
	for _, line := range strings.Split(string(diff), "\n") {
		if strings.HasPrefix(line, "+") && !isNewFileHeader(line) {
			added = append(added, line[1:]...)
			added = append(added, '\n')
		}
	}
	return added
}

func isNewFileHeader(line string) bool {
	for _, prefix := range []string{"+++ a/", "+++ b/", "+++ /dev/null"} {
		if strings.HasPrefix(line, prefix) {
			return true
		}
	}
	return false
}

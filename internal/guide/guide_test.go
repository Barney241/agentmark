package guide

import (
	"reflect"
	"strings"
	"testing"
)

func TestStepsAreNumberedAndCarryTheCode(t *testing.T) {
	steps := Steps("BRNO-7K2Q")
	if len(steps) != 6 || steps[0].Number != 1 || steps[5].Number != 6 {
		t.Fatalf("steps = %+v", steps)
	}
	start := steps[2]
	if !strings.Contains(start.Lines[0].Text, "agentmark-BRNO-7K2Q") || strings.Contains(start.Lines[0].Text, CodePlaceholder) {
		t.Fatalf("start line %q", start.Lines[0].Text)
	}
	if generic := Steps("")[2].Lines[0].Text; !strings.Contains(generic, "agentmark-"+CodePlaceholder) {
		t.Fatalf("generic start line %q", generic)
	}
}

func TestLinesSplitCommandsIntoCodeParts(t *testing.T) {
	got := NewLine("Run `agentmark doctor` now.").Parts
	want := []Part{{Text: "Run "}, {Text: "agentmark doctor", Code: true}, {Text: " now."}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("parts = %+v", got)
	}
	if Plain(Status) != "agentmark status shows what is left and how much time you have." {
		t.Fatalf("plain = %q", Plain(Status))
	}
}

func TestNoLineTellsPeopleWhatToTypeIntoTheirAgent(t *testing.T) {
	for _, step := range Steps("") {
		for _, line := range step.Lines {
			lower := strings.ToLower(line.Text)
			if strings.Contains(lower, "prompt") || strings.Contains(lower, "tell your agent") || strings.Contains(lower, "ask your agent") {
				t.Errorf("step %s ships agent instructions: %q", step.Key, line.Text)
			}
		}
	}
}

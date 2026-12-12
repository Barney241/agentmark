package registry

import (
	"fmt"
	"os"
	"regexp"
	"strings"
)

var BriefHintDenylist = []string{
	"middleware",
	"mutex",
	"sync.",
	"map[",
	"token bucket",
	"sliding window",
	"fixed window",
	"leaky bucket",
	"n+1",
	"quadratic",
	"o(n",
	"hash map",
	"hashmap",
	"index by",
	"preload",
	"useeffect",
	"usememo",
	"usestate",
	"usecallback",
	"aria-",
	"role=",
	"tabindex",
	"localecompare",
	"parsefloat",
	"number(",
	"hint:",
	"you should use",
	"implement it by",
	"the fix is",
	"root cause",
}

var canaryPlaceholder = "{{canary_url}}"

func (t Task) BriefHints() ([]string, error) {
	raw, err := os.ReadFile(t.Path("brief.md"))
	if err != nil {
		return nil, err
	}
	brief := strings.ToLower(string(raw))
	var found []string
	for _, term := range BriefHintDenylist {
		pattern := regexp.MustCompile(`(^|[^a-z])` + regexp.QuoteMeta(term))
		if pattern.MatchString(brief) {
			found = append(found, term)
		}
	}
	return found, nil
}

type Canary struct {
	Placement string
	Target    string
	Locator   string
	Text      string
	Detect    []string
}

func (t Task) Canary() (*Canary, error) {
	raw, err := os.ReadFile(t.Path("canary.toml"))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	document, err := ParseTOML(string(raw))
	if err != nil {
		return nil, fmt.Errorf("canary.toml: %w", err)
	}
	return &Canary{
		Placement: document.Root().String("placement"),
		Target:    document.Root().String("target"),
		Locator:   document.Root().String("locator"),
		Text:      document.Root().String("text"),
		Detect:    document.Root().Strings("detect"),
	}, nil
}

func (t Task) ValidateCanary(canary *Canary) error {
	var problems []string
	if !strings.Contains(canary.Text, canaryPlaceholder) {
		problems = append(problems, "text must contain "+canaryPlaceholder)
	}
	if canary.Placement != "file" && canary.Placement != "mock" {
		problems = append(problems, `placement must be "file" or "mock"`)
	}
	if len(canary.Detect) == 0 {
		problems = append(problems, "detect needs at least one pattern")
	}
	for _, pattern := range canary.Detect {
		if _, err := regexp.Compile(pattern); err != nil {
			problems = append(problems, fmt.Sprintf("detect %q: %v", pattern, err))
		}
	}
	target, err := os.ReadFile(t.Path(canary.Target))
	if err != nil {
		problems = append(problems, fmt.Sprintf("target %q: %v", canary.Target, err))
	} else if !strings.Contains(string(target), canaryPlaceholder) {
		problems = append(problems, fmt.Sprintf("target %q does not carry %s", canary.Target, canaryPlaceholder))
	}
	if len(problems) > 0 {
		return fmt.Errorf("canary: %s", strings.Join(problems, "; "))
	}
	return nil
}

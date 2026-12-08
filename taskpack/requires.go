package taskpack

import (
	"os"
	"reflect"
	"regexp"
	"strings"

	"github.com/BurntSushi/toml"
)

const (
	RequiresKey               = "requires"
	ReasonRequiresNotTopLevel = "requires must be a top-level key"
)

var requiresLine = regexp.MustCompile(`^\s*requires\s*=`)

func WithoutRequiresKey(definition []byte) []byte {
	var kept strings.Builder
	inTable := false
	depth := 0
	for _, line := range strings.SplitAfter(string(definition), "\n") {
		if depth > 0 {
			depth += bracketBalance(line)
			continue
		}
		if strings.HasPrefix(strings.TrimSpace(line), "[") {
			inTable = true
		}
		if !inTable && requiresLine.MatchString(line) {
			value := line[strings.Index(line, "=")+1:]
			depth = bracketBalance(value)
			continue
		}
		kept.WriteString(line)
	}
	return []byte(kept.String())
}

func bracketBalance(line string) int {
	balance := 0
	var quote rune
	for _, r := range line {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			}
		case r == '"' || r == '\'':
			quote = r
		case r == '#':
			return balance
		case r == '[':
			balance++
		case r == ']':
			balance--
		}
	}
	return balance
}

func hashedDefinition(definition []byte) []byte {
	return WithoutRequiresKey(WithoutSandboxTable(definition))
}

func (t *Task) checkRequiresIsStrippable() {
	raw, err := os.ReadFile(t.path(DefinitionFile))
	if err != nil {
		return
	}
	var whole, stripped map[string]any
	if _, err := toml.Decode(string(raw), &whole); err != nil {
		return
	}
	if _, err := toml.Decode(string(WithoutRequiresKey(raw)), &stripped); err != nil {
		t.addProblem(ReasonRequiresNotTopLevel, err.Error())
		return
	}
	delete(whole, RequiresKey)
	if !reflect.DeepEqual(whole, stripped) {
		t.addProblem(ReasonRequiresNotTopLevel, "remove the requires line and the rest of task.toml must be unchanged")
	}
}

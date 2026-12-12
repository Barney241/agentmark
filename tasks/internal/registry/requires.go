package registry

import (
	"regexp"
	"strings"
)

var requiresLine = regexp.MustCompile(`^\s*requires\s*=`)

func withoutRequiresKey(definition []byte) []byte {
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

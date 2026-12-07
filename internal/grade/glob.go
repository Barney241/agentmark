package grade

import (
	"regexp"
	"strings"
	"sync"
)

var globCache sync.Map

func MatchGlob(pattern, path string) bool {
	compiled, ok := globCache.Load(pattern)
	if !ok {
		compiled, _ = globCache.LoadOrStore(pattern, globRegexp(pattern))
	}
	return compiled.(*regexp.Regexp).MatchString(path)
}

func MatchAny(patterns []string, path string) bool {
	for _, pattern := range patterns {
		if MatchGlob(pattern, path) {
			return true
		}
	}
	return false
}

func globRegexp(pattern string) *regexp.Regexp {
	pattern = strings.TrimPrefix(pattern, "./")
	var out strings.Builder
	out.WriteString("^")
	for i := 0; i < len(pattern); i++ {
		switch c := pattern[i]; {
		case strings.HasPrefix(pattern[i:], "**/"):
			out.WriteString("(?:.*/)?")
			i += 2
		case strings.HasPrefix(pattern[i:], "**"):
			out.WriteString(".*")
			i++
		case c == '*':
			out.WriteString("[^/]*")
		case c == '?':
			out.WriteString("[^/]")
		default:
			out.WriteString(regexp.QuoteMeta(string(c)))
		}
	}
	out.WriteString("$")
	return regexp.MustCompile(out.String())
}

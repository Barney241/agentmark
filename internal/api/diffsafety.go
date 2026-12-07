package api

import (
	"bufio"
	"bytes"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

var unsafeModes = []string{"120000", "160000"}

var pathHeaders = []string{"--- ", "+++ ", "rename from ", "rename to ", "copy from ", "copy to "}

var modeHeaders = []string{"new file mode ", "deleted file mode ", "old mode ", "new mode "}

var hunkHeader = regexp.MustCompile(`^@@ -\d+(?:,(\d+))? \+\d+(?:,(\d+))? @@`)

type hunkBody struct{ oldLeft, newLeft int }

func (h *hunkBody) open() bool { return h.oldLeft > 0 || h.newLeft > 0 }

func (h *hunkBody) start(line string) bool {
	match := hunkHeader.FindStringSubmatch(line)
	if match == nil {
		return false
	}
	h.oldLeft, h.newLeft = hunkLength(match[1]), hunkLength(match[2])
	return true
}

func hunkLength(value string) int {
	if value == "" {
		return 1
	}
	n, err := strconv.Atoi(value)
	if err != nil {
		return 0
	}
	return n
}

func (h *hunkBody) consume(line string) {
	switch {
	case strings.HasPrefix(line, "\\"):
	case strings.HasPrefix(line, "-"):
		h.oldLeft--
	case strings.HasPrefix(line, "+"):
		h.newLeft--
	default:
		h.oldLeft--
		h.newLeft--
	}
}

func CheckDiffSafety(diff []byte) error {
	scanner := bufio.NewScanner(bytes.NewReader(diff))
	scanner.Buffer(make([]byte, 0, 64*1024), 32<<20)
	var hunk hunkBody
	for scanner.Scan() {
		line := scanner.Text()
		if hunk.open() {
			hunk.consume(line)
			continue
		}
		if hunk.start(line) {
			continue
		}
		if err := checkHeaderLine(line); err != nil {
			return err
		}
	}
	return scanner.Err()
}

func checkHeaderLine(line string) error {
	if rest, ok := strings.CutPrefix(line, "diff --git "); ok {
		for _, p := range gitHeaderPaths(rest) {
			if err := checkPath(p); err != nil {
				return err
			}
		}
		return nil
	}
	if mode, ok := headerMode(line); ok && slices.Contains(unsafeModes, mode) {
		return fmt.Errorf("file mode %s is not allowed", mode)
	}
	for _, prefix := range pathHeaders {
		if rest, ok := strings.CutPrefix(line, prefix); ok {
			if err := checkPath(stripSide(unquote(headerName(rest)))); err != nil {
				return err
			}
		}
	}
	return nil
}

func headerName(rest string) string {
	name, _, _ := strings.Cut(rest, "\t")
	return name
}

func headerMode(line string) (string, bool) {
	if rest, ok := strings.CutPrefix(line, "index "); ok {
		fields := strings.Fields(rest)
		if len(fields) == 2 {
			return fields[1], true
		}
		return "", false
	}
	for _, prefix := range modeHeaders {
		if rest, ok := strings.CutPrefix(line, prefix); ok {
			return strings.TrimSpace(rest), true
		}
	}
	return "", false
}

func gitHeaderPaths(rest string) []string {
	if strings.HasPrefix(rest, "\"") {
		first, remainder := splitQuoted(rest)
		return []string{stripSide(first), stripSide(unquote(strings.TrimSpace(remainder)))}
	}
	if idx := strings.Index(rest, " b/"); idx >= 0 {
		return []string{stripSide(rest[:idx]), stripSide(rest[idx+1:])}
	}
	if idx := strings.Index(rest, " \""); idx >= 0 {
		return []string{stripSide(rest[:idx]), stripSide(unquote(rest[idx+1:]))}
	}
	fields := strings.Fields(rest)
	paths := make([]string, 0, len(fields))
	for _, field := range fields {
		paths = append(paths, stripSide(field))
	}
	return paths
}

func splitQuoted(value string) (string, string) {
	escaped := false
	for i := 1; i < len(value); i++ {
		switch {
		case escaped:
			escaped = false
		case value[i] == '\\':
			escaped = true
		case value[i] == '"':
			return unquote(value[:i+1]), value[i+1:]
		}
	}
	return unquote(value), ""
}

func unquote(value string) string {
	if len(value) >= 2 && value[0] == '"' && value[len(value)-1] == '"' {
		if unquoted, err := strconv.Unquote(value); err == nil {
			return unquoted
		}
	}
	return value
}

func stripSide(p string) string {
	if p == "/dev/null" {
		return ""
	}
	for _, side := range []string{"a/", "b/"} {
		if rest, ok := strings.CutPrefix(p, side); ok {
			return rest
		}
	}
	return p
}

func checkPath(p string) error {
	if p == "" {
		return nil
	}
	if strings.HasPrefix(p, "/") || strings.HasPrefix(p, "\\") || (len(p) > 1 && p[1] == ':') {
		return fmt.Errorf("absolute path %q is not allowed", p)
	}
	cleaned := path.Clean(strings.ReplaceAll(p, "\\", "/"))
	if cleaned == ".." || strings.HasPrefix(cleaned, "../") {
		return fmt.Errorf("path %q escapes the repo", p)
	}
	if cleaned == ".git" || strings.HasPrefix(cleaned, ".git/") {
		return fmt.Errorf("path %q writes into .git", p)
	}
	return nil
}

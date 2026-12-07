package transcript

import (
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"slices"
	"strings"
	"time"
)

var (
	patchFileHeader = regexp.MustCompile(`(?m)^\*\*\* (?:Update|Add|Delete) File: (.+)$`)
	patchBlock      = regexp.MustCompile(`(?s)\*\*\* Begin Patch\n(.*?)(?:\*\*\* End Patch|$)`)
	heredocStart    = regexp.MustCompile(`<<-?\s*(['"]?)([A-Za-z_][A-Za-z0-9_]*)['"]?`)
	absolutePath    = regexp.MustCompile(`(?:^|[\s'"=(])(/[^\s'"|;&<>()$` + "`" + `]+)`)
	sedInPlace      = regexp.MustCompile(`\bsed\s+(?:[^|;&\n]*\s)?(?:-[a-zA-Z]*i[a-zA-Z.]*|--in-place\S*)\s`)
	sedSubstitute   = regexp.MustCompile(`(?:^|[\s'";])s([/|#,:@])((?:\\.|[^\\])*?)([/|#,:@])((?:\\.|[^\\])*?)([/|#,:@])`)
	sedInsertText   = regexp.MustCompile(`(?:^|[\s'";])(?:[0-9$]+|/[^/]*/)?[aic]\\?\s*([^'"\n]+)`)
)

var pathKeys = []string{"file_path", "path", "notebook_path", "filePath", "target_file", "targetFile", "file"}

const lineHashBytes = 8

func HashLine(line string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(line)))
	return hex.EncodeToString(sum[:lineHashBytes])
}

func AddedLineHashes(tool string, input any) []string {
	var hashes []string
	seen := map[string]bool{}
	for _, line := range addedLines(tool, input) {
		if strings.TrimSpace(line) == "" {
			continue
		}
		hash := HashLine(line)
		if !seen[hash] {
			seen[hash] = true
			hashes = append(hashes, hash)
		}
	}
	return hashes
}

func addedLines(tool string, input any) []string {
	fields, _ := input.(map[string]any)
	switch tool {
	case "Write":
		return splitLines(stringField(fields, "content"))
	case "Edit":
		return newLines(stringField(fields, "old_string"), stringField(fields, "new_string"))
	case "MultiEdit":
		var lines []string
		edits, _ := fields["edits"].([]any)
		for _, raw := range edits {
			edit, _ := raw.(map[string]any)
			lines = append(lines, newLines(stringField(edit, "old_string"), stringField(edit, "new_string"))...)
		}
		return lines
	case "NotebookEdit":
		return splitLines(stringField(fields, "new_source"))
	}
	var lines []string
	walkStrings(input, func(text string) {
		lines = append(lines, patchAddedLines(text)...)
		lines = append(lines, heredocLines(text)...)
		lines = append(lines, sedLines(text)...)
	})
	return lines
}

func stringField(fields map[string]any, key string) string {
	value, _ := fields[key].(string)
	return value
}

func splitLines(text string) []string {
	if text == "" {
		return nil
	}
	return strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
}

func newLines(before, after string) []string {
	existing := map[string]bool{}
	for _, line := range splitLines(before) {
		existing[strings.TrimSpace(line)] = true
	}
	var added []string
	for _, line := range splitLines(after) {
		if !existing[strings.TrimSpace(line)] {
			added = append(added, line)
		}
	}
	return added
}

func patchAddedLines(text string) []string {
	var lines []string
	for _, block := range patchBlock.FindAllStringSubmatch(text, -1) {
		for _, line := range splitLines(block[1]) {
			if strings.HasPrefix(line, "+") && !strings.HasPrefix(line, "+++") {
				lines = append(lines, line[1:])
			}
		}
	}
	return lines
}

func heredocLines(text string) []string {
	var lines []string
	all := splitLines(text)
	for i := 0; i < len(all); i++ {
		match := heredocStart.FindStringSubmatchIndex(all[i])
		if match == nil {
			continue
		}
		command := all[i]
		if !strings.Contains(command, ">") && !strings.Contains(command, "tee ") {
			continue
		}
		delimiter := command[match[4]:match[5]]
		for i++; i < len(all) && strings.TrimSpace(all[i]) != delimiter; i++ {
			lines = append(lines, all[i])
		}
	}
	return lines
}

func sedLines(text string) []string {
	var lines []string
	for _, command := range splitLines(text) {
		location := sedInPlace.FindStringIndex(command)
		if location == nil {
			continue
		}
		script := command[location[1]:]
		for _, match := range sedSubstitute.FindAllStringSubmatch(script, -1) {
			if match[1] == match[3] && match[3] == match[5] {
				lines = append(lines, strings.Split(match[4], `\n`)...)
			}
		}
		if !sedSubstitute.MatchString(script) {
			for _, match := range sedInsertText.FindAllStringSubmatch(script, -1) {
				lines = append(lines, strings.Split(match[1], `\n`)...)
			}
		}
	}
	return lines
}

func walkStrings(value any, visit func(string)) {
	switch typed := value.(type) {
	case string:
		visit(typed)
	case []any:
		for _, item := range typed {
			walkStrings(item, visit)
		}
	case map[string]any:
		keys := make([]string, 0, len(typed))
		for key := range typed {
			keys = append(keys, key)
		}
		slices.Sort(keys)
		for _, key := range keys {
			walkStrings(typed[key], visit)
		}
	}
}

func toolPaths(input any) []string {
	var paths []string
	add := func(path string) {
		path = strings.TrimSpace(path)
		if path != "" && !slices.Contains(paths, path) {
			paths = append(paths, path)
		}
	}
	if fields, ok := input.(map[string]any); ok {
		for _, key := range pathKeys {
			add(stringField(fields, key))
		}
	}
	walkStrings(input, func(text string) {
		for _, match := range patchFileHeader.FindAllStringSubmatch(text, -1) {
			add(match[1])
		}
		for _, match := range absolutePath.FindAllStringSubmatch(text, -1) {
			add(match[1])
		}
	})
	return paths
}

func unixMillisRFC3339(millis int64) string {
	return time.UnixMilli(millis).UTC().Format(time.RFC3339Nano)
}

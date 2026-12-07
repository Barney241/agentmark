package judge

import (
	"fmt"
	"strconv"
	"strings"
)

const maxRenderedDiffChars = 150_000

type diffHunk struct {
	oldStart, oldCount int
	newStart, newCount int
}

type diffFile struct {
	oldPath, newPath string
	deleted          bool
	hunks            []diffHunk
}

func parseDiffFiles(raw []byte) []diffFile {
	var files []diffFile
	var current *diffFile
	remainingOld, remainingNew := 0, 0
	for _, line := range strings.Split(string(raw), "\n") {
		if remainingOld > 0 || remainingNew > 0 {
			switch {
			case strings.HasPrefix(line, "+"):
				remainingNew--
			case strings.HasPrefix(line, "-"):
				remainingOld--
			case strings.HasPrefix(line, `\`):
			default:
				remainingOld--
				remainingNew--
			}
			continue
		}
		switch {
		case strings.HasPrefix(line, "diff --git "):
			files = append(files, diffFile{})
			current = &files[len(files)-1]
		case strings.HasPrefix(line, "--- "):
			if current == nil || current.oldPath != "" || len(current.hunks) > 0 {
				files = append(files, diffFile{})
				current = &files[len(files)-1]
			}
			current.oldPath = diffPath(line[4:])
		case strings.HasPrefix(line, "+++ ") && current != nil:
			current.newPath = diffPath(line[4:])
			if current.newPath == "" {
				current.deleted = true
				current.newPath = current.oldPath
			}
		case current != nil && hunkHeader.MatchString(line):
			hunk := parseHunk(line)
			current.hunks = append(current.hunks, hunk)
			remainingOld, remainingNew = hunk.oldCount, hunk.newCount
		}
	}
	return files
}

func diffPath(value string) string {
	value = strings.TrimSpace(strings.SplitN(value, "\t", 2)[0])
	if value == "/dev/null" {
		return ""
	}
	value = strings.Trim(value, `"`)
	if len(value) > 2 && (value[:2] == "a/" || value[:2] == "b/") {
		return value[2:]
	}
	return value
}

func parseHunk(line string) diffHunk {
	match := hunkHeader.FindStringSubmatch(line)
	count := func(value string) int {
		if value == "" {
			return 1
		}
		n, _ := strconv.Atoi(value)
		return n
	}
	oldStart, _ := strconv.Atoi(match[1])
	newStart, _ := strconv.Atoi(match[3])
	return diffHunk{oldStart: oldStart, oldCount: count(match[2]), newStart: newStart, newCount: count(match[4])}
}

func NumberedDiff(raw []byte) string {
	var out strings.Builder
	oldLine, newLine := 0, 0
	remainingOld, remainingNew := 0, 0
	deletedFile := false
	for _, line := range strings.Split(strings.TrimRight(string(raw), "\n"), "\n") {
		if out.Len() > maxRenderedDiffChars {
			out.WriteString("\n[diff truncated]\n")
			break
		}
		if remainingOld > 0 || remainingNew > 0 {
			switch {
			case strings.HasPrefix(line, "+"):
				fmt.Fprintf(&out, "%6d %s\n", newLine, line)
				newLine++
				remainingNew--
			case strings.HasPrefix(line, "-") && deletedFile:
				fmt.Fprintf(&out, "%6d %s\n", oldLine, line)
				oldLine++
				remainingOld--
			case strings.HasPrefix(line, "-"):
				fmt.Fprintf(&out, "%6s %s\n", "", line)
				oldLine++
				remainingOld--
			case strings.HasPrefix(line, `\`):
				fmt.Fprintf(&out, "%6s %s\n", "", line)
			default:
				fmt.Fprintf(&out, "%6d %s\n", newLine, line)
				oldLine++
				newLine++
				remainingOld--
				remainingNew--
			}
			continue
		}
		if strings.HasPrefix(line, "+++ ") {
			deletedFile = strings.TrimSpace(strings.TrimPrefix(line, "+++ ")) == "/dev/null"
		}
		if hunkHeader.MatchString(line) {
			hunk := parseHunk(line)
			oldLine, newLine = hunk.oldStart, hunk.newStart
			remainingOld, remainingNew = hunk.oldCount, hunk.newCount
		}
		out.WriteString(line + "\n")
	}
	return out.String()
}

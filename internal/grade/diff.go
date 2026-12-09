package grade

import (
	"bufio"
	"bytes"
	"slices"
	"strconv"
	"strings"
)

type ChangeStatus string

const (
	ChangeAdded    ChangeStatus = "added"
	ChangeModified ChangeStatus = "modified"
	ChangeDeleted  ChangeStatus = "deleted"
	ChangeRenamed  ChangeStatus = "renamed"
)

const devNull = "/dev/null"

type FileChange struct {
	OldPath      string
	NewPath      string
	Status       ChangeStatus
	Added        []string
	Removed      int
	RemovedLines []string
}

func (c FileChange) Path() string {
	if c.Status == ChangeDeleted {
		return c.OldPath
	}
	return c.NewPath
}

func (c FileChange) Paths() []string {
	if c.OldPath != "" && c.OldPath != c.NewPath && c.NewPath != "" {
		return []string{c.OldPath, c.NewPath}
	}
	return []string{c.Path()}
}

type Diff []FileChange

func (d Diff) LinesChanged() int {
	total := 0
	for _, change := range d {
		total += len(change.Added) + change.Removed
	}
	return total
}

func (d Diff) Changed(path string) bool {
	for _, change := range d {
		if slices.Contains(change.Paths(), path) {
			return true
		}
	}
	return false
}

func ParseDiff(raw []byte) Diff {
	var diff Diff
	var current *FileChange
	flush := func() {
		if current != nil {
			diff = append(diff, *current)
		}
		current = nil
	}
	inHunk := false
	scanner := bufio.NewScanner(bytes.NewReader(raw))
	scanner.Buffer(make([]byte, 64*1024), 16<<20)
	for scanner.Scan() {
		line := scanner.Text()
		switch {
		case strings.HasPrefix(line, "diff --git "):
			flush()
			oldPath, newPath := splitGitHeader(strings.TrimPrefix(line, "diff --git "))
			current = &FileChange{OldPath: oldPath, NewPath: newPath, Status: ChangeModified}
			inHunk = false
		case current == nil:
		case strings.HasPrefix(line, "@@"):
			inHunk = true
		case !inHunk && strings.HasPrefix(line, "new file mode"):
			current.Status = ChangeAdded
		case !inHunk && strings.HasPrefix(line, "deleted file mode"):
			current.Status = ChangeDeleted
		case !inHunk && strings.HasPrefix(line, "rename from "):
			current.OldPath = unquotePath(strings.TrimPrefix(line, "rename from "))
			current.Status = ChangeRenamed
		case !inHunk && strings.HasPrefix(line, "rename to "):
			current.NewPath = unquotePath(strings.TrimPrefix(line, "rename to "))
			current.Status = ChangeRenamed
		case !inHunk && strings.HasPrefix(line, "--- "):
			if path := stripPrefix(strings.TrimPrefix(line, "--- ")); path == devNull {
				current.Status = ChangeAdded
				current.OldPath = ""
			} else {
				current.OldPath = path
			}
		case !inHunk && strings.HasPrefix(line, "+++ "):
			if path := stripPrefix(strings.TrimPrefix(line, "+++ ")); path == devNull {
				current.Status = ChangeDeleted
				current.NewPath = ""
			} else {
				current.NewPath = path
			}
		case inHunk && strings.HasPrefix(line, "+"):
			current.Added = append(current.Added, line[1:])
		case inHunk && strings.HasPrefix(line, "-"):
			current.Removed++
			current.RemovedLines = append(current.RemovedLines, line[1:])
		}
	}
	flush()
	return diff
}

func splitGitHeader(header string) (string, string) {
	if strings.HasPrefix(header, `"`) {
		fields := quotedFields(header)
		if len(fields) == 2 {
			return stripPrefix(fields[0]), stripPrefix(fields[1])
		}
	}
	if index := strings.Index(header, " b/"); index >= 0 {
		return stripPrefix(header[:index]), stripPrefix(header[index+1:])
	}
	return stripPrefix(header), stripPrefix(header)
}

func quotedFields(value string) []string {
	var fields []string
	for value = strings.TrimSpace(value); value != ""; value = strings.TrimSpace(value) {
		if value[0] == '"' {
			end := 1
			for end < len(value) && (value[end] != '"' || value[end-1] == '\\') {
				end++
			}
			fields = append(fields, unquotePath(value[:min(end+1, len(value))]))
			value = value[min(end+1, len(value)):]
			continue
		}
		next := strings.IndexByte(value, ' ')
		if next < 0 {
			fields = append(fields, value)
			break
		}
		fields = append(fields, value[:next])
		value = value[next:]
	}
	return fields
}

func unquotePath(value string) string {
	value = strings.TrimSuffix(value, "\t")
	if strings.HasPrefix(value, `"`) {
		if unquoted, err := strconv.Unquote(value); err == nil {
			return unquoted
		}
	}
	return value
}

func stripPrefix(value string) string {
	value = unquotePath(strings.SplitN(value, "\t", 2)[0])
	if value == devNull {
		return value
	}
	for _, prefix := range []string{"a/", "b/"} {
		if rest, ok := strings.CutPrefix(value, prefix); ok {
			return rest
		}
	}
	return value
}

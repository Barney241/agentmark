package grade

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

var hunkHeader = regexp.MustCompile(`^@@ -\d+(?:,(\d+))? \+\d+(?:,(\d+))? @@`)

var gitHeaderPrefixes = []string{
	"index ", "old mode ", "new mode ", "new file mode ", "deleted file mode ",
	"similarity index ", "dissimilarity index ", "rename from ", "rename to ",
	"copy from ", "copy to ", "--- ", "+++ ", "Binary files ",
}

var SourceExtensions = []string{".go", ".mod", ".sum", ".ts", ".tsx", ".js", ".jsx", ".mjs", ".cjs", ".json", ".toml", ".yaml", ".yml", ".sh"}

type diffSection int

const (
	beforeFirstFile diffSection = iota
	fileHeader
	insideHunk
	afterHunk
	binaryData
)

func DiffIntegrityProblem(raw []byte) string {
	section := beforeFirstFile
	file := ""
	oldLeft, newLeft := 0, 0
	scanner := bufio.NewScanner(bytes.NewReader(raw))
	scanner.Buffer(make([]byte, 64*1024), 16<<20)
	for number := 1; scanner.Scan(); number++ {
		line := scanner.Text()
		if section == insideHunk {
			switch {
			case strings.HasPrefix(line, "\\"):
				continue
			case strings.HasPrefix(line, "+") && newLeft > 0:
				newLeft--
			case strings.HasPrefix(line, "-") && oldLeft > 0:
				oldLeft--
			case (strings.HasPrefix(line, " ") || line == "") && oldLeft > 0 && newLeft > 0:
				oldLeft--
				newLeft--
			default:
				return fmt.Sprintf("diff line %d does not fit the hunk it is in", number)
			}
			if oldLeft == 0 && newLeft == 0 {
				section = afterHunk
			}
			continue
		}
		switch {
		case strings.HasPrefix(line, "diff --git "):
			_, file = splitGitHeader(strings.TrimPrefix(line, "diff --git "))
			section = fileHeader
		case section == beforeFirstFile:
			if strings.TrimSpace(line) != "" {
				return fmt.Sprintf("diff line %d comes before the first diff --git header", number)
			}
		case strings.HasPrefix(line, "@@") && section != binaryData:
			match := hunkHeader.FindStringSubmatch(line)
			if match == nil {
				return fmt.Sprintf("diff line %d is a malformed hunk header", number)
			}
			oldLeft, newLeft = hunkLength(match[1]), hunkLength(match[2])
			section = insideHunk
			if oldLeft == 0 && newLeft == 0 {
				section = afterHunk
			}
		case strings.HasPrefix(line, "\\") && section == afterHunk:
		case section == fileHeader && line == "GIT binary patch":
			if slices.Contains(SourceExtensions, path.Ext(file)) {
				return fmt.Sprintf("diff changes source file %s with a binary patch", file)
			}
			section = binaryData
		case section == fileHeader && hasGitHeaderPrefix(line):
		case section == binaryData:
		default:
			return fmt.Sprintf("diff line %d is outside any hunk of %s", number, file)
		}
	}
	if section == insideHunk {
		return "diff ends inside a hunk"
	}
	return ""
}

func hunkLength(count string) int {
	if count == "" {
		return 1
	}
	n, _ := strconv.Atoi(count)
	return n
}

func hasGitHeaderPrefix(line string) bool {
	for _, prefix := range gitHeaderPrefixes {
		if strings.HasPrefix(line, prefix) {
			return true
		}
	}
	return false
}

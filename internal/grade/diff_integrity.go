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
	binaryBlockStart
	binaryBlockData
	binaryBlockEnded
	afterBinary
)

const binaryPatchBlocks = 2

var binaryBlockHeader = regexp.MustCompile(`^(?:literal|delta) \d+$`)

const base85Alphabet = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz!#$%&()*+-;<=>?@^_`{|}~"

func DiffIntegrityProblem(raw []byte) string {
	section := beforeFirstFile
	file := ""
	oldLeft, newLeft := 0, 0
	binaryBlocks := 0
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
		if section == binaryBlockData {
			switch {
			case line == "":
				binaryBlocks++
				section = binaryBlockEnded
				if binaryBlocks == binaryPatchBlocks {
					section = afterBinary
				}
			case !isBase85Line(line):
				return fmt.Sprintf("diff line %d is not binary patch data", number)
			}
			continue
		}
		if section == binaryBlockStart || section == binaryBlockEnded && binaryBlockHeader.MatchString(line) {
			if !binaryBlockHeader.MatchString(line) {
				return fmt.Sprintf("diff line %d does not start a binary patch block", number)
			}
			section = binaryBlockData
			continue
		}
		if section == binaryBlockEnded {
			section = afterBinary
		}
		switch {
		case strings.HasPrefix(line, "diff --git "):
			_, file = splitGitHeader(strings.TrimPrefix(line, "diff --git "))
			section = fileHeader
		case section == beforeFirstFile:
			if strings.TrimSpace(line) != "" {
				return fmt.Sprintf("diff line %d comes before the first diff --git header", number)
			}
		case strings.HasPrefix(line, "@@") && section != afterBinary:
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
			section = binaryBlockStart
			binaryBlocks = 0
		case section == fileHeader && hasGitHeaderPrefix(line):
		case section == afterBinary && line == "":
		default:
			return fmt.Sprintf("diff line %d is outside any hunk of %s", number, file)
		}
	}
	switch section {
	case insideHunk:
		return "diff ends inside a hunk"
	case binaryBlockStart, binaryBlockData:
		return "diff ends inside a binary patch"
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

func isBase85Line(line string) bool {
	if len(line) < 2 {
		return false
	}
	length := base85LineByteLength(line[0])
	if length == 0 || len(line)-1 != (length+3)/4*5 {
		return false
	}
	for _, c := range line[1:] {
		if !strings.ContainsRune(base85Alphabet, c) {
			return false
		}
	}
	return true
}

func base85LineByteLength(marker byte) int {
	switch {
	case 'A' <= marker && marker <= 'Z':
		return int(marker-'A') + 1
	case 'a' <= marker && marker <= 'z':
		return int(marker-'a') + 27
	}
	return 0
}

package judge

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/Barney241/agentmark/internal/model"
)

var (
	turnRefPattern = regexp.MustCompile(`^(a\d+)#(\d+)$`)
	diffRefPattern = regexp.MustCompile(`^diff:(.+):(\d+)$`)
	hunkHeader     = regexp.MustCompile(`^@@ -(\d+)(?:,(\d+))? \+(\d+)(?:,(\d+))? @@`)
)

type lineRange struct{ first, last int }

type RefIndex struct {
	turns map[string]map[int]bool
	lines map[string][]lineRange
}

func NewRefIndex(trajectory *model.Trajectory, diff []byte) RefIndex {
	index := RefIndex{turns: map[string]map[int]bool{}, lines: map[string][]lineRange{}}
	if trajectory != nil {
		for _, event := range trajectory.Events {
			if event.Turn <= 0 {
				continue
			}
			if index.turns[event.Agent] == nil {
				index.turns[event.Agent] = map[int]bool{}
			}
			index.turns[event.Agent][event.Turn] = true
		}
	}
	for _, file := range parseDiffFiles(diff) {
		for _, hunk := range file.hunks {
			if hunk.newCount > 0 {
				index.lines[file.newPath] = append(index.lines[file.newPath], lineRange{hunk.newStart, hunk.newStart + hunk.newCount - 1})
			}
			if file.deleted && hunk.oldCount > 0 {
				index.lines[file.oldPath] = append(index.lines[file.oldPath], lineRange{hunk.oldStart, hunk.oldStart + hunk.oldCount - 1})
			}
		}
		if _, seen := index.lines[file.newPath]; !seen && file.newPath != "" {
			index.lines[file.newPath] = nil
		}
	}
	return index
}

func (x RefIndex) Valid(ref string) bool {
	if match := turnRefPattern.FindStringSubmatch(ref); match != nil {
		turn, _ := strconv.Atoi(match[2])
		return x.turns[match[1]][turn]
	}
	if match := diffRefPattern.FindStringSubmatch(ref); match != nil {
		ranges, ok := x.lines[match[1]]
		if !ok {
			return false
		}
		line, _ := strconv.Atoi(match[2])
		for _, r := range ranges {
			if line >= r.first && line <= r.last {
				return true
			}
		}
	}
	return false
}

type refSlots struct {
	lists   []*[]string
	singles []*string
}

func (s *refSlots) list(refs *[]string) { s.lists = append(s.lists, refs) }

func (s *refSlots) single(ref *string) { s.singles = append(s.singles, ref) }

func (s refSlots) invalid(index RefIndex) []string {
	var bad []string
	for _, list := range s.lists {
		for _, ref := range *list {
			if !index.Valid(ref) {
				bad = append(bad, ref)
			}
		}
	}
	for _, ref := range s.singles {
		if *ref != "" && !index.Valid(*ref) {
			bad = append(bad, *ref)
		}
	}
	return bad
}

func (s refSlots) drop(index RefIndex) int {
	dropped := 0
	for _, list := range s.lists {
		kept := make([]string, 0, len(*list))
		for _, ref := range *list {
			if index.Valid(ref) {
				kept = append(kept, ref)
			} else {
				dropped++
			}
		}
		*list = kept
	}
	for _, ref := range s.singles {
		if *ref != "" && !index.Valid(*ref) {
			*ref = ""
			dropped++
		}
	}
	return dropped
}

func invalidRefsMessage(bad []string) string {
	return fmt.Sprintf("These refs do not exist in the trajectory or the diff: %s. Use only \"<agent>#<turn>\" refs shown in the trajectory digest and \"diff:<path>:<line>\" refs with line numbers shown in the numbered diff. Call %s again with corrected or removed refs.", strings.Join(bad, ", "), ToolName)
}

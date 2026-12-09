package redact

import "strings"

const (
	fileHeader = "diff --git "
	hunkHeader = "@@"
	addedLine  = "+"
)

func (r *Redactor) Patch(patch string, known Known) string {
	if known == nil {
		known = nothingKnown
	}
	var out strings.Builder
	var added []string
	flush := func() {
		if len(added) > 0 {
			out.WriteString(r.addedLines(added, known))
			added = added[:0]
		}
	}
	inHunk := false
	for _, line := range strings.SplitAfter(patch, "\n") {
		switch {
		case strings.HasPrefix(line, fileHeader):
			inHunk = false
		case strings.HasPrefix(line, hunkHeader):
			inHunk = true
		case inHunk && strings.HasPrefix(line, addedLine):
			added = append(added, strings.TrimPrefix(line, addedLine))
			continue
		}
		flush()
		out.WriteString(line)
	}
	flush()
	return out.String()
}

func (r *Redactor) addedLines(lines []string, known Known) string {
	endsWithNewline := strings.HasSuffix(lines[len(lines)-1], "\n")
	text := r.redact(strings.Join(lines, ""), known)
	if endsWithNewline {
		text = strings.TrimSuffix(text, "\n")
	}
	redacted := strings.Split(text, "\n")
	for len(redacted) < len(lines) {
		redacted = append(redacted, "")
	}
	var out strings.Builder
	for i, line := range redacted {
		out.WriteString(addedLine + line)
		if i < len(redacted)-1 || endsWithNewline {
			out.WriteString("\n")
		}
	}
	return out.String()
}

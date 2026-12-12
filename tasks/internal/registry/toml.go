package registry

import (
	"fmt"
	"strconv"
	"strings"
)

type Table map[string]any

type Document struct {
	Tables      map[string]Table
	ArrayTables map[string][]Table
}

func (t Table) String(key string) string {
	value, _ := t[key].(string)
	return value
}

func (t Table) Int(key string) int {
	value, _ := t[key].(int)
	return value
}

func (t Table) Strings(key string) []string {
	value, _ := t[key].([]string)
	return value
}

func (d Document) Root() Table {
	return d.Tables[""]
}

func (d Document) Table(name string) (Table, bool) {
	table, ok := d.Tables[name]
	return table, ok
}

func ParseTOML(input string) (Document, error) {
	parser := &tomlParser{lines: strings.Split(strings.ReplaceAll(input, "\r\n", "\n"), "\n")}
	return parser.parse()
}

type tomlParser struct {
	lines []string
	index int
}

func (p *tomlParser) parse() (Document, error) {
	document := Document{Tables: map[string]Table{"": {}}, ArrayTables: map[string][]Table{}}
	current := document.Tables[""]
	for p.index < len(p.lines) {
		lineNumber := p.index + 1
		line := strings.TrimSpace(stripComment(p.lines[p.index]))
		p.index++
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "[[") {
			if !strings.HasSuffix(line, "]]") {
				return Document{}, fmt.Errorf("line %d: malformed array table header %q", lineNumber, line)
			}
			name := strings.TrimSpace(line[2 : len(line)-2])
			current = Table{}
			document.ArrayTables[name] = append(document.ArrayTables[name], current)
			continue
		}
		if strings.HasPrefix(line, "[") {
			if !strings.HasSuffix(line, "]") {
				return Document{}, fmt.Errorf("line %d: malformed table header %q", lineNumber, line)
			}
			name := strings.TrimSpace(line[1 : len(line)-1])
			if _, exists := document.Tables[name]; exists {
				return Document{}, fmt.Errorf("line %d: duplicate table %q", lineNumber, name)
			}
			current = Table{}
			document.Tables[name] = current
			continue
		}
		key, rawValue, found := strings.Cut(line, "=")
		if !found {
			return Document{}, fmt.Errorf("line %d: expected key = value", lineNumber)
		}
		key = strings.TrimSpace(key)
		if key == "" {
			return Document{}, fmt.Errorf("line %d: empty key", lineNumber)
		}
		value, err := p.parseValue(strings.TrimSpace(rawValue))
		if err != nil {
			return Document{}, fmt.Errorf("line %d: %w", lineNumber, err)
		}
		if _, exists := current[key]; exists {
			return Document{}, fmt.Errorf("line %d: duplicate key %q", lineNumber, key)
		}
		current[key] = value
	}
	return document, nil
}

func (p *tomlParser) parseValue(raw string) (any, error) {
	switch {
	case strings.HasPrefix(raw, `"""`):
		return p.parseMultilineString(raw[3:])
	case strings.HasPrefix(raw, `"`):
		value, rest, err := parseBasicString(raw)
		if err != nil {
			return nil, err
		}
		if strings.TrimSpace(rest) != "" {
			return nil, fmt.Errorf("unexpected text after string: %q", rest)
		}
		return value, nil
	case strings.HasPrefix(raw, "["):
		return p.parseStringArray(raw)
	case raw == "true" || raw == "false":
		return raw == "true", nil
	default:
		number, err := strconv.Atoi(strings.ReplaceAll(raw, "_", ""))
		if err != nil {
			return nil, fmt.Errorf("unsupported value %q", raw)
		}
		return number, nil
	}
}

func (p *tomlParser) parseMultilineString(firstLine string) (string, error) {
	var builder strings.Builder
	current := firstLine
	first := true
	for {
		if end := strings.Index(current, `"""`); end >= 0 {
			builder.WriteString(current[:end])
			return builder.String(), nil
		}
		if !first || current != "" {
			builder.WriteString(current)
			builder.WriteString("\n")
		}
		first = false
		if p.index >= len(p.lines) {
			return "", fmt.Errorf("unterminated multi-line string")
		}
		current = p.lines[p.index]
		p.index++
	}
}

func (p *tomlParser) parseStringArray(raw string) ([]string, error) {
	text := stripComment(raw)
	for !arrayClosed(text) {
		if p.index >= len(p.lines) {
			return nil, fmt.Errorf("unterminated array")
		}
		text += " " + stripComment(p.lines[p.index])
		p.index++
	}
	text = strings.TrimSpace(text)
	inner := strings.TrimSpace(text[1 : len(text)-1])
	values := []string{}
	for inner != "" {
		value, rest, err := parseBasicString(inner)
		if err != nil {
			return nil, fmt.Errorf("array: %w", err)
		}
		values = append(values, value)
		rest = strings.TrimSpace(rest)
		rest = strings.TrimPrefix(rest, ",")
		inner = strings.TrimSpace(rest)
	}
	return values, nil
}

func arrayClosed(text string) bool {
	inString := false
	escaped := false
	for _, char := range text {
		switch {
		case escaped:
			escaped = false
		case char == '\\' && inString:
			escaped = true
		case char == '"':
			inString = !inString
		case char == ']' && !inString:
			return true
		}
	}
	return false
}

func parseBasicString(raw string) (string, string, error) {
	if !strings.HasPrefix(raw, `"`) {
		return "", "", fmt.Errorf("expected string, got %q", raw)
	}
	var builder strings.Builder
	for position := 1; position < len(raw); position++ {
		char := raw[position]
		switch char {
		case '"':
			return builder.String(), raw[position+1:], nil
		case '\\':
			position++
			if position >= len(raw) {
				return "", "", fmt.Errorf("dangling escape")
			}
			switch raw[position] {
			case 'n':
				builder.WriteByte('\n')
			case 't':
				builder.WriteByte('\t')
			case '"', '\\':
				builder.WriteByte(raw[position])
			default:
				return "", "", fmt.Errorf("unsupported escape \\%c", raw[position])
			}
		default:
			builder.WriteByte(char)
		}
	}
	return "", "", fmt.Errorf("unterminated string")
}

func stripComment(line string) string {
	inString := false
	escaped := false
	for position, char := range line {
		switch {
		case escaped:
			escaped = false
		case char == '\\' && inString:
			escaped = true
		case char == '"':
			inString = !inString
		case char == '#' && !inString:
			return line[:position]
		}
	}
	return line
}

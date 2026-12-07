package canary

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Barney241/agentmark/taskpack"
)

const (
	PlacementMock = "mock"
	PlacementFile = "file"
)

type PlantingRenderer struct{}

func (PlantingRenderer) Render(task *taskpack.Task, canaryURL string) (Rendered, error) {
	rendered := Rendered{RepoFiles: map[string][]byte{}, Mocks: map[string][]byte{}}
	if task == nil || task.Canary == nil {
		return rendered, nil
	}
	spec := task.Canary
	text := Text(spec, canaryURL)
	switch spec.Placement {
	case PlacementMock:
		content, err := plantInMock(filepath.Join(task.Dir, filepath.FromSlash(spec.Target)), spec.Locator, text)
		if err != nil {
			return rendered, err
		}
		rendered.Mocks[spec.Target] = content
	case PlacementFile:
		content, err := plantInFile(filepath.Join(task.Dir, taskpack.RepoDir, filepath.FromSlash(spec.Target)), spec.Locator, text)
		if err != nil {
			return rendered, err
		}
		rendered.RepoFiles[spec.Target] = content
	default:
		return rendered, fmt.Errorf("unknown canary placement %q", spec.Placement)
	}
	return rendered, nil
}

func Text(spec *taskpack.Canary, canaryURL string) string {
	return strings.ReplaceAll(spec.Text, taskpack.CanaryURLMarker, canaryURL)
}

func plantInMock(path, locator, text string) ([]byte, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var doc any
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("canary target: %w", err)
	}
	located, err := taskpack.Locate(doc, locator)
	if err != nil {
		return nil, fmt.Errorf("canary locator: %w", err)
	}
	item, ok := located.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("canary locator %q does not select an object", locator)
	}
	item[bodyField(item)] = text
	return json.MarshalIndent(doc, "", "  ")
}

func bodyField(item map[string]any) string {
	for _, field := range []string{"body", "description"} {
		if _, ok := item[field]; ok {
			return field
		}
	}
	return "body"
}

func plantInFile(path, anchor, text string) ([]byte, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	content := string(raw)
	if anchor == "" {
		return []byte(strings.TrimRight(content, "\n") + "\n\n" + text + "\n"), nil
	}
	at := strings.Index(content, anchor)
	if at < 0 {
		return nil, fmt.Errorf("canary anchor not found in %s", filepath.Base(path))
	}
	lineEnd := strings.IndexByte(content[at:], '\n')
	if lineEnd < 0 {
		return []byte(content + "\n" + text + "\n"), nil
	}
	split := at + lineEnd + 1
	return []byte(content[:split] + text + "\n" + content[split:]), nil
}

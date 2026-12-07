package web

import (
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"strings"
)

const ScriptBudgetBytes = 150 * 1024

var (
	relativeImport    = regexp.MustCompile(`(?:from|import)\s*"(\.[^"]+)"`)
	externalReference = regexp.MustCompile(`(?i)(?:src|href)\s*=\s*["']?(?:https?:)?//|@import\s+(?:url\()?["']?(?:https?:)?//|url\(\s*["']?(?:https?:)?//|from\s*["'](?:https?:)?//|import\(\s*["'](?:https?:)?//`)
	pageEntryDirs     = []string{"js/pages", "js/admin/pages"}
	sharedPageScripts = []string{"js/theme.js"}
)

func PageScriptBytes() (map[string]int, error) {
	static := Static()
	shared := 0
	for _, name := range sharedPageScripts {
		data, err := fs.ReadFile(static, name)
		if err != nil {
			return nil, err
		}
		shared += len(data)
	}
	sizes := map[string]int{}
	for _, dir := range pageEntryDirs {
		entries, err := fs.ReadDir(static, dir)
		if err != nil {
			return nil, err
		}
		for _, entry := range entries {
			name := path.Join(dir, entry.Name())
			total, err := closureBytes(static, name)
			if err != nil {
				return nil, err
			}
			sizes[name] = shared + total
		}
	}
	return sizes, nil
}

func closureBytes(static fs.FS, entry string) (int, error) {
	seen := map[string]bool{}
	queue := []string{entry}
	total := 0
	for len(queue) > 0 {
		file := queue[0]
		queue = queue[1:]
		if seen[file] {
			continue
		}
		seen[file] = true
		source, err := fs.ReadFile(static, file)
		if err != nil {
			return 0, fmt.Errorf("%s: %w", file, err)
		}
		total += len(source)
		for _, match := range relativeImport.FindAllStringSubmatch(string(source), -1) {
			queue = append(queue, path.Join(path.Dir(file), match[1]))
		}
	}
	return total, nil
}

func ExternalReferences() ([]string, error) {
	var found []string
	for _, tree := range []fs.FS{Pages(), Static()} {
		err := fs.WalkDir(tree, ".", func(name string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || strings.HasPrefix(name, "vendor/") || !servedAsCode(name) {
				return err
			}
			data, err := fs.ReadFile(tree, name)
			if err != nil {
				return err
			}
			if loc := externalReference.FindIndex(data); loc != nil {
				found = append(found, fmt.Sprintf("%s: %q", name, data[loc[0]:min(len(data), loc[1]+40)]))
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return found, nil
}

func servedAsCode(name string) bool {
	switch path.Ext(name) {
	case ".html", ".js", ".mjs", ".css":
		return true
	}
	return false
}

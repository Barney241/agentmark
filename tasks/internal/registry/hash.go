package registry

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

func ContentHash(taskDir string) (string, error) {
	var files []string
	err := filepath.WalkDir(taskDir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() && (entry.Name() == "node_modules" || entry.Name() == ".git" || path == filepath.Join(taskDir, "trials")) {
			return filepath.SkipDir
		}
		if entry.Type().IsRegular() {
			relative, err := filepath.Rel(taskDir, path)
			if err != nil {
				return err
			}
			files = append(files, filepath.ToSlash(relative))
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	sort.Strings(files)
	var listing strings.Builder
	for _, relative := range files {
		content, err := os.ReadFile(filepath.Join(taskDir, filepath.FromSlash(relative)))
		if err != nil {
			return "", err
		}
		if relative == "task.toml" {
			content = withoutRequiresKey(withoutSandboxTable(content))
		}
		sum := sha256.Sum256(content)
		fmt.Fprintf(&listing, "%s  %s\n", hex.EncodeToString(sum[:]), relative)
	}
	total := sha256.Sum256([]byte(listing.String()))
	return hex.EncodeToString(total[:]), nil
}

func withoutSandboxTable(content []byte) []byte {
	var kept strings.Builder
	inSandbox := false
	for _, line := range strings.SplitAfter(string(content), "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "[") {
			inSandbox = withoutComment(trimmed) == "[sandbox]"
		}
		if !inSandbox {
			kept.WriteString(line)
		}
	}
	return []byte(kept.String())
}

func withoutComment(line string) string {
	if index := strings.IndexByte(line, '#'); index >= 0 {
		line = line[:index]
	}
	return strings.TrimSpace(line)
}

package taskpack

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

var hashSkippedDirNames = []string{"node_modules", ".git"}

func ContentHash(dir string) (string, error) {
	var files []string
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if rel == TrialsDir || isHashSkippedDir(d.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type().IsRegular() {
			files = append(files, rel)
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	sort.Strings(files)
	var listing strings.Builder
	for _, rel := range files {
		content, err := hashedContent(dir, rel)
		if err != nil {
			return "", err
		}
		sum := sha256.Sum256(content)
		fmt.Fprintf(&listing, "%s  %s\n", hex.EncodeToString(sum[:]), rel)
	}
	total := sha256.Sum256([]byte(listing.String()))
	return hex.EncodeToString(total[:]), nil
}

func hashedContent(dir, rel string) ([]byte, error) {
	content, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(rel)))
	if err != nil || rel != DefinitionFile {
		return content, err
	}
	return WithoutSandboxTable(content), nil
}

func isHashSkippedDir(name string) bool {
	for _, skipped := range hashSkippedDirNames {
		if name == skipped {
			return true
		}
	}
	return false
}

func ShortHash(contentHash string) string {
	if len(contentHash) < 12 {
		return contentHash
	}
	return contentHash[:12]
}

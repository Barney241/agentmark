package harness

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

func StagePack(tasksDir, target string, taskIDs []string) error {
	for _, id := range taskIDs {
		source := filepath.Join(tasksDir, id)
		if _, err := os.Stat(filepath.Join(source, "task.toml")); err != nil {
			return fmt.Errorf("task %s is not in %s: %w", id, tasksDir, err)
		}
		if err := copyDir(source, filepath.Join(target, id)); err != nil {
			return err
		}
	}
	return nil
}

func copyDir(src, dst string) error {
	return filepath.WalkDir(src, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if entry.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if !entry.Type().IsRegular() {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(target, raw, info.Mode().Perm()|0o200)
	})
}

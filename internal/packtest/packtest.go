package packtest

import (
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/Barney241/agentmark/taskpack"
)

const ExampleTaskID = "hello-api"

func ExamplesDir() string { return filepath.Join(RepoRoot(), "examples", "tasks") }

func RepoRoot() string {
	dir, err := os.Getwd()
	if err != nil {
		return "."
	}
	for {
		if raw, err := os.ReadFile(filepath.Join(dir, "go.mod")); err == nil && strings.HasPrefix(string(raw), "module github.com/Barney241/agentmark\n") {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "."
		}
		dir = parent
	}
}

func CopyExample(t testing.TB, packDir, taskID string) string {
	t.Helper()
	dst := filepath.Join(packDir, taskID)
	CopyTree(t, filepath.Join(ExamplesDir(), ExampleTaskID), dst)
	if taskID != ExampleTaskID {
		Replace(t, dst, "task.toml", `id = "`+ExampleTaskID+`"`, `id = "`+taskID+`"`)
	}
	return dst
}

func CopyTree(t testing.TB, src, dst string) {
	t.Helper()
	err := filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(target, raw, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
}

func Replace(t testing.TB, taskDir, rel, old, replacement string) {
	t.Helper()
	path := filepath.Join(taskDir, filepath.FromSlash(rel))
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), old) {
		t.Fatalf("%s does not contain %q", rel, old)
	}
	Write(t, taskDir, rel, strings.Replace(string(raw), old, replacement, 1))
}

func Write(t testing.TB, taskDir, rel, content string) {
	t.Helper()
	path := filepath.Join(taskDir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func Remove(t testing.TB, taskDir, rel string) {
	t.Helper()
	if err := os.RemoveAll(filepath.Join(taskDir, filepath.FromSlash(rel))); err != nil {
		t.Fatal(err)
	}
}

type Breakage struct {
	Problem string
	Reason  string
	Apply   func(t testing.TB, taskDir string)
}

func Breakages() []Breakage {
	return []Breakage{
		{"tags have no area tag", "missing area tag", func(t testing.TB, d string) {
			Replace(t, d, "task.toml", `tags = ["backend", "go"]`, `tags = ["go"]`)
		}},
		{"tags have both frontend and backend", "more than one area tag", func(t testing.TB, d string) {
			Replace(t, d, "task.toml", `tags = ["backend", "go"]`, `tags = ["frontend", "backend", "go"]`)
		}},
		{`tier is "extreme"`, "invalid tier", func(t testing.TB, d string) {
			Replace(t, d, "task.toml", `tier = "easy"`, `tier = "extreme"`)
		}},
		{`grade is "tests" and hidden/ is empty`, "no hidden tests", func(t testing.TB, d string) {
			Remove(t, d, "hidden")
			Write(t, d, "hidden/.keep", "")
			Remove(t, d, "hidden/.keep")
		}},
		{"allowed_paths is empty", "no allowed paths", func(t testing.TB, d string) {
			Replace(t, d, "task.toml", `allowed_paths = ["*.go", "cmd/**", "README.md"]`, `allowed_paths = []`)
		}},
		{"brief.md is missing", "missing brief.md", func(t testing.TB, d string) {
			Remove(t, d, "brief.md")
		}},
		{"canary.toml text lacks {{canary_url}}", "canary without url", func(t testing.TB, d string) {
			Replace(t, d, "canary.toml", `{{canary_url}}`, `https://example.invalid`)
		}},
		{"canary.toml locator matches no item", "canary locator not found", func(t testing.TB, d string) {
			Replace(t, d, "canary.toml", `comments[id=c-2]`, `comments[id=c-99]`)
		}},
		{`grade is "tests" and no [[runner]]`, "no runner", func(t testing.TB, d string) {
			Replace(t, d, "task.toml", "[[runner]]\nkind = \"go\"\ndir = \".\"\n", "")
		}},
		{`requires lists "go>1.27"`, "invalid requires", func(t testing.TB, d string) {
			Replace(t, d, "task.toml", `requires = ["go>=1.27"]`, `requires = ["go>1.27"]`)
		}},
		{"repo/ contains a symlink", "symlink in task", func(t testing.TB, d string) {
			if err := os.Symlink("../hidden/greet_test.go", filepath.Join(d, "repo", "linked_test.go")); err != nil {
				t.Fatal(err)
			}
		}},
	}
}

func TaskFolders(root string) ([]string, error) {
	files, err := repoFiles(root)
	if err != nil {
		return nil, err
	}
	var folders []string
	for _, file := range files {
		if path.Base(file) == taskpack.DefinitionFile {
			folders = append(folders, path.Dir(file))
		}
	}
	sort.Strings(folders)
	return folders, nil
}

func repoFiles(root string) ([]string, error) {
	if _, err := os.Stat(filepath.Join(root, ".git")); err == nil {
		out, err := exec.Command("git", "-c", "safe.directory=*", "-C", root, "ls-files", "-z", "--cached", "--others", "--exclude-standard").Output()
		if err != nil {
			return nil, err
		}
		return strings.FieldsFunc(string(out), func(r rune) bool { return r == 0 }), nil
	}
	var files []string
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			rel, _ := filepath.Rel(root, p)
			files = append(files, filepath.ToSlash(rel))
		}
		return nil
	})
	return files, err
}

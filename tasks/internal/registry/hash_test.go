package registry

import (
	"os"
	"path/filepath"
	"testing"
)

const manifestWithoutSandbox = `id = "demo"
tier = "easy"

[source]
repo = "https://example.com/demo"

[[runner]]
kind = "go"
dir = "."
`

func hashOf(t *testing.T, manifest string, extra map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{"task.toml": manifest, "brief.md": "brief\n"}
	for name, content := range extra {
		files[name] = content
	}
	for name, content := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	hash, err := ContentHash(dir)
	if err != nil {
		t.Fatal(err)
	}
	return hash
}

func TestContentHashIgnoresSandboxTable(t *testing.T) {
	base := hashOf(t, manifestWithoutSandbox, nil)
	withSandbox := `id = "demo"
tier = "easy"

[sandbox]
tmp = "1g"
memory = "2g"

[source]
repo = "https://example.com/demo"

[[runner]]
kind = "go"
dir = "."
`
	edited := `id = "demo"
tier = "easy"

[sandbox] # grading limits
tmp = "3g"
memory = "4g"
cpus = 4
timeout_s = 600

[source]
repo = "https://example.com/demo"

[[runner]]
kind = "go"
dir = "."
`
	for name, manifest := range map[string]string{"added": withSandbox, "edited": edited} {
		if got := hashOf(t, manifest, nil); got != base {
			t.Errorf("%s [sandbox] changed the hash: %s != %s", name, got, base)
		}
	}
}

func TestContentHashStripsTrailingSandboxTable(t *testing.T) {
	base := hashOf(t, manifestWithoutSandbox, nil)
	if got := hashOf(t, manifestWithoutSandbox+"[sandbox]\ncpus = 2\n", nil); got != base {
		t.Errorf("trailing [sandbox] changed the hash: %s != %s", got, base)
	}
}

func TestContentHashSeesOtherManifestChanges(t *testing.T) {
	base := hashOf(t, manifestWithoutSandbox, nil)
	changed := `id = "demo"
tier = "medium"

[source]
repo = "https://example.com/demo"

[[runner]]
kind = "go"
dir = "."
`
	if hashOf(t, changed, nil) == base {
		t.Error("changing tier left the hash unchanged")
	}
	if hashOf(t, manifestWithoutSandbox+"sandbox.cpus = 2\n", nil) == base {
		t.Error("dotted sandbox keys must stay in the hash")
	}
}

func TestContentHashSkipsTrialsNodeModulesAndGit(t *testing.T) {
	base := hashOf(t, manifestWithoutSandbox, nil)
	skipped := map[string]string{
		"trials/run-1.json":         "{}",
		"repo/node_modules/x/a.js":  "x",
		".git/HEAD":                 "ref: refs/heads/main\n",
		"repo/.git/objects/ab/cdef": "blob",
	}
	if got := hashOf(t, manifestWithoutSandbox, skipped); got != base {
		t.Errorf("skipped dirs changed the hash: %s != %s", got, base)
	}
	if hashOf(t, manifestWithoutSandbox, map[string]string{"repo/main.go": "package main\n"}) == base {
		t.Error("adding a repo file left the hash unchanged")
	}
}

func TestContentHashIgnoresRequires(t *testing.T) {
	base := hashOf(t, manifestWithoutSandbox, nil)
	for _, requires := range []string{"requires = [\"go>=1.27\"]\n", "requires = [\n  \"go>=1.27\",\n  \"node>=22.13\",\n]\n"} {
		if got := hashOf(t, requires+manifestWithoutSandbox, nil); got != base {
			t.Errorf("%q changed the hash", requires)
		}
	}
}

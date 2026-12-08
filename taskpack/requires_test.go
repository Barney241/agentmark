package taskpack_test

import (
	"testing"

	"github.com/Barney241/agentmark/internal/packtest"
	"github.com/Barney241/agentmark/taskpack"
)

func TestRequiresDoesNotChangeTheContentHash(t *testing.T) {
	dir := packtest.CopyExample(t, t.TempDir(), "hello-api")
	declared := load(t, dir, taskpack.Options{})
	packtest.Replace(t, dir, "task.toml", "requires = [\"go>=1.27\"]\n", "")
	undeclared := load(t, dir, taskpack.Options{})
	packtest.Replace(t, dir, "task.toml", "test_cmd", "requires = [\n  \"go>=1.28\", # newer\n  \"git>=2.40\",\n]\ntest_cmd")
	multiline := load(t, dir, taskpack.Options{})
	if !declared.Valid() || !undeclared.Valid() || !multiline.Valid() {
		t.Fatalf("problems: %v / %v / %v", declared.Problems, undeclared.Problems, multiline.Problems)
	}
	if len(multiline.Requirements) != 2 {
		t.Fatalf("requirements = %v", multiline.Requirements)
	}
	if declared.ContentHash != undeclared.ContentHash || multiline.ContentHash != undeclared.ContentHash {
		t.Fatalf("hashes differ: %s %s %s", declared.ContentHash, undeclared.ContentHash, multiline.ContentHash)
	}
	packtest.Replace(t, dir, "task.toml", "minutes = 8", "minutes = 9")
	if outside := load(t, dir, taskpack.Options{}); outside.ContentHash == undeclared.ContentHash {
		t.Fatal("editing another key kept the content hash")
	}
}

func TestWithoutRequiresKeyLeavesTablesAlone(t *testing.T) {
	definition := "id = \"x\"\nrequires = [\"go>=1.22\"]\n\n[[runner]]\nkind = \"go\"\nrequires = \"kept\"\n"
	want := "id = \"x\"\n\n[[runner]]\nkind = \"go\"\nrequires = \"kept\"\n"
	if got := string(taskpack.WithoutRequiresKey([]byte(definition))); got != want {
		t.Fatalf("got %q", got)
	}
}

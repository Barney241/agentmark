package client

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

type taskBundle struct {
	path       string
	rootCommit string
}

func newTaskBundle(t *testing.T) taskBundle {
	t.Helper()
	ctx := context.Background()
	repo := t.TempDir()
	git := Git{Dir: repo, ExtraEnv: []string{
		"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull,
		"GIT_AUTHOR_NAME=agentmark", "GIT_AUTHOR_EMAIL=tasks@agentmark.invalid",
		"GIT_COMMITTER_NAME=agentmark", "GIT_COMMITTER_EMAIL=tasks@agentmark.invalid",
	}}
	if _, err := git.Run(ctx, "init", "-q", "-b", bundleBranch); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte("task\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := git.Run(ctx, "add", "README.md"); err != nil {
		t.Fatal(err)
	}
	if _, err := git.Run(ctx, "commit", "-q", "-m", "agentmark: task"); err != nil {
		t.Fatal(err)
	}
	root, err := RootCommit(ctx, repo)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "task.bundle")
	if _, err := git.Run(ctx, "bundle", "create", path, bundleBranch); err != nil {
		t.Fatal(err)
	}
	return taskBundle{path: path, rootCommit: root}
}

func bundleServer(t *testing.T, bundle taskBundle) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, bundle.path)
	}))
	t.Cleanup(server.Close)
	return server
}

func TestMaterializePutsTaskReposUnderTheGivenDir(t *testing.T) {
	bundle := newTaskBundle(t)
	server := bundleServer(t, bundle)
	task := StartTask{TaskID: "hello-api", Position: 1, RootCommit: bundle.rootCommit, BundleURL: "/api/am/assignments/a1/bundle"}
	cases := map[string]func(cwd string) string{
		"dot":      func(string) string { return "." },
		"relative": func(string) string { return "work" },
		"absolute": func(cwd string) string { return filepath.Join(cwd, "abs") },
	}
	for name, baseFor := range cases {
		t.Run(name, func(t *testing.T) {
			cwd := t.TempDir()
			t.Chdir(cwd)
			base := baseFor(cwd)
			workspace := Workspace{Client: New(server.URL, "amd_token", "test"), Base: base, Code: "BRNO-7K2Q"}
			materialized, err := workspace.Materialize(context.Background(), []StartTask{task})
			if err != nil {
				t.Fatal(err)
			}
			want := filepath.Join(cwd, base, "agentmark-BRNO-7K2Q", "1-hello-api")
			if filepath.IsAbs(base) {
				want = filepath.Join(base, "agentmark-BRNO-7K2Q", "1-hello-api")
			}
			if len(materialized) != 1 || materialized[0].Dir != want || materialized[0].Outcome != Cloned {
				t.Fatalf("materialized %+v, want one clone at %s", materialized, want)
			}
			if _, err := os.Stat(filepath.Join(want, "README.md")); err != nil {
				t.Fatalf("task repo missing at %s: %v", want, err)
			}
		})
	}
}

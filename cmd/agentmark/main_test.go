package main

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Barney241/agentmark/internal/cliconfig"
)

func runCLI(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	config := filepath.Join(t.TempDir(), "config.json")
	code := run(context.Background(), append([]string{"--config", config}, args...), strings.NewReader(""), &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

func TestDeviceCommandsNeedAJoinFirst(t *testing.T) {
	for _, name := range []string{"start", "status", "submit", "watch", "mcp", "delete", "link"} {
		code, _, stderr := runCLI(t, name)
		if code == 0 || !strings.Contains(stderr, "agentmark join --server URL CODE") {
			t.Errorf("%s: code=%d stderr=%q", name, code, stderr)
		}
	}
	if code, _, stderr := runCLI(t, "join"); code == 0 || !strings.Contains(stderr, "usage: agentmark join") {
		t.Errorf("join without a code: code=%d stderr=%q", code, stderr)
	}
}

func TestVersionFlag(t *testing.T) {
	code, stdout, _ := runCLI(t, "--version")
	if code != 0 || strings.TrimSpace(stdout) != version {
		t.Fatalf("code=%d stdout=%q", code, stdout)
	}
}

func TestUnknownCommand(t *testing.T) {
	code, _, stderr := runCLI(t, "bogus")
	if code != 2 || !strings.Contains(stderr, `unknown command "bogus"`) {
		t.Fatalf("code=%d stderr=%q", code, stderr)
	}
}

func TestServerFlagOverridesConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := cliconfig.Save(path, &cliconfig.Config{Server: "https://saved.example.com"}); err != nil {
		t.Fatal(err)
	}
	env, err := newEnv(path, "", nil, nil, nil)
	if err != nil || env.Server != "https://saved.example.com" {
		t.Fatalf("env=%+v err=%v", env, err)
	}
	env, err = newEnv(path, "https://flag.example.com/", nil, nil, nil)
	if err != nil || env.Server != "https://flag.example.com" {
		t.Fatalf("env=%+v err=%v", env, err)
	}
}

func TestVersionCommandChecksMinimumCLI(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Write([]byte(`{"server":"v0.3.0","min_cli":"0.3.0","release_tag":"v0.3.0"}`))
	}))
	defer server.Close()
	previous := version
	t.Cleanup(func() { version = previous })

	version = "v0.2.9"
	if code, _, stderr := runCLI(t, "--server", server.URL, "version"); code == 0 || !strings.Contains(stderr, "agentmark 0.2.9 is too old for this server; rerun the install command") {
		t.Fatalf("old CLI: code=%d stderr=%q", code, stderr)
	}
	for _, args := range [][]string{{"--server", server.URL, "status"}, {"--server", server.URL, "start"}, {"--server", server.URL, "watch"}, {"join", "--server", server.URL, "--email", "ada@example.com", "BRNO-7K2Q"}} {
		if code, _, stderr := runCLI(t, args...); code == 0 || !strings.Contains(stderr, "agentmark 0.2.9 is too old for this server; rerun the install command") {
			t.Fatalf("%v: code=%d stderr=%q", args, code, stderr)
		}
	}
	version = "v0.3.1"
	if code, stdout, _ := runCLI(t, "--server", server.URL, "version"); code != 0 || !strings.Contains(stdout, "server v0.3.0") {
		t.Fatalf("new CLI: code=%d stdout=%q", code, stdout)
	}
}

func TestOlderThan(t *testing.T) {
	cases := []struct {
		have, want string
		older      bool
	}{{"0.1.0", "0.2.0", true}, {"v1.0.0", "0.9.9", false}, {"dev", "0.1.0", false}, {"0.1.0-rc1", "0.1.0", false}}
	for _, c := range cases {
		if got := olderThan(c.have, c.want); got != c.older {
			t.Errorf("olderThan(%q, %q) = %v", c.have, c.want, got)
		}
	}
}

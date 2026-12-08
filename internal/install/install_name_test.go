package install_test

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"

	"github.com/Barney241/agentmark/internal/config"
	"github.com/Barney241/agentmark/internal/install"
)

const (
	recordingAgent = "#!/bin/sh\nprintf '%s\\n' \"$@\" > \"$AGENTMARK_ARGS_FILE\"\n"
)

func fakeRelease(t *testing.T, setup installSetup) string {
	t.Helper()
	var archive bytes.Buffer
	zipped := gzip.NewWriter(&archive)
	tarball := tar.NewWriter(zipped)
	if err := tarball.WriteHeader(&tar.Header{Name: "agentmark", Mode: 0o755, Size: int64(len(setup.agent))}); err != nil {
		t.Fatal(err)
	}
	if _, err := tarball.Write(setup.agent); err != nil {
		t.Fatal(err)
	}
	if err := tarball.Close(); err != nil {
		t.Fatal(err)
	}
	if err := zipped.Close(); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(archive.Bytes())
	name := "agentmark_0.3.0_" + setup.goos + "_" + setup.goarch + ".tar.gz"
	assets := map[string][]byte{
		"/v0.3.0/" + name:       archive.Bytes(),
		"/v0.3.0/checksums.txt": []byte(hex.EncodeToString(sum[:]) + "  " + name + "\n"),
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, ok := assets[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(body)
	}))
	t.Cleanup(server.Close)
	return server.URL
}

type installRun struct {
	output   string
	joinArgs []string
	cwd      string
	err      error
}

type installSetup struct {
	agent     []byte
	publicURL string
	goos      string
	goarch    string
}

func (s installSetup) uname() string {
	kernel := map[string]string{"linux": "Linux", "darwin": "Darwin"}[s.goos]
	return kernel + " " + s.goarch
}

func runInstall(t *testing.T, args ...string) installRun {
	t.Helper()
	run := installWith(t, installSetup{agent: []byte(recordingAgent), publicURL: "https://am.example.com", goos: "linux", goarch: "amd64"}, args...)
	if run.err != nil {
		t.Fatalf("install %q: %v\n%s", args, run.err, run.output)
	}
	return run
}

func installWith(t *testing.T, setup installSetup, args ...string) installRun {
	t.Helper()
	script, err := install.Render(config.Config{PublicURL: setup.publicURL, Version: "0.3.0"})
	if err != nil {
		t.Fatal(err)
	}
	home, cwd := t.TempDir(), t.TempDir()
	argsFile := filepath.Join(t.TempDir(), "join-args")
	cmd := exec.Command("sh", append([]string{"-s"}, args...)...)
	cmd.Dir = cwd
	cmd.Stdin = strings.NewReader(script)
	cmd.Env = []string{
		"PATH=" + os.Getenv("PATH"),
		"HOME=" + home,
		"AGENTMARK_INSTALL_UNAME=" + setup.uname(),
		"AGENTMARK_DOWNLOAD_BASE=" + fakeRelease(t, setup),
		"AGENTMARK_ARGS_FILE=" + argsFile,
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	out, err := cmd.CombinedOutput()
	run := installRun{output: string(out), cwd: cwd, err: err}
	if recorded, err := os.ReadFile(argsFile); err == nil {
		run.joinArgs = strings.Split(strings.TrimSuffix(string(recorded), "\n"), "\n")
	}
	return run
}

func TestInstallWithANameJoinsWithoutAPrompt(t *testing.T) {
	cases := map[string][]string{
		"one quoted argument": {"BRNO-7K2Q", "Pavel Adamek"},
		"separate words":      {"BRNO-7K2Q", "Pavel", "Adamek"},
	}
	for label, args := range cases {
		t.Run(label, func(t *testing.T) {
			run := runInstall(t, args...)
			want := []string{"join", "--server", "https://am.example.com", "--name", "Pavel Adamek", "BRNO-7K2Q"}
			if strings.Join(run.joinArgs, "|") != strings.Join(want, "|") {
				t.Fatalf("join args %q, want %q\n%s", run.joinArgs, want, run.output)
			}
		})
	}
}

func TestInstallPassesTheNameAsData(t *testing.T) {
	name := `Mary O'Brien $(touch pwned) ; touch pwned2 "x"`
	run := runInstall(t, "BRNO-7K2Q", name)
	if len(run.joinArgs) != 6 || run.joinArgs[4] != name {
		t.Fatalf("join args %q, want the name %q untouched\n%s", run.joinArgs, name, run.output)
	}
	for _, planted := range []string{"pwned", "pwned2"} {
		if _, err := os.Stat(filepath.Join(run.cwd, planted)); err == nil {
			t.Fatalf("the name ran a command that created %s", planted)
		}
	}
}

func TestInstallWithoutATerminalOrNamePrintsTheJoinCommand(t *testing.T) {
	run := runInstall(t, "BRNO-7K2Q")
	if run.joinArgs != nil || !strings.Contains(run.output, "Run: agentmark join --server https://am.example.com BRNO-7K2Q") {
		t.Fatalf("join args %q output:\n%s", run.joinArgs, run.output)
	}
}

func TestInstallKeepsTheCLIWhenTheNamedJoinFails(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("install.sh supports Linux and macOS only")
	}
	agent := buildAgentmark(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/am/version" {
			_, _ = w.Write([]byte(`{"server":"dev","min_cli":"0.0.0"}`))
			return
		}
		w.WriteHeader(http.StatusConflict)
		_, _ = w.Write([]byte(`{"error":"name_taken","message":"someone in this session already joined as \"Tom\". Pick another name."}`))
	}))
	t.Cleanup(server.Close)
	run := installWith(t, installSetup{agent: agent, publicURL: server.URL, goos: runtime.GOOS, goarch: runtime.GOARCH}, "BRNO-7K2Q", "Tom")
	retry := "agentmark join --server " + server.URL + " --name '<your name>' BRNO-7K2Q"
	if run.err == nil || !strings.Contains(run.output, `already joined as "Tom"`) || !strings.Contains(run.output, "agentmark is installed") || !strings.Contains(run.output, retry) {
		t.Fatalf("err=%v output:\n%s", run.err, run.output)
	}
}

func buildAgentmark(t *testing.T) []byte {
	t.Helper()
	binary := filepath.Join(t.TempDir(), "agentmark")
	build := exec.Command("go", "build", "-o", binary, "github.com/Barney241/agentmark/cmd/agentmark")
	build.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build agentmark: %v\n%s", err, out)
	}
	agent, err := os.ReadFile(binary)
	if err != nil {
		t.Fatal(err)
	}
	return agent
}

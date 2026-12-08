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
	"strings"
	"syscall"
	"testing"

	"github.com/Barney241/agentmark/internal/config"
	"github.com/Barney241/agentmark/internal/install"
)

const (
	fakeArchive    = "agentmark_0.3.0_linux_amd64.tar.gz"
	recordingAgent = "#!/bin/sh\nprintf '%s\\n' \"$@\" > \"$AGENTMARK_ARGS_FILE\"\n"
)

func fakeRelease(t *testing.T) string {
	t.Helper()
	var archive bytes.Buffer
	zipped := gzip.NewWriter(&archive)
	tarball := tar.NewWriter(zipped)
	if err := tarball.WriteHeader(&tar.Header{Name: "agentmark", Mode: 0o755, Size: int64(len(recordingAgent))}); err != nil {
		t.Fatal(err)
	}
	if _, err := tarball.Write([]byte(recordingAgent)); err != nil {
		t.Fatal(err)
	}
	if err := tarball.Close(); err != nil {
		t.Fatal(err)
	}
	if err := zipped.Close(); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(archive.Bytes())
	assets := map[string][]byte{
		"/v0.3.0/" + fakeArchive: archive.Bytes(),
		"/v0.3.0/checksums.txt":  []byte(hex.EncodeToString(sum[:]) + "  " + fakeArchive + "\n"),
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
}

func runInstall(t *testing.T, args ...string) installRun {
	t.Helper()
	script, err := install.Render(config.Config{PublicURL: "https://am.example.com", Version: "0.3.0"})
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
		"AGENTMARK_INSTALL_UNAME=Linux x86_64",
		"AGENTMARK_DOWNLOAD_BASE=" + fakeRelease(t),
		"AGENTMARK_ARGS_FILE=" + argsFile,
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("install %q: %v\n%s", args, err, out)
	}
	run := installRun{output: string(out), cwd: cwd}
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

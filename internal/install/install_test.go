package install_test

import (
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Barney241/agentmark/internal/apptest"
	"github.com/Barney241/agentmark/internal/config"
	"github.com/Barney241/agentmark/internal/install"
)

func TestServedScriptBakesServerURLAndRelease(t *testing.T) {
	app := apptest.New(t, apptest.Config(t, map[string]string{
		"AGENTMARK_PUBLIC_URL":  "https://am.example.com/",
		"AGENTMARK_RELEASE_TAG": "v0.3.0",
	}))
	res := app.Do(http.MethodGet, install.Path+"?url=https://evil.example&release=v9.9.9", "", nil)
	if res.Code != http.StatusOK {
		t.Fatalf("status %d: %s", res.Code, res.Body)
	}
	if got := res.Header().Get("Content-Type"); got != install.ContentType {
		t.Fatalf("Content-Type = %q", got)
	}
	body := res.Body.String()
	for _, want := range []string{"AGENTMARK_URL='https://am.example.com'\n", "AGENTMARK_RELEASE='v0.3.0'\n"} {
		if !strings.Contains(body, want) {
			t.Errorf("script lacks %q", want)
		}
	}
	for _, unwanted := range []string{"evil.example", "v9.9.9", "__AGENTMARK_"} {
		if strings.Contains(body, unwanted) {
			t.Errorf("script contains %q", unwanted)
		}
	}
	assertParses(t, body)
}

func TestReleaseResolution(t *testing.T) {
	cases := []struct {
		tag, version, want string
	}{
		{"v0.3.0", "0.2.0", "v0.3.0"},
		{"", "0.3.1", "v0.3.1"},
		{"", "v1.2.3-rc.1", "v1.2.3-rc.1"},
		{"", "dev", install.LatestRelease},
		{"", "0.0.0-SNAPSHOT-abc'1", install.LatestRelease},
		{"v1; rm -rf /", "dev", install.LatestRelease},
		{"", "0.3.1-snapshot", install.LatestRelease},
		{"", "0.3.0-dirty", install.LatestRelease},
		{"v0.3.1-snapshot", "dev", "v0.3.1-snapshot"},
	}
	for _, c := range cases {
		if got := install.Release(config.Config{ReleaseTag: c.tag, Version: c.version}); got != c.want {
			t.Errorf("Release(tag %q, version %q) = %q, want %q", c.tag, c.version, got, c.want)
		}
	}
}

func TestRenderRefusesShellUnsafeURLs(t *testing.T) {
	for _, raw := range []string{
		"https://am.example.com/'$(id)'",
		"https://am.example.com/a b",
		"https://am.example.com/?x=1",
		"https://user@am.example.com",
		"ftp://am.example.com",
		"https://am.example.com/`id`",
		"https://am.example.com/\nid",
	} {
		if _, err := install.Render(config.Config{PublicURL: raw, Version: "0.3.0"}); err == nil {
			t.Errorf("Render accepted %q", raw)
		}
	}
	for _, raw := range []string{"http://localhost:8090", "https://am.example.com/workshop/", "http://10.0.0.5:8090/am"} {
		script, err := install.Render(config.Config{PublicURL: raw, Version: "dev"})
		if err != nil {
			t.Errorf("Render(%q): %v", raw, err)
			continue
		}
		assertParses(t, script)
	}
}

func TestUnsafeServerURLAnswersServerError(t *testing.T) {
	app := apptest.New(t, apptest.Config(t, map[string]string{"AGENTMARK_PUBLIC_URL": "https://am.example.com/a'b"}))
	res := app.Do(http.MethodGet, install.Path, "", nil)
	if res.Code != http.StatusInternalServerError {
		t.Fatalf("status %d", res.Code)
	}
}

func TestPlatformSelection(t *testing.T) {
	script, err := install.Render(config.Config{PublicURL: "https://am.example.com", Version: "0.3.0"})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "install.sh")
	if err := os.WriteFile(path, []byte(script), 0o644); err != nil {
		t.Fatal(err)
	}
	cases := map[string]string{
		"Linux x86_64":      "agentmark_0.3.0_linux_amd64.tar.gz",
		"Linux aarch64":     "agentmark_0.3.0_linux_arm64.tar.gz",
		"Darwin x86_64":     "agentmark_0.3.0_darwin_amd64.tar.gz",
		"Darwin arm64":      "agentmark_0.3.0_darwin_arm64.tar.gz",
		"FreeBSD amd64":     "unsupported platform freebsd/amd64",
		"Linux riscv64":     "unsupported platform linux/riscv64",
		"MINGW64_NT x86_64": "unsupported platform mingw64_nt/amd64",
	}
	for uname, want := range cases {
		cmd := exec.Command("sh", path)
		cmd.Env = []string{
			"PATH=" + os.Getenv("PATH"),
			"HOME=" + t.TempDir(),
			"AGENTMARK_INSTALL_UNAME=" + uname,
			"AGENTMARK_DOWNLOAD_BASE=http://127.0.0.1:1",
		}
		out, _ := cmd.CombinedOutput()
		if !strings.Contains(string(out), want) {
			t.Errorf("%s: output %q lacks %q", uname, out, want)
		}
	}
}

func assertParses(t *testing.T, script string) {
	t.Helper()
	cmd := exec.Command("sh", "-n")
	cmd.Stdin = strings.NewReader(script)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("sh -n: %v: %s", err, out)
	}
}

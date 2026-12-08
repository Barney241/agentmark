package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Barney241/agentmark/internal/cliconfig"
	"github.com/Barney241/agentmark/internal/client"
	"github.com/Barney241/agentmark/internal/registry/clicmd"
	"github.com/Barney241/agentmark/internal/toolchain"
)

func fakeSystem(platform toolchain.Platform, installed map[string]string) toolchain.System {
	return toolchain.System{
		Platform: platform,
		LookPath: func(name string) (string, error) {
			if _, ok := installed[name]; ok {
				return "/fake/bin/" + name, nil
			}
			return "", errors.New("not found")
		},
		Output: func(_ context.Context, path string, _ ...string) ([]byte, error) {
			return []byte(installed[filepath.Base(path)]), nil
		},
	}
}

func TestDoctorPassesWhenEverythingIsInstalled(t *testing.T) {
	home := t.TempDir()
	transcriptFolders = func() []string { return []string{filepath.Join(home, ".claude"), filepath.Join(home, ".claude-hub")} }
	system := fakeSystem(toolchain.Linux, map[string]string{
		"git": "git version 2.47.1", "go": "go version go1.27.2 linux/amd64", "node": "v24.1.0", "corepack": "0.33.0", "claude": "2.0.1",
	})
	var out bytes.Buffer
	list := toolList{heading: "Checking the tools Workshop (BRNO-7K2Q) needs:", requirements: toolchain.NotJoined(), joined: true}
	if err := reportDoctor(&out, list, checkTools(context.Background(), system, list.requirements)); err != nil {
		t.Fatalf("doctor failed: %v\n%s", err, out.String())
	}
	for _, want := range []string{"ok        git 2.47.1", "ok        go 1.27.2", "ok        node 24.1.0", "ok        corepack 0.33.0", "agent     Claude Code found", "logs      " + filepath.Join(home, ".claude") + ", " + filepath.Join(home, ".claude-hub"), "Run `agentmark start` when the organizer says go."} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output lacks %q:\n%s", want, out.String())
		}
	}
	if strings.Contains(out.String(), "How to fix") {
		t.Errorf("no fixes expected:\n%s", out.String())
	}
}

func TestDoctorListsEachProblemWithAFixForThePlatform(t *testing.T) {
	transcriptFolders = func() []string { return nil }
	system := fakeSystem(toolchain.MacOS, map[string]string{"git": "git version 2.39.0", "go": "go version go1.25.0 darwin/arm64"})
	var out bytes.Buffer
	list := toolList{heading: "Not joined yet", requirements: toolchain.NotJoined()}
	err := reportDoctor(&out, list, checkTools(context.Background(), system, list.requirements))
	if err == nil || err.Error() != "3 of 4 tools missing or too old" {
		t.Fatalf("doctor error %v\n%s", err, out.String())
	}
	for _, want := range []string{
		"too old   go 1.25.0 (needs 1.27 or newer)",
		"missing   node (needs 22.13 or newer)",
		"missing   corepack",
		"no Claude Code, Codex or Cursor command found",
		"How to fix on macOS:",
		"brew install go",
		"brew install node@24",
		"corepack enable",
		"Fix these, then run `agentmark doctor` again.",
		"logs      no Claude Code, Codex or Cursor session folders found",
		"agentmark submit --transcripts <dir> or AGENTMARK_TRANSCRIPT_DIRS",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output lacks %q:\n%s", want, out.String())
		}
	}
}

func TestDoctorOnLinuxWarnsThatDistroGoIsOftenTooOld(t *testing.T) {
	system := fakeSystem(toolchain.Linux, map[string]string{"git": "git version 2.47.1"})
	var out bytes.Buffer
	list := toolList{heading: "Not joined yet", requirements: toolchain.NotJoined()}
	if err := reportDoctor(&out, list, checkTools(context.Background(), system, list.requirements)); err == nil {
		t.Fatal("missing tools must fail doctor")
	}
	for _, want := range []string{"How to fix on Linux:", "go.dev/dl", toolchain.DistroCaveat} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output lacks %q:\n%s", want, out.String())
		}
	}
}

func TestDoctorOnNixOSGivesOneNixShellForEverythingMissing(t *testing.T) {
	system := fakeSystem(toolchain.NixOS, map[string]string{"git": "git version 2.47.1"})
	var out bytes.Buffer
	list := toolList{heading: "Not joined yet", requirements: toolchain.NotJoined()}
	if err := reportDoctor(&out, list, checkTools(context.Background(), system, list.requirements)); err == nil {
		t.Fatal("missing tools must fail doctor")
	}
	for _, want := range []string{
		"How to fix on NixOS:",
		"nix shell nixpkgs#go nixpkgs#nodejs_24 nixpkgs#corepack_24",
		"with pkgs; [ go nodejs_24 corepack_24 ]",
		"corepack enable cannot write into the Nix store",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output lacks %q:\n%s", want, out.String())
		}
	}
	for _, unwanted := range []string{"go.dev/dl", "brew install", "sudo"} {
		if strings.Contains(out.String(), unwanted) {
			t.Errorf("NixOS output mentions %q:\n%s", unwanted, out.String())
		}
	}
}

func sampleStart(now time.Time) client.StartResult {
	return client.StartResult{
		ServerNow: now,
		Session:   client.Session{Code: "BRNO-7K2Q"},
		Run:       client.Run{Deadline: now.Add(90 * time.Minute), ReportURL: "https://am.example/r/abc"},
		Tasks: []client.StartTask{
			{Position: 1, TaskID: "hello-api", Title: "Hello API", Tier: "warmup", Minutes: 20},
			{Position: 2, TaskID: "login-rate-limit", Title: "Rate limit logins"},
		},
	}
}

func TestStartGuideNamesTheFoldersAndHowToHandIn(t *testing.T) {
	now := time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC)
	dir := t.TempDir()
	g := newStartGuide(now, sampleStart(now), dir)
	text := g.terminal()
	for _, want := range []string{
		"What to do now",
		"1. cd " + dir,
		"1-hello-api  Hello API (warmup, 20 min)",
		"2-login-rate-limit  Rate limit logins",
		"agentmark-BRNO-7K2Q/<n>-<task>",
		"`agentmark submit`",
		"no remote",
		"4. Deadline 10:30:00 (1h30m left)",
		"Your report: https://am.example/r/abc",
		filepath.Join(dir, startHereFile),
	} {
		if !strings.Contains(text, want) {
			t.Errorf("guide lacks %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "<CODE>") {
		t.Errorf("guide leaks the placeholder:\n%s", text)
	}
	if err := g.save(); err != nil {
		t.Fatal(err)
	}
	if err := g.save(); err != nil {
		t.Fatalf("saving twice must overwrite: %v", err)
	}
	saved, err := os.ReadFile(filepath.Join(dir, startHereFile))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"# What to do now", "`1-hello-api`: Hello API", "## Hand in each task", "https://am.example/r/abc"} {
		if !strings.Contains(string(saved), want) {
			t.Errorf("START_HERE.md lacks %q:\n%s", want, saved)
		}
	}
}

func statusWith(tasks ...client.StatusTask) client.Status {
	now := time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC)
	return client.Status{ServerNow: now, Deadline: now.Add(45 * time.Minute), RunStatus: "running", ReportURL: "https://am.example/r/abc", Tasks: tasks}
}

func folderOf(task client.StatusTask) string {
	return "agentmark-BRNO-7K2Q/" + client.TaskDirName(task.Position, task.TaskID)
}

func TestStatusEndsWithTheNextUsefulAction(t *testing.T) {
	first := client.StatusTask{Position: 1, TaskID: "hello-api", Title: "Hello API", Status: "submitted"}
	second := client.StatusTask{Position: 2, TaskID: "login-rate-limit", Title: "Rate limit logins", Status: "started"}
	cases := map[string]struct {
		status client.Status
		want   string
	}{
		"open task":     {statusWith(first, second), "Next: open agentmark-BRNO-7K2Q/2-login-rate-limit in your agent and work on Rate limit logins, then run `agentmark submit` inside that folder."},
		"setting up":    {func() client.Status { s := statusWith(second); s.SettingUp = true; return s }(), "Next: wait for setup to finish"},
		"all handed in": {statusWith(first), "Next: all your tasks are handed in. Your report: https://am.example/r/abc"},
		"time up":       {func() client.Status { s := statusWith(first, second); s.Deadline = s.ServerNow; return s }(), "Next: time is up. Your report: https://am.example/r/abc"},
	}
	for name, tc := range cases {
		if got := nextAction(tc.status, folderOf); !strings.HasPrefix(got, tc.want) {
			t.Errorf("%s: got %q, want prefix %q", name, got, tc.want)
		}
	}
}

func TestSubmitSaysWhatIsLeft(t *testing.T) {
	done := client.StatusTask{Position: 1, TaskID: "hello-api", Status: "submitted"}
	open := client.StatusTask{Position: 2, TaskID: "login-rate-limit", Title: "Rate limit logins", Status: "started"}
	if got := afterSubmit(statusWith(done, open), folderOf); !strings.HasPrefix(got, "1 task left, 45m00s of time. Next: open agentmark-BRNO-7K2Q/2-login-rate-limit") {
		t.Errorf("one left: %q", got)
	}
	if got := afterSubmit(statusWith(done), folderOf); got != "That was your last task. Next: all your tasks are handed in. Your report: https://am.example/r/abc" {
		t.Errorf("last task: %q", got)
	}
	timeUp := statusWith(done, open)
	timeUp.Deadline = timeUp.ServerNow
	if got := afterSubmit(timeUp, folderOf); got != "Next: time is up. Your report: https://am.example/r/abc" {
		t.Errorf("time up: %q", got)
	}
}

func TestNextStepsUseTheFolderStartRemembered(t *testing.T) {
	sessionDir := filepath.Join(t.TempDir(), "elsewhere", "agentmark-BRNO-7K2Q")
	if err := os.MkdirAll(filepath.Join(sessionDir, "2-login-rate-limit"), 0o755); err != nil {
		t.Fatal(err)
	}
	task := client.StatusTask{Position: 2, TaskID: "login-rate-limit"}
	cwd := t.TempDir()
	remembered := folderFinder(context.Background(), cwd, &cliconfig.Config{SessionCode: "BRNO-7K2Q", SessionDir: sessionDir})
	if got := remembered(task); got != filepath.Join(sessionDir, "2-login-rate-limit") {
		t.Errorf("remembered folder: %q", got)
	}
	otherSession := folderFinder(context.Background(), cwd, &cliconfig.Config{SessionCode: "LYON-2X4P", SessionDir: sessionDir})
	if got := otherSession(task); got != filepath.Join("agentmark-LYON-2X4P", "2-login-rate-limit") {
		t.Errorf("a folder from another session must be ignored: %q", got)
	}
}

func TestDoctorSurfacesConfigErrorsOtherThanNotJoined(t *testing.T) {
	notJoined := doctorList(context.Background(), &clicmd.Env{Config: &cliconfig.Config{}})
	if !strings.HasPrefix(notJoined.heading, "Not joined yet") {
		t.Errorf("not joined heading: %q", notJoined.heading)
	}
	noServer := doctorList(context.Background(), &clicmd.Env{Config: &cliconfig.Config{DeviceToken: "token"}})
	if !strings.Contains(noServer.heading, "Could not use your agentmark config (no server configured") {
		t.Errorf("config error heading: %q", noServer.heading)
	}
}

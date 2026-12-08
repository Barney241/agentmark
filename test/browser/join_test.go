//go:build dev

package browser

import (
	"context"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"

	"github.com/Barney241/agentmark/internal/web/devseed"
)

const fillJoinName = `(() => {
  const input = document.querySelector("#join-name");
  input.value = "Ada L.";
  input.dispatchEvent(new Event("input", { bubbles: true }));
})()`

type joinCommands struct {
	Install string `json:"install"`
	Join    string `json:"join"`
	Path    string `json:"path"`
}

const readJoinCommands = `({
  install: document.querySelector("[data-install-command]").textContent,
  join: document.querySelector("[data-join-command]").textContent,
  path: window.location.pathname,
})`

func TestJoinPageQuotesTheNameForTheShell(t *testing.T) {
	cases := []struct{ typed, want, quoted string }{
		{typed: `Mary  O'Brien "$(touch pwned)"`, want: `Mary O'Brien "$(touch pwned)"`, quoted: `'Mary O'\''Brien "$(touch pwned)"'`},
		{typed: "Tomáš Novák", want: "Tomáš Novák", quoted: "'Tomáš Novák'"},
	}
	for _, c := range cases {
		t.Run(c.want, func(t *testing.T) {
			s := startSite(t)
			got := typeJoinName(t, s, c.typed)
			pair := pairCodeIn(t, got.Install)
			if wantInstall := "curl -fsSL " + s.server.URL + "/install.sh | AGENTMARK_PAIR=" + pair + " sh -s " + devseed.WorkshopCode + " " + c.quoted; got.Install != wantInstall {
				t.Errorf("install command\n got %s\nwant %s", got.Install, wantInstall)
			}
			if wantJoin := "agentmark join --server " + s.server.URL + " --pair " + pair + " --name " + c.quoted + " " + devseed.WorkshopCode; got.Join != wantJoin {
				t.Errorf("join command\n got %s\nwant %s", got.Join, wantJoin)
			}
			if got.Path != "/join/"+devseed.WorkshopCode {
				t.Errorf("address bar shows %s, want the code in the path", got.Path)
			}
			if parsed := shellWords(t, strings.TrimPrefix(got.Join, "agentmark join ")); len(parsed) != 7 || parsed[5] != c.want {
				t.Errorf("a shell reads the join command as %q, want the name %q as one argument", parsed, c.want)
			}
		})
	}
}

func typeJoinName(t *testing.T, s *site, name string) joinCommands {
	t.Helper()
	return typeJoinNameIn(t, newBrowser(t), s, name)
}

func typeJoinNameIn(t *testing.T, ctx context.Context, s *site, name string) joinCommands {
	t.Helper()
	limited, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	if err := chromedp.Do(limited,
		viewport(1280, 900, false),
		chromedp.Navigate(s.server.URL+"/join"),
		chromedp.WaitVisible(`#join-code`),
		chromedp.SendKeys(`#join-code`, strings.ToLower(devseed.WorkshopCode)),
		chromedp.WaitVisible(`.join-status-ok`),
		chromedp.SendKeys(`#join-name`, name),
		chromedp.WaitVisible(`[data-join-result]`),
		chromedp.Poll[chromedp.Void](commandsCarryPairCode, chromedp.WithPollingTimeout(10*time.Second)),
	); err != nil {
		t.Fatal(err)
	}
	got, err := chromedp.Run(ctx, chromedp.Evaluate[joinCommands](readJoinCommands))
	if err != nil {
		t.Fatal(err)
	}
	return got
}

const commandsCarryPairCode = `document.querySelector("[data-install-command]").textContent.includes("AGENTMARK_PAIR=amp_")`

var pairCodePattern = regexp.MustCompile(`AGENTMARK_PAIR=(amp_[a-z2-7]+) `)

func pairCodeIn(t *testing.T, install string) string {
	t.Helper()
	match := pairCodePattern.FindStringSubmatch(install)
	if match == nil {
		t.Fatalf("install command %q carries no pair code", install)
	}
	return match[1]
}

func shellWords(t *testing.T, args string) []string {
	t.Helper()
	dir := t.TempDir()
	cmd := exec.Command("sh", "-c", `for arg in `+args+`; do printf '%s\n' "$arg"; done`)
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("sh: %v", err)
	}
	if planted, _ := exec.Command("ls", "-A", dir).Output(); len(planted) > 0 {
		t.Fatalf("the shell ran part of the name: %s", planted)
	}
	return strings.Split(strings.TrimSuffix(string(out), "\n"), "\n")
}

func TestJoinPageSaysWhenTheCodeIsUnknown(t *testing.T) {
	s := startSite(t)
	ctx := newBrowser(t)
	limited, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	if err := chromedp.Do(limited,
		viewport(1280, 900, false),
		chromedp.Navigate(s.server.URL+"/join/NOPE-0000"),
		chromedp.WaitVisible(`.join-status-bad`),
		chromedp.SendKeys(`#join-name`, "Ada L."),
		settle(),
	); err != nil {
		t.Fatal(err)
	}
	status, err := chromedp.Run(ctx, chromedp.Evaluate[string](`document.querySelector("[data-code-status]").textContent`))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(status, "We can’t find that code") {
		t.Errorf("status says %q", status)
	}
	hidden, err := chromedp.Run(ctx, chromedp.Evaluate[bool](`document.querySelector("[data-join-result]").hidden`))
	if err != nil {
		t.Fatal(err)
	}
	if !hidden {
		t.Error("the join command shows for a code that does not exist")
	}
}

func TestJoinPageWaitsForAStoppedSessionToReopen(t *testing.T) {
	s := startSite(t)
	workshop := setWorkshopStatus(t, s, "stopped")
	ctx := newBrowser(t)
	limited, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	if err := chromedp.Do(limited,
		viewport(1280, 900, false),
		chromedp.Navigate(s.server.URL+"/join/"+devseed.WorkshopCode),
		chromedp.WaitVisible(`.join-status-warn`),
		chromedp.SendKeys(`#join-name`, "Ada L."),
		settle(),
	); err != nil {
		t.Fatal(err)
	}
	hidden, err := chromedp.Run(ctx, chromedp.Evaluate[bool](`document.querySelector("[data-join-result]").hidden`))
	if err != nil {
		t.Fatal(err)
	}
	if !hidden {
		t.Error("the join command shows while the session is stopped")
	}
	workshop.Set("status", "open")
	if err := s.app.Save(workshop); err != nil {
		t.Fatal(err)
	}
	if err := chromedp.Do(limited, chromedp.WaitVisible(`[data-join-result]`), chromedp.WaitVisible(`.join-status-ok`)); err != nil {
		t.Fatalf("the command never appeared after the session reopened: %v", err)
	}
}

func setWorkshopStatus(t *testing.T, s *site, status string) *core.Record {
	t.Helper()
	workshop, err := s.app.FindFirstRecordByFilter("sessions", "code = {:code}", dbx.Params{"code": devseed.WorkshopCode})
	if err != nil {
		t.Fatal(err)
	}
	workshop.Set("status", status)
	if err := s.app.Save(workshop); err != nil {
		t.Fatal(err)
	}
	return workshop
}

func TestLandingContinueOpensTheJoinPage(t *testing.T) {
	s := startSite(t)
	ctx := newBrowser(t)
	limited, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	if err := chromedp.Do(limited,
		viewport(1280, 900, false),
		chromedp.Navigate(s.server.URL+"/"),
		chromedp.WaitVisible(`#join-code`),
		chromedp.SendKeys(`#join-code`, strings.ToLower(devseed.WorkshopCode)+"\r"),
		chromedp.WaitVisible(`.join-status-ok`),
	); err != nil {
		t.Fatal(err)
	}
	path, err := chromedp.Run(ctx, chromedp.Evaluate[string](`window.location.pathname`))
	if err != nil {
		t.Fatal(err)
	}
	if path != "/join/"+devseed.WorkshopCode {
		t.Errorf("Continue opened %s", path)
	}
	focused, err := chromedp.Run(ctx, chromedp.Evaluate[string](`document.activeElement.id`))
	if err != nil {
		t.Fatal(err)
	}
	if focused != "join-name" {
		t.Errorf("focus is on %q, want the name field", focused)
	}
}

type joinGuide struct {
	Steps    []string `json:"steps"`
	Intro    string   `json:"intro"`
	Tools    []string `json:"tools"`
	Pressed  string   `json:"pressed"`
	Fixes    string   `json:"fixes"`
	Nix      string   `json:"nix"`
	Overflow int      `json:"overflow"`
}

const readJoinGuide = `({
  steps: Array.from(document.querySelectorAll(".guide-step .guide-title")).map((el) => el.textContent.replace(/^\d+/, "").trim()),
  intro: document.querySelector("[data-requirements-intro]").textContent,
  tools: Array.from(document.querySelectorAll(".req-item")).map((el) => el.dataset.tool),
  pressed: document.querySelector("[data-os][aria-pressed=true]").dataset.os,
  fixes: document.querySelector("[data-requirements]").innerText,
  nix: document.querySelector("[data-requirements-nix]").hidden ? "" : document.querySelector("[data-requirements-nix]").innerText,
  overflow: document.documentElement.scrollWidth - document.documentElement.clientWidth,
})`

func readGuide(t *testing.T, ctx context.Context) joinGuide {
	t.Helper()
	got, err := chromedp.Run(ctx, chromedp.Evaluate[joinGuide](readJoinGuide))
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestJoinPageWalksThroughTheStepsWithTheSessionsTools(t *testing.T) {
	s := startSite(t)
	ctx := newBrowser(t)
	limited, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if err := chromedp.Do(limited,
		viewport(375, 800, false),
		chromedp.Navigate(s.server.URL+"/join/"+devseed.WorkshopCode),
		chromedp.WaitVisible(`.join-status-ok`),
		chromedp.WaitVisible(`.req-item`),
		settle(),
	); err != nil {
		t.Fatal(err)
	}
	got := readGuide(t, ctx)
	wantSteps := []string{"Get your tools ready", "Install and join", "Start when the organizer says go", "Work on each task with your agent", "Submit each task", "See your result"}
	if strings.Join(got.Steps, "|") != strings.Join(wantSteps, "|") {
		t.Errorf("steps %q, want %q", got.Steps, wantSteps)
	}
	if got.Intro != "This session needs:" {
		t.Errorf("requirements intro %q, want the session's list", got.Intro)
	}
	if strings.Join(got.Tools, ",") != "git,go,node,corepack" {
		t.Errorf("tools %v, want git, go, node, corepack", got.Tools)
	}
	if got.Pressed != "linux" || !strings.Contains(got.Fixes, "go.dev/dl") {
		t.Errorf("a Linux browser shows %s fixes:\n%s", got.Pressed, got.Fixes)
	}
	if got.Overflow > 0 {
		t.Errorf("the page scrolls sideways by %dpx at 375px", got.Overflow)
	}
	if err := chromedp.Do(limited, chromedp.Click(`[data-os="macos"]`), settle()); err != nil {
		t.Fatal(err)
	}
	got = readGuide(t, ctx)
	if got.Pressed != "macos" || !strings.Contains(got.Fixes, "brew install go") || !strings.Contains(got.Fixes, "brew install node@24") {
		t.Errorf("after choosing macOS, %s fixes:\n%s", got.Pressed, got.Fixes)
	}
	if got.Nix != "" {
		t.Errorf("macOS shows the Nix setup:\n%s", got.Nix)
	}
	if err := chromedp.Do(limited, chromedp.Click(`[data-os="nixos"]`), settle()); err != nil {
		t.Fatal(err)
	}
	got = readGuide(t, ctx)
	if got.Pressed != "nixos" || !strings.Contains(got.Nix, "nix shell nixpkgs#git nixpkgs#go nixpkgs#nodejs_24 nixpkgs#corepack_24") || !strings.Contains(got.Nix, "with pkgs; [ git go nodejs_24 corepack_24 ]") {
		t.Errorf("after choosing NixOS, %s Nix setup:\n%s", got.Pressed, got.Nix)
	}
	if !strings.Contains(got.Fixes, "nixpkgs as go") || strings.Contains(got.Fixes, "brew") || strings.Contains(got.Fixes, "go.dev/dl") {
		t.Errorf("NixOS fixes:\n%s", got.Fixes)
	}
	if got.Overflow > 0 {
		t.Errorf("the NixOS setup scrolls sideways by %dpx at 375px", got.Overflow)
	}
	if err := chromedp.Do(limited, chromedp.SendKeys(`#join-name`, "Ada L."), chromedp.WaitVisible(`[data-join-result]`), settle()); err != nil {
		t.Fatal(err)
	}
	got = readGuide(t, ctx)
	if got.Overflow > 0 {
		t.Errorf("with the commands shown the page scrolls sideways by %dpx at 375px", got.Overflow)
	}
	waiting, err := chromedp.Run(ctx, chromedp.Evaluate[bool](`document.querySelector("[data-join-waiting]").hidden`))
	if err != nil {
		t.Fatal(err)
	}
	if !waiting {
		t.Error("the waiting note stays next to the join command")
	}
}

func TestJoinPageWithoutACodeShowsTheUsualTools(t *testing.T) {
	s := startSite(t)
	ctx := newBrowser(t)
	limited, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	if err := chromedp.Do(limited,
		viewport(1280, 900, true),
		chromedp.Navigate(s.server.URL+"/join"),
		chromedp.WaitVisible(`.req-item`),
		settle(),
	); err != nil {
		t.Fatal(err)
	}
	got := readGuide(t, ctx)
	if got.Intro != "The tools agentmark tasks usually need:" || len(got.Tools) == 0 || got.Tools[0] != "git" {
		t.Errorf("without a code the page shows %q %v", got.Intro, got.Tools)
	}
}

type nextPanel struct {
	Hidden   bool     `json:"hidden"`
	Clock    string   `json:"clock"`
	Tasks    []string `json:"tasks"`
	Overflow int      `json:"overflow"`
}

const readNextPanel = `({
  hidden: document.querySelector("[data-next-panel]").hidden,
  clock: document.querySelector("[data-next-clock]").textContent,
  tasks: Array.from(document.querySelectorAll(".next-task")).map((el) => el.innerText.replace(/\s+/g, " ")),
  overflow: document.documentElement.scrollWidth - document.documentElement.clientWidth,
})`

func TestRunningReportSaysWhatToDoNow(t *testing.T) {
	s := startSite(t)
	run, err := s.app.FindRecordById("runs", s.seed.Runs["Ada L."])
	if err != nil {
		t.Fatal(err)
	}
	run.Set("status", "running")
	if err := s.app.Save(run); err != nil {
		t.Fatal(err)
	}
	last, err := s.app.FindRecordById("assignment_tasks", s.seed.Assignment["Ada L."][2])
	if err != nil {
		t.Fatal(err)
	}
	last.Set("status", "started")
	if err := s.app.Save(last); err != nil {
		t.Fatal(err)
	}
	ctx := newBrowser(t)
	signInAs(t, ctx, s, "Ada L.")
	limited, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if err := chromedp.Do(limited,
		viewport(375, 800, false),
		chromedp.Navigate(s.server.URL+"/r/"+devseed.AdaReportSlug),
		chromedp.WaitVisible(`.next-task`),
		chromedp.WaitVisible(`.tcard`),
		settle(),
	); err != nil {
		t.Fatal(err)
	}
	got, err := chromedp.Run(ctx, chromedp.Evaluate[nextPanel](readNextPanel))
	if err != nil {
		t.Fatal(err)
	}
	if got.Hidden || !strings.HasPrefix(got.Clock, "Time left: ") {
		t.Errorf("panel hidden=%v clock %q", got.Hidden, got.Clock)
	}
	if !slices.ContainsFunc(got.Tasks, func(task string) bool { return strings.Contains(task, "Not submitted yet") }) {
		t.Errorf("no open task listed: %q", got.Tasks)
	}
	if !slices.ContainsFunc(got.Tasks, func(task string) bool { return strings.HasPrefix(task, "1-") }) {
		t.Errorf("tasks are not named by folder: %q", got.Tasks)
	}
	if got.Overflow > 0 {
		t.Errorf("the report scrolls sideways by %dpx at 375px", got.Overflow)
	}
	for _, dark := range []bool{false, true} {
		if err := chromedp.Do(limited, viewport(375, 800, dark), settle()); err != nil {
			t.Fatal(err)
		}
		violations, err := runAxe(ctx)
		if err != nil {
			t.Fatalf("axe: %v", err)
		}
		if len(violations) > 0 {
			t.Errorf("dark=%v: %d axe violations:%s", dark, len(violations), describe(violations))
		}
	}
}

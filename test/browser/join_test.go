//go:build dev

package browser

import (
	"context"
	"os/exec"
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
			if wantInstall := "curl -fsSL " + s.server.URL + "/install.sh | sh -s " + devseed.WorkshopCode + " " + c.quoted; got.Install != wantInstall {
				t.Errorf("install command\n got %s\nwant %s", got.Install, wantInstall)
			}
			if wantJoin := "agentmark join --server " + s.server.URL + " --name " + c.quoted + " " + devseed.WorkshopCode; got.Join != wantJoin {
				t.Errorf("join command\n got %s\nwant %s", got.Join, wantJoin)
			}
			if got.Path != "/join/"+devseed.WorkshopCode {
				t.Errorf("address bar shows %s, want the code in the path", got.Path)
			}
			if parsed := shellWords(t, strings.TrimPrefix(got.Join, "agentmark join ")); len(parsed) != 5 || parsed[3] != c.want {
				t.Errorf("a shell reads the join command as %q, want the name %q as one argument", parsed, c.want)
			}
		})
	}
}

func typeJoinName(t *testing.T, s *site, name string) joinCommands {
	t.Helper()
	ctx := newBrowser(t)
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
	); err != nil {
		t.Fatal(err)
	}
	got, err := chromedp.Run(ctx, chromedp.Evaluate[joinCommands](readJoinCommands))
	if err != nil {
		t.Fatal(err)
	}
	return got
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

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const (
	testSigninURL = "https://agentmark.example/signin/ams_test-link-value"
	livePair      = "amp_abcdefgh"
	stalePair     = "amp_expiredcode"
)

var testOpenedAt = time.Date(2026, 12, 8, 13, 5, 0, 0, time.UTC)

type webServer struct {
	*httptest.Server
	pairs     []string
	signouts  int
	joins     []map[string]string
	nameTaken bool
}

func pairedBody(pair string) map[string]any {
	if pair != livePair && pair != "amp_fromenvironment" {
		return map[string]any{"paired": false}
	}
	return map[string]any{"paired": true, "paired_browser": map[string]any{"opened_at": testOpenedAt, "browser": "Firefox on Linux"}}
}

func newWebServer(t *testing.T) *webServer {
	t.Helper()
	server := &webServer{}
	server.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/am/version":
			_, _ = w.Write([]byte(`{"server":"dev","min_cli":"0.0.0"}`))
		case r.URL.Path == "/api/am/session" && r.Method == http.MethodGet:
			_, _ = w.Write([]byte(`{"session":{"code":"BRNO-7K2Q"},"participant":{"display_name":"Ada L."}}`))
		case r.URL.Path == "/api/am/session" && r.Method == http.MethodPost:
			var body map[string]string
			_ = json.NewDecoder(r.Body).Decode(&body)
			switch {
			case body["signout"] == "all":
				server.signouts++
				_ = json.NewEncoder(w).Encode(map[string]any{"signed_out": 2})
			case body["pair"] != "":
				server.pairs = append(server.pairs, body["pair"])
				_ = json.NewEncoder(w).Encode(pairedBody(body["pair"]))
			default:
				_ = json.NewEncoder(w).Encode(map[string]any{"signin_url": testSigninURL})
			}
		case r.URL.Path == "/api/am/join":
			var body map[string]string
			_ = json.NewDecoder(r.Body).Decode(&body)
			server.joins = append(server.joins, body)
			if server.nameTaken {
				w.WriteHeader(http.StatusConflict)
				_ = json.NewEncoder(w).Encode(map[string]string{"error": "name_taken", "message": "Someone in this session already uses that name."})
				return
			}
			reply := pairedBody(body["pair"])
			reply["device_token"], reply["participant"], reply["session"] = "amd_new", map[string]string{"display_name": body["name"]}, map[string]string{"code": body["code"]}
			_ = json.NewEncoder(w).Encode(reply)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusTeapot)
		}
	}))
	t.Cleanup(server.Close)
	return server
}

func runWithConfig(t *testing.T, saved map[string]string, args ...string) (int, string, string) {
	t.Helper()
	config := filepath.Join(t.TempDir(), "config.json")
	if saved != nil {
		raw, _ := json.Marshal(saved)
		if err := os.WriteFile(config, raw, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var stdout, stderr bytes.Buffer
	code := run(context.Background(), append([]string{"--config", config}, args...), strings.NewReader(""), &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

func joinedConfig(server *webServer) map[string]string {
	return map[string]string{"server": server.URL, "device_token": "amd_x", "session_code": "BRNO-7K2Q"}
}

func withLauncher(t *testing.T, launcher browserLauncher) *[]string {
	t.Helper()
	opened := &[]string{}
	restore := launchBrowser
	launchBrowser = func(url string) error {
		*opened = append(*opened, url)
		return launcher(url)
	}
	t.Cleanup(func() { launchBrowser = restore })
	return opened
}

func withEnv(t *testing.T, values map[string]string) {
	t.Helper()
	restore := getenv
	getenv = func(key string) string { return values[key] }
	t.Cleanup(func() { getenv = restore })
}

func TestOpenLaunchesTheBrowserWithoutPrintingTheLink(t *testing.T) {
	server := newWebServer(t)
	opened := withLauncher(t, func(string) error { return nil })
	code, stdout, stderr := runWithConfig(t, joinedConfig(server), "open")
	if code != 0 || len(*opened) != 1 || (*opened)[0] != testSigninURL {
		t.Fatalf("code=%d opened=%v stderr=%q", code, *opened, stderr)
	}
	if strings.Contains(stdout, "ams_") || !strings.Contains(stdout, "agentmark open --print") {
		t.Fatalf("stdout=%q", stdout)
	}
}

func TestOpenPrintsTheLinkWhenNoBrowserStarts(t *testing.T) {
	server := newWebServer(t)
	withLauncher(t, func(string) error { return errNoBrowser })
	code, stdout, _ := runWithConfig(t, joinedConfig(server), "open")
	if code != 0 || !strings.Contains(stdout, "Open your session in the browser: "+testSigninURL) || !strings.Contains(stdout, "works once") {
		t.Fatalf("code=%d stdout=%q", code, stdout)
	}
}

func TestOpenPrintOnlyNeverLaunches(t *testing.T) {
	server := newWebServer(t)
	opened := withLauncher(t, func(string) error { return errors.New("must not run") })
	code, stdout, _ := runWithConfig(t, joinedConfig(server), "open", "--print")
	if code != 0 || len(*opened) != 0 || !strings.Contains(stdout, testSigninURL) {
		t.Fatalf("code=%d opened=%v stdout=%q", code, *opened, stdout)
	}
}

func TestOpenNeedsAJoinFirst(t *testing.T) {
	code, _, stderr := runWithConfig(t, nil, "open")
	if code == 0 || !strings.Contains(stderr, "agentmark join --server URL CODE") {
		t.Fatalf("code=%d stderr=%q", code, stderr)
	}
}

func TestJoinSendsThePairCodeAndPrintsTheBrowserLink(t *testing.T) {
	server := newWebServer(t)
	code, stdout, stderr := runWithConfig(t, nil, "join", "--server", server.URL, "--pair", livePair, "--name", "Grace", "BRNO-7K2Q")
	if code != 0 || len(server.joins) != 1 || server.joins[0]["pair"] != livePair {
		t.Fatalf("code=%d joins=%v stderr=%q", code, server.joins, stderr)
	}
	opened := testOpenedAt.Local().Format("15:04")
	want := "Signed in the browser that showed you this command (opened " + opened + ", Firefox on Linux). If that wasn't your browser, run `agentmark signout --all`."
	if !strings.Contains(stdout, "Open your session in the browser: "+testSigninURL) || !strings.Contains(stdout, want) {
		t.Fatalf("stdout=%q", stdout)
	}
}

func TestJoinWithAStalePairCodeSaysSo(t *testing.T) {
	server := newWebServer(t)
	code, stdout, stderr := runWithConfig(t, nil, "join", "--server", server.URL, "--pair", stalePair, "--name", "Grace", "BRNO-7K2Q")
	if code != 0 || !strings.Contains(stdout, pairExpiredLine) || strings.Contains(stdout, "Signed in the browser") {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
}

func TestNameTakenRetryKeepsThePairCode(t *testing.T) {
	server := newWebServer(t)
	server.nameTaken = true
	code, _, stderr := runWithConfig(t, nil, "join", "--server", server.URL, "--pair", livePair, "--name", "Grace", "BRNO-7K2Q")
	want := "agentmark join --server " + server.URL + " --pair " + livePair + " --name '<your name>' BRNO-7K2Q"
	if code == 0 || !strings.Contains(stderr, "already uses that name") || !strings.Contains(stderr, want) {
		t.Fatalf("code=%d stderr=%q", code, stderr)
	}
}

func TestNameTakenRetryWithoutPairCode(t *testing.T) {
	withEnv(t, map[string]string{})
	server := newWebServer(t)
	server.nameTaken = true
	_, _, stderr := runWithConfig(t, nil, "join", "--server", server.URL, "--name", "Grace", "BRNO-7K2Q")
	if !strings.Contains(stderr, "agentmark join --server "+server.URL+" --name '<your name>' BRNO-7K2Q") || strings.Contains(stderr, "--pair") {
		t.Fatalf("stderr=%q", stderr)
	}
}

func TestJoinTakesThePairCodeFromTheInstallerEnvironment(t *testing.T) {
	withEnv(t, map[string]string{pairEnv: "amp_fromenvironment"})
	server := newWebServer(t)
	if code, _, stderr := runWithConfig(t, nil, "join", "--server", server.URL, "--name", "Grace", "BRNO-7K2Q"); code != 0 {
		t.Fatal(stderr)
	}
	if server.joins[0]["pair"] != "amp_fromenvironment" {
		t.Fatalf("join body %v", server.joins[0])
	}
}

func TestJoinWithoutPairCodeSendsNone(t *testing.T) {
	withEnv(t, map[string]string{})
	server := newWebServer(t)
	if code, _, stderr := runWithConfig(t, nil, "join", "--server", server.URL, "--name", "Grace", "BRNO-7K2Q"); code != 0 {
		t.Fatal(stderr)
	}
	if _, sent := server.joins[0]["pair"]; sent {
		t.Fatalf("join body %v", server.joins[0])
	}
}

func TestJoinAgainDoesNotPairSilently(t *testing.T) {
	server := newWebServer(t)
	code, stdout, stderr := runWithConfig(t, joinedConfig(server), "join", "--server", server.URL, "--pair", livePair, "BRNO-7K2Q")
	if code != 0 || !strings.Contains(stdout, "Already joined as Ada L.") || !strings.Contains(stdout, "agentmark open --pair "+livePair) {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	if len(server.pairs) != 0 || strings.Contains(stdout, "Signed in the browser") {
		t.Fatalf("an already-joined device paired without asking: pairs %v, stdout %q", server.pairs, stdout)
	}
}

func TestOpenWithPairSignsThatBrowserIn(t *testing.T) {
	server := newWebServer(t)
	opened := withLauncher(t, func(string) error { return errors.New("must not run") })
	code, stdout, stderr := runWithConfig(t, joinedConfig(server), "open", "--pair", livePair)
	if code != 0 || len(server.pairs) != 1 || server.pairs[0] != livePair || len(*opened) != 0 {
		t.Fatalf("code=%d pairs=%v opened=%v stderr=%q", code, server.pairs, *opened, stderr)
	}
	if !strings.Contains(stdout, "Signed in the browser that showed you this command") || !strings.Contains(stdout, "Firefox on Linux") {
		t.Fatalf("stdout=%q", stdout)
	}
}

func TestOpenWithAStalePairSaysSo(t *testing.T) {
	server := newWebServer(t)
	code, stdout, _ := runWithConfig(t, joinedConfig(server), "open", "--pair", stalePair)
	if code != 0 || !strings.Contains(stdout, pairExpiredLine) {
		t.Fatalf("code=%d stdout=%q", code, stdout)
	}
}

func TestSignoutAllEndsEveryBrowserSession(t *testing.T) {
	server := newWebServer(t)
	code, stdout, stderr := runWithConfig(t, joinedConfig(server), "signout", "--all")
	if code != 0 || server.signouts != 1 || !strings.Contains(stdout, "Signed out 2 browser sessions") {
		t.Fatalf("code=%d signouts=%d stdout=%q stderr=%q", code, server.signouts, stdout, stderr)
	}
}

func TestSignoutNeedsAll(t *testing.T) {
	server := newWebServer(t)
	code, _, stderr := runWithConfig(t, joinedConfig(server), "signout")
	if code == 0 || server.signouts != 0 || !strings.Contains(stderr, signoutUsage) {
		t.Fatalf("code=%d signouts=%d stderr=%q", code, server.signouts, stderr)
	}
}

func TestBrowserCommandPerPlatform(t *testing.T) {
	none := func(string) string { return "" }
	cases := []struct {
		goos string
		name string
		args []string
	}{
		{"darwin", "open", nil},
		{"windows", "cmd", []string{"/c", "start", ""}},
	}
	for _, c := range cases {
		name, args, ok := browserCommand(c.goos, none)
		if !ok || name != c.name || strings.Join(args, " ") != strings.Join(c.args, " ") {
			t.Errorf("%s: %s %v %v", c.goos, name, args, ok)
		}
	}
	if _, _, ok := browserCommand("linux", none); ok {
		t.Error("linux without a display should print the link")
	}
}

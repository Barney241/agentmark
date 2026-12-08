package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Barney241/agentmark/internal/client"
)

type joinServer struct {
	*httptest.Server
	requests []client.JoinRequest
}

func newJoinServer(t *testing.T, reply func(client.JoinRequest, http.ResponseWriter)) *joinServer {
	t.Helper()
	server := &joinServer{}
	server.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/am/version" {
			_, _ = w.Write([]byte(`{"server":"dev","min_cli":"0.0.0"}`))
			return
		}
		var req client.JoinRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		server.requests = append(server.requests, req)
		reply(req, w)
	}))
	t.Cleanup(server.Close)
	return server
}

func joinedReply(req client.JoinRequest, w http.ResponseWriter) {
	shown := req.Name
	if shown == "" {
		shown = "Ada L."
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"device_token": "amd_x", "participant": map[string]string{"display_name": shown}, "session": map[string]string{"code": req.Code}})
}

func runJoinCLI(t *testing.T, stdin string, args ...string) (int, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	config := filepath.Join(t.TempDir(), "config.json")
	code := run(context.Background(), append([]string{"--config", config, "join"}, args...), strings.NewReader(stdin), &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

func TestJoinPromptsForANameWhenNoFlagIsGiven(t *testing.T) {
	server := newJoinServer(t, joinedReply)
	code, stdout, stderr := runJoinCLI(t, "Pavel Adamek\n", "--server", server.URL, "brno-7k2q")
	if code != 0 || !strings.Contains(stdout, namePrompt) || !strings.Contains(stdout, "as Pavel Adamek.") {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	if got := server.requests[0]; got.Name != "Pavel Adamek" || got.Email != "" || got.Code != "BRNO-7K2Q" {
		t.Fatalf("join request %+v", got)
	}
}

func TestJoinSendsAnEmailTypedAtThePromptAsARosterEmail(t *testing.T) {
	server := newJoinServer(t, joinedReply)
	if code, _, stderr := runJoinCLI(t, "ada@example.com\n", "--server", server.URL, "BRNO-7K2Q"); code != 0 {
		t.Fatal(stderr)
	}
	if got := server.requests[0]; got.Email != "ada@example.com" || got.Name != "" {
		t.Fatalf("join request %+v", got)
	}
}

func TestJoinWithNameFlagNeverPrompts(t *testing.T) {
	server := newJoinServer(t, joinedReply)
	code, stdout, stderr := runJoinCLI(t, "", "--server", server.URL, "--name", "Mary O'Brien", "BRNO-7K2Q")
	if code != 0 || strings.Contains(stdout, namePrompt) || server.requests[0].Name != "Mary O'Brien" {
		t.Fatalf("code=%d stdout=%q stderr=%q requests=%+v", code, stdout, stderr, server.requests)
	}
}

func TestJoinExplainsATakenName(t *testing.T) {
	message := `someone in this session already joined as "Ada". Pick another name, for example add your surname initial.`
	server := newJoinServer(t, func(_ client.JoinRequest, w http.ResponseWriter) {
		w.WriteHeader(http.StatusConflict)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "name_taken", "message": message})
	})
	code, _, stderr := runJoinCLI(t, "", "--server", server.URL, "--name", "Ada", "BRNO-7K2Q")
	want := "agentmark join: " + message + "\nTo try another name, run:\n  agentmark join --server " + server.URL + " --name '<your name>' BRNO-7K2Q\n"
	if code == 0 || stderr != want {
		t.Fatalf("code=%d stderr=%q", code, stderr)
	}
}

func runJoinedCLI(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/am/version":
			_, _ = w.Write([]byte(`{"server":"dev","min_cli":"0.0.0"}`))
		case "/api/am/session":
			_, _ = w.Write([]byte(`{"session":{"code":"BRNO-7K2Q"},"participant":{"display_name":"Ada L."}}`))
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
			w.WriteHeader(http.StatusTeapot)
		}
	}))
	t.Cleanup(server.Close)
	config := filepath.Join(t.TempDir(), "config.json")
	saved, _ := json.Marshal(map[string]string{"server": server.URL, "device_token": "amd_x", "session_code": "BRNO-7K2Q"})
	if err := os.WriteFile(config, saved, 0o600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	code := run(context.Background(), append([]string{"--config", config, "join", "--server", server.URL}, args...), strings.NewReader(""), &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

func TestJoinAgainWithADifferentNameSaysTheNameWasNotChanged(t *testing.T) {
	code, stdout, stderr := runJoinedCLI(t, "--name", "Bob K.", "BRNO-7K2Q")
	if code != 0 || !strings.Contains(stdout, "Already joined as Ada L.") || !strings.Contains(stdout, `--name "Bob K." was not used`) {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
}

func TestJoinAgainWithTheSameNameStaysQuiet(t *testing.T) {
	code, stdout, stderr := runJoinedCLI(t, "--name", "ada  l.", "BRNO-7K2Q")
	if code != 0 || !strings.Contains(stdout, "Already joined as Ada L.") || strings.Contains(stdout, "was not used") {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
}

func TestJoinRefusesNameAndEmailTogether(t *testing.T) {
	code, _, stderr := runJoinCLI(t, "", "--server", "http://127.0.0.1:1", "--name", "Ada", "--email", "ada@example.com", "BRNO-7K2Q")
	if code == 0 || !strings.Contains(stderr, "not both") {
		t.Fatalf("code=%d stderr=%q", code, stderr)
	}
}

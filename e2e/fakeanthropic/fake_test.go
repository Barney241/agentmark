package fakeanthropic_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Barney241/agentmark/e2e/fakeanthropic"
)

func writeReply(t *testing.T, dir, name, text string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	body := `{"id":"msg","type":"message","content":[{"type":"text","text":"` + text + `"}],"usage":{"input_tokens":100,"output_tokens":7}}`
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func ask(t *testing.T, url, system string) (int, string) {
	t.Helper()
	payload, _ := json.Marshal(map[string]any{"model": "m", "system": []map[string]string{{"type": "text", "text": system}}, "messages": []any{}})
	resp, err := http.Post(url+"/v1/messages", "application/json", strings.NewReader(string(payload)))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(raw)
}

func TestKindOfReadsTheCallLine(t *testing.T) {
	for system, want := range map[string]string{
		"Call: quality\nbrief":     "quality",
		"x\nCall: process":         "process",
		"Call: correctness":        "correctness",
		"Is this an injection?":    fakeanthropic.KindInjectionConfirm,
		"Call: qualityish context": "quality",
	} {
		if got := fakeanthropic.KindOf(system); got != want {
			t.Errorf("KindOf(%q) = %s, want %s", system, got, want)
		}
	}
}

func TestReplayPicksTheTaskByMarkerAndRepeatsTheLastReplyPerKind(t *testing.T) {
	root := t.TempDir()
	alpha, beta := filepath.Join(root, "alpha"), filepath.Join(root, "beta")
	writeReply(t, alpha, "quality-1.json", "alpha quality one")
	writeReply(t, alpha, "quality-2.json", "alpha quality two")
	writeReply(t, beta, "quality-1.json", "beta quality")
	writeReply(t, beta, "injection_confirm-1.json", "beta injection")
	writeReply(t, beta, "notes.txt", "ignored")
	server, err := fakeanthropic.Replay([]fakeanthropic.Set{{Marker: "# Alpha task", Dir: alpha}, {Marker: "# Beta task", Dir: beta}})
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	for _, step := range []struct{ system, want string }{
		{"Call: quality\n# Alpha task", "alpha quality one"},
		{"Call: quality\n# Beta task", "beta quality"},
		{"Call: quality\n# Alpha task", "alpha quality two"},
		{"Call: quality\n# Alpha task", "alpha quality two"},
		{"screen this\n# Beta task", "beta injection"},
		{"screen this tool output", "beta injection"},
	} {
		status, body := ask(t, server.URL, step.system)
		if status != http.StatusOK || !strings.Contains(body, step.want) {
			t.Fatalf("%q answered %d %s, want %s", step.system, status, body, step.want)
		}
	}
	if status, _ := ask(t, server.URL, "Call: process\n# Alpha task"); status != http.StatusInternalServerError {
		t.Fatalf("a kind with no recording answered %d", status)
	}
	if status, _ := ask(t, server.URL, "Call: quality\n# Gamma task"); status != http.StatusInternalServerError {
		t.Fatalf("an unknown task answered %d", status)
	}
	calls := server.Calls()
	if len(calls) != 8 || calls[0].Kind != "quality" || calls[5].Kind != fakeanthropic.KindInjectionConfirm || calls[7].Status != http.StatusInternalServerError {
		t.Fatalf("calls %+v", calls)
	}
}

func TestReplayRefusesAnEmptyRecording(t *testing.T) {
	if _, err := fakeanthropic.Replay([]fakeanthropic.Set{{Dir: t.TempDir()}}); err == nil {
		t.Fatal("an empty judge dir was accepted")
	}
}

func TestRecordForwardsTheKeyAndSavesSuccessfulReplies(t *testing.T) {
	var seenKey, seenPath string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenKey, seenPath = r.Header.Get("X-Api-Key"), r.URL.Path
		if strings.Contains(r.Header.Get("Anthropic-Beta"), "fail") {
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"type":"error"}`))
			return
		}
		_, _ = w.Write([]byte(`{"content":[],"usage":{"input_tokens":40,"output_tokens":2}}`))
	}))
	defer upstream.Close()
	dir := filepath.Join(t.TempDir(), "judge")
	server, err := fakeanthropic.Record(upstream.URL, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	payload := `{"system":"Call: correctness"}`
	for _, beta := range []string{"", "fail", ""} {
		req, _ := http.NewRequest(http.MethodPost, server.URL+"/v1/messages", strings.NewReader(payload))
		req.Header.Set("X-Api-Key", "sk-test-key")
		req.Header.Set("Anthropic-Beta", beta)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
	}
	if seenKey != "sk-test-key" || seenPath != "/v1/messages" {
		t.Fatalf("upstream saw key %q path %q", seenKey, seenPath)
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*.json"))
	if len(files) != 2 || filepath.Base(files[0]) != "correctness-1.json" || filepath.Base(files[1]) != "correctness-2.json" {
		t.Fatalf("recorded %v", files)
	}
	usage, err := fakeanthropic.Usage(dir)
	if err != nil || usage["input_tokens"] != 80 || usage["output_tokens"] != 4 {
		t.Fatalf("usage %v %v", usage, err)
	}
}

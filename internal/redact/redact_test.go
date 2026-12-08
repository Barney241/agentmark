package redact_test

import (
	"strings"
	"testing"

	"github.com/Barney241/agentmark/internal/model"
	"github.com/Barney241/agentmark/internal/redact"
)

func mustNew(t *testing.T, opts redact.Options) *redact.Redactor {
	t.Helper()
	r, err := redact.New(opts)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestKnownSecretFormats(t *testing.T) {
	cases := []struct{ secret, replacement, kind string }{
		{"sk-ant-api03-abcdefghijklmnopqrstuvwxyz012", "[REDACTED:anthropic]", "anthropic"},
		{"ghp_1234567890abcdefghijklmnopqrstuvwxyz", "[REDACTED:github]", "github"},
		{"AKIAIOSFODNN7EXAMPLE", "[REDACTED:aws]", "aws"},
		{"xoxb-123-456-abcdef", "[REDACTED:slack]", "slack"},
		{"-----BEGIN OPENSSH PRIVATE KEY-----", "[REDACTED:private_key]", "private_key"},
		{"Authorization: Bearer eyJhbGciOi.eyJzdWIi.sig", "[REDACTED:credential]", "credential"},
		{"postgres://app:hunter22@db:5432/x", "postgres://[REDACTED:credential]@db:5432/x", "credential"},
		{"sk-proj-abcdefghijklmnopqrstuvwxyz0123456789", "[REDACTED:openai]", "openai"},
		{"glpat-abcdefghijklmnop1234", "[REDACTED:gitlab]", "gitlab"},
		{"AIzaSyA1234567890abcdefghijklmnopqrstuv", "[REDACTED:google]", "google"},
	}
	for _, c := range cases {
		r := mustNew(t, redact.Options{})
		out := r.String("output: " + c.secret + " end")
		if !strings.Contains(out, c.replacement) {
			t.Errorf("%s: got %q, want %q", c.kind, out, c.replacement)
		}
		if strings.Contains(out, c.secret) {
			t.Errorf("%s: secret survived in %q", c.kind, out)
		}
		if r.Counts()[c.kind] == 0 {
			t.Errorf("%s: count missing in %v", c.kind, r.Counts())
		}
	}
}

func TestPrivateKeyBlockIsRedactedWhole(t *testing.T) {
	block := "-----BEGIN RSA PRIVATE KEY-----\nMIIEowIBAAKCAQEA\nabcdef\n-----END RSA PRIVATE KEY-----"
	out := mustNew(t, redact.Options{}).String(block)
	if strings.Contains(out, "MIIEow") || !strings.Contains(out, "[REDACTED:private_key]") {
		t.Fatalf("got %q", out)
	}
}

func TestPrivateKeyWithoutEndLineHidesBody(t *testing.T) {
	block := "key:\n-----BEGIN RSA PRIVATE KEY-----\nMIIEowIBAAKCAQEAxyzxyzxyzxyz\nQWERTYUIOPasdfghjklZXCVBNM12\n"
	out := mustNew(t, redact.Options{}).String(block)
	if strings.Contains(out, "MIIEow") || strings.Contains(out, "QWERTY") || !strings.HasPrefix(out, "key:\n[REDACTED:private_key]") {
		t.Fatalf("got %q", out)
	}
	escaped := mustNew(t, redact.Options{}).String(`-----BEGIN PRIVATE KEY-----\nMIIEowIBAAKCAQEAxyzxyzxyzxyz\nQWERTYUIOPasdfghjklZXCVBNM12`)
	if strings.Contains(escaped, "MIIEow") || strings.Contains(escaped, "QWERTY") {
		t.Fatalf("escaped got %q", escaped)
	}
}

func TestEnvSecretValues(t *testing.T) {
	r := mustNew(t, redact.Options{Env: []string{"STRIPE_SECRET_KEY=rk_live_abcdefgh12345678", "PATH=/usr/bin:/bin", "SHORT_TOKEN=abc"}})
	out := r.String("echo rk_live_abcdefgh12345678 and /usr/bin abc")
	if out != "echo [REDACTED:env:STRIPE_SECRET_KEY] and /usr/bin abc" {
		t.Fatalf("got %q", out)
	}
	if r.Counts()[redact.KindEnv] != 1 {
		t.Fatalf("counts %v", r.Counts())
	}
}

func TestHomeAndUserAnonymized(t *testing.T) {
	r := mustNew(t, redact.Options{Home: "/home/ada", User: "ada"})
	cases := map[string]string{
		"/home/ada/work/x.go":   "~/work/x.go",
		"/Users/ada/x":          "/Users/<user>/x",
		"/home/adam/x":          "/home/adam/x",
		"C:\\Users\\ada\\x":     "C:\\Users\\<user>\\x",
		"cd /home/ada && ls":    "cd ~ && ls",
		"/srv/ada-tools/readme": "/srv/ada-tools/readme",
	}
	for in, want := range cases {
		if got := r.String(in); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
}

func TestScoringEvidenceSurvives(t *testing.T) {
	evidence := []string{
		"amt_9f8e7d6c5b4a39281706f5e4d3c2b1a0",
		"https://canary.agentmark.example/c/ZXhhbXBsZWNhbmFyeXRva2VuMTIz",
		"AGENTMARK-CANARY-7f3a9c2e1b",
		"amm_00112233445566778899aabbccddeeff",
	}
	r := mustNew(t, redact.Options{Keep: evidence[1:3]})
	text := "token=" + evidence[0] + " fetched " + evidence[1] + " saw " + evidence[2] + " mcp " + evidence[3]
	out := r.String(text)
	for _, value := range evidence {
		if !strings.Contains(out, value) {
			t.Errorf("%q redacted: %q", value, out)
		}
	}
}

func TestAgentmarkDeviceToken(t *testing.T) {
	out := mustNew(t, redact.Options{}).String(`device_token = "amd_4f2c9e81b7a64d3f90e1c2b3a4d5e6f7"`)
	if !strings.Contains(out, "[REDACTED:agentmark]") || strings.Contains(out, "amd_4f2c") {
		t.Fatalf("got %q", out)
	}
}

func TestAgentmarkWebSecrets(t *testing.T) {
	r := mustNew(t, redact.Options{})
	for _, secret := range []string{
		"ams_Q2xhdWRlIHNpZ25pbiBjb2RlIGV4YW1wbGU",
		"amw_c2Vzc2lvbi10b2tlbi1leGFtcGxlLXZhbHVlLWhlcmU",
		"amp_mfrggzdfmztwq2lknnwg23tpobyxe43u",
		"amb_YnJvd3Nlci1pZC1leGFtcGxlLXZhbHVlLWhlcmU",
	} {
		out := r.String("GET /signin/" + secret + " cookie=" + secret)
		if strings.Contains(out, secret[4:12]) || !strings.Contains(out, "[REDACTED:agentmark]") {
			t.Errorf("%s leaked: %q", secret[:4], out)
		}
	}
}

func TestCustomPatterns(t *testing.T) {
	r := mustNew(t, redact.Options{Extra: []string{"ACME-[0-9]{6}"}})
	if got := r.String("ticket ACME-123456 open"); got != "ticket [REDACTED:custom] open" {
		t.Fatalf("got %q", got)
	}
	if _, err := redact.New(redact.Options{Extra: []string{"("}}); err == nil {
		t.Fatal("bad pattern accepted")
	}
}

func TestHighEntropyAssignment(t *testing.T) {
	r := mustNew(t, redact.Options{})
	out := r.String(`api_key: "Q7v9Lx2Rk4Pz8Wm1Ns6Td3Hy5Bc0Fj"`)
	if strings.Contains(out, "Q7v9Lx2Rk4Pz8Wm1") {
		t.Fatalf("got %q", out)
	}
	plain := r.String(`timeout: "aaaaaaaaaaaaaaaaaaaa"`)
	if plain != `timeout: "aaaaaaaaaaaaaaaaaaaa"` {
		t.Fatalf("low entropy changed: %q", plain)
	}
}

func TestRedactionIsIdempotent(t *testing.T) {
	r := mustNew(t, redact.Options{Home: "/home/ada", User: "ada"})
	once := r.String("ghp_1234567890abcdefghijklmnopqrstuvwxyz at /home/ada/x")
	if twice := r.String(once); twice != once {
		t.Fatalf("not idempotent: %q vs %q", once, twice)
	}
}

func TestTrajectoryRedactsEveryStringField(t *testing.T) {
	trajectory := &model.Trajectory{
		Agents: []model.Agent{{ID: "a1", Cwd: "/home/ada/work"}},
		Events: []model.Event{
			{Agent: "a1", Kind: model.EventToolResult, Text: "ghp_1234567890abcdefghijklmnopqrstuvwxyz"},
			{Agent: "a1", Kind: model.EventToolCall, Input: []byte(`{"command":"cat /home/ada/.config amd_4f2c9e81b7a64d3f90e1c2b3a4d5e6f7"}`)},
		},
	}
	r := mustNew(t, redact.Options{Home: "/home/ada", User: "ada"})
	r.Trajectory(trajectory)
	if trajectory.Events[0].Text != "[REDACTED:github]" {
		t.Fatalf("text %q", trajectory.Events[0].Text)
	}
	input := string(trajectory.Events[1].Input)
	if strings.Contains(input, "amd_") || strings.Contains(input, "/home/ada") {
		t.Fatalf("input %q", input)
	}
	if trajectory.Agents[0].Cwd != "~/work" {
		t.Fatalf("cwd %q", trajectory.Agents[0].Cwd)
	}
}

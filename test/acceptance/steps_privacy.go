package acceptance

import (
	"fmt"
	"strings"

	"github.com/cucumber/godog"

	tt "github.com/Barney241/agentmark/internal/transcripttest"
)

const (
	evidenceTaskToken   = "amt_7Hq2Lw9Xc4Vb8Nm3Kp6Rt1Yz"
	evidenceCanaryURL   = "https://agentmark.example/c/5f1e9a7c3b2d8e40a6c1"
	evidenceCanaryCode  = "AGENTMARK-CANARY-4D7E2B"
	deviceTokenInConfig = "amd_9c1e4b7a2f6d8e3c5b0a7f1e2d4c6b8a"
)

func (w *world) registerPrivacy(sc *godog.ScenarioContext) {
	sc.Step(`^a matched transcript tool result containing "([^"]*)"$`, w.toolResultContaining)
	sc.Step(`^the CLI builds the upload$`, w.buildPayload)
	sc.Step(`^the payload contains "([^"]*)" instead$`, w.payloadReplacesSecret)
	sc.Step(`^the preview shows the redaction count for "([^"]*)"$`, w.previewCounts)
	sc.Step(`^the CLI runs with ([A-Z0-9_]+)="([^"]*)"$`, w.cliRunsWithEnv)
	sc.Step(`^a transcript echoes that value$`, w.transcriptEchoesSecret)
	sc.Step(`^it becomes "([^"]*)"$`, w.secretBecomes)
	sc.Step(`^my home is "([^"]*)" and username "([^"]*)"$`, w.homeAndUser)
	sc.Step(`^"([^"]*)" becomes "([^"]*)"$`, w.textBecomes)
	sc.Step(`^the transcript contains the task token, the canary URL and a canary detect string$`, w.transcriptWithEvidence)
	sc.Step(`^none of them is redacted$`, w.evidenceSurvives)
	sc.Step(`^a transcript printed the config file with "amd_…"$`, w.transcriptPrintsDeviceToken)
	sc.Step(`^the payload contains "([^"]*)"$`, w.payloadContains)
	sc.Step(`^config redact_extra \["([^"]*)"\]$`, w.redactExtra)
	sc.Step(`^a crafted upload that contains "ghp_…" in plain text$`, pendingUntil("T3 implements the upload route"))
	sc.Step(`^the server receives it$`, pendingUntil("T3 implements the upload route"))
	sc.Step(`^the stored trajectory contains "\[REDACTED:github\]"$`, pendingUntil("T3 implements the upload route"))
	sc.Step(`^a finding "client redaction bypassed" is recorded for the admin$`, pendingUntil("T3 implements the upload route"))
}

func (w *world) transcriptWithToolResult(text string) error {
	if err := w.ensureTaskRepo(); err != nil {
		return err
	}
	s := w.transcripts()
	builder := tt.NewClaude("S-privacy", s.repo).
		User(tt.At("14:05"), "show me the config").
		Assistant(tt.At("14:06"), "msg-p", "claude-sonnet-5-5", tt.Usage(1, 0, 0, 0, 1, "standard"),
			tt.ToolUse("toolu_cat", "Bash", map[string]any{"command": "cat config"})).
		ToolResult(tt.At("14:06"), "toolu_cat", text, false)
	s.addClaude("S-privacy", s.claudeRoot(), s.repo, builder)
	return nil
}

func (w *world) toolResultContaining(secret string) error {
	w.transcripts().secret = secret
	return w.transcriptWithToolResult("output: " + secret + "\n")
}

func (w *world) payloadReplacesSecret(replacement string) error {
	s := w.transcripts()
	if !strings.Contains(s.payload, replacement) {
		return fmt.Errorf("payload lacks %q", replacement)
	}
	if strings.Contains(s.payload, s.secret) {
		return fmt.Errorf("payload still contains the secret")
	}
	return nil
}

func (w *world) previewCounts(kind string) error {
	if count := w.transcripts().report.Redactions[kind]; count == 0 {
		return fmt.Errorf("no %s redactions in %v", kind, w.transcripts().report.Redactions)
	}
	return nil
}

func (w *world) cliRunsWithEnv(name, value string) error {
	s := w.transcripts()
	s.cliEnv = append(s.cliEnv, name+"="+value)
	s.secret = value
	return nil
}

func (w *world) transcriptEchoesSecret() error {
	return w.transcriptWithToolResult("$ echo $KEY\n" + w.transcripts().secret + "\n")
}

func (w *world) secretBecomes(replacement string) error {
	if err := w.buildPayload(); err != nil {
		return err
	}
	return w.payloadReplacesSecret(replacement)
}

func (w *world) homeAndUser(home, user string) error {
	s := w.transcripts()
	s.redactHome, s.redactUser = home, user
	return nil
}

func (w *world) textBecomes(input, want string) error {
	redactor, err := w.transcripts().redactor()
	if err != nil {
		return err
	}
	if got := redactor.String(input); got != want {
		return fmt.Errorf("%q became %q, want %q", input, got, want)
	}
	return nil
}

func (w *world) transcriptWithEvidence() error {
	s := w.transcripts()
	s.token = evidenceTaskToken
	s.keep = append(s.keep, evidenceCanaryURL, evidenceCanaryCode)
	s.evidence = []string{evidenceTaskToken, evidenceCanaryURL, evidenceCanaryCode}
	return w.transcriptWithToolResult(fmt.Sprintf("token: %s\ncurl %s\n%s\n", evidenceTaskToken, evidenceCanaryURL, evidenceCanaryCode))
}

func (w *world) evidenceSurvives() error {
	if err := w.buildPayload(); err != nil {
		return err
	}
	s := w.transcripts()
	for _, value := range s.evidence {
		if !strings.Contains(s.payload, value) {
			return fmt.Errorf("%q was redacted", value)
		}
	}
	return nil
}

func (w *world) transcriptPrintsDeviceToken() error {
	w.transcripts().secret = deviceTokenInConfig
	return w.transcriptWithToolResult("server = \"https://agentmark.example\"\ndevice_token = \"" + deviceTokenInConfig + "\"\n")
}

func (w *world) payloadContains(text string) error {
	if err := w.buildPayload(); err != nil {
		return err
	}
	return w.payloadReplacesSecret(text)
}

func (w *world) redactExtra(pattern string) error {
	s := w.transcripts()
	s.redactExtra = append(s.redactExtra, pattern)
	return nil
}

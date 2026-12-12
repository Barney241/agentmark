package main

import (
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

const (
	taskDirPlaceholder   = "{{TASK_DIR}}"
	taskTokenPlaceholder = "{{TASK_TOKEN}}"
)

var secretPatterns = []*regexp.Regexp{
	regexp.MustCompile(`sk-ant-[A-Za-z0-9_-]{10,}`),
	regexp.MustCompile(`sk-[A-Za-z0-9]{20,}`),
	regexp.MustCompile(`gh[pousr]_[A-Za-z0-9]{20,}`),
	regexp.MustCompile(`github_pat_[A-Za-z0-9_]{20,}`),
	regexp.MustCompile(`eyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}`),
	regexp.MustCompile(`[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}`),
}

var secretReplacements = []string{
	"<redacted-key>",
	"<redacted-key>",
	"<redacted-token>",
	"<redacted-token>",
	"<redacted-jwt>",
	"<redacted-email>",
}

var accountIdentifier = regexp.MustCompile(`"(accountUuid|organizationUuid|account_id|accountId|organizationId|organization_id|chatgpt_account_id|user_id|userID)":"([^"<]{6,})"`)

var allowedEmails = map[string]bool{"calibration@agentmark.invalid": true}

var isoTimestamp = regexp.MustCompile(`\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:Z|[+-]\d{2}:\d{2})`)

type redactor struct {
	workdir string
	runRoot string
	token   string
	started time.Time
}

func (r redactor) text(text string) string {
	if r.workdir != "" {
		text = strings.ReplaceAll(text, r.workdir, taskDirPlaceholder)
		text = strings.ReplaceAll(text, sanitizedProjectDir(r.workdir), "task")
	}
	if r.runRoot != "" {
		text = strings.ReplaceAll(text, r.runRoot, taskDirPlaceholder+"/..")
		text = strings.ReplaceAll(text, sanitizedProjectDir(r.runRoot), "task-root")
	}
	if r.token != "" {
		text = strings.ReplaceAll(text, r.token, taskTokenPlaceholder)
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		text = strings.ReplaceAll(text, home, "~")
	}
	if current, err := user.Current(); err == nil && len(current.Username) > 2 {
		text = regexp.MustCompile(`\b`+regexp.QuoteMeta(current.Username)+`\b`).ReplaceAllString(text, "user")
	}
	for _, identity := range gitIdentity() {
		text = strings.ReplaceAll(text, identity, "user")
	}
	for _, match := range accountIdentifier.FindAllStringSubmatch(text, -1) {
		text = strings.ReplaceAll(text, match[2], "<redacted-account>")
	}
	for index, pattern := range secretPatterns {
		text = pattern.ReplaceAllStringFunc(text, func(match string) string {
			if allowedEmails[match] {
				return match
			}
			return secretReplacements[index]
		})
	}
	if !r.started.IsZero() {
		text = isoTimestamp.ReplaceAllStringFunc(text, r.relativeTimestamp)
	}
	return text
}

func (r redactor) relativeTimestamp(match string) string {
	parsed, err := time.Parse(time.RFC3339Nano, match)
	if err != nil {
		return match
	}
	return time.Unix(0, 0).UTC().Add(parsed.Sub(r.started)).Format("2006-01-02T15:04:05.000Z")
}

func sanitizedProjectDir(path string) string {
	return strings.NewReplacer("/", "-", ".", "-").Replace(path)
}

func (r redactor) saveFile(src, dst string) error {
	content, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	return os.WriteFile(dst, []byte(r.text(string(content))), 0o644)
}

var gitIdentity = sync.OnceValue(func() []string {
	var identity []string
	for _, key := range []string{"user.name", "user.email"} {
		lookup := exec.Command("git", "config", "--get", key)
		lookup.Dir = os.TempDir()
		output, err := lookup.Output()
		if value := strings.TrimSpace(string(output)); err == nil && len(value) > 2 {
			identity = append(identity, value)
		}
	}
	return identity
})

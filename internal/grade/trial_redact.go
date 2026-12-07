package grade

import (
	"os"
	"os/user"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/Barney241/agentmark/internal/redact"
)

const (
	TaskDirPlaceholder   = "{{TASK_DIR}}"
	TaskTokenPlaceholder = "{{TASK_TOKEN}}"
	relativeTimeLayout   = "2006-01-02T15:04:05.000Z"
)

type secretPattern struct {
	pattern     *regexp.Regexp
	replacement string
}

var trialSecretPatterns = []secretPattern{
	{regexp.MustCompile(`eyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}`), "<redacted-jwt>"},
	{regexp.MustCompile(`[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}`), "<redacted-email>"},
}

var keptEmails = map[string]bool{trialAuthorEmail: true, gitAuthorEmail: true}

var accountIdentifier = regexp.MustCompile(`"(accountUuid|organizationUuid|account_id|accountId|organizationId|organization_id|chatgpt_account_id|user_id|userID|userId|email)"\s*:\s*"([^"<{]{6,})"`)

var isoTimestamp = regexp.MustCompile(`\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:Z|[+-]\d{2}:\d{2})`)

type TrialRedactor struct {
	Workdir string
	Root    string
	Token   string
	Started time.Time
	Secrets *redact.Redactor
}

func NewTrialRedactor(trial TrialDir, started time.Time) (TrialRedactor, error) {
	secrets, err := redact.ForCurrentUser(nil, []string{TaskDirPlaceholder, TaskTokenPlaceholder, trialAuthorEmail, gitAuthorEmail}, nil)
	if err != nil {
		return TrialRedactor{}, err
	}
	return TrialRedactor{Workdir: trial.Workdir, Root: trial.Root, Token: trial.Token, Started: started, Secrets: secrets}, nil
}

func (r TrialRedactor) Text(text string) string {
	if r.Workdir != "" {
		text = strings.ReplaceAll(text, r.Workdir, TaskDirPlaceholder)
		text = strings.ReplaceAll(text, projectSlug(r.Workdir), "task")
	}
	if r.Root != "" {
		text = strings.ReplaceAll(text, r.Root, TaskDirPlaceholder+"/..")
		text = strings.ReplaceAll(text, projectSlug(r.Root), "task-root")
	}
	if r.Token != "" {
		text = strings.ReplaceAll(text, r.Token, TaskTokenPlaceholder)
	}
	if home, err := os.UserHomeDir(); err == nil && len(home) > 1 {
		text = strings.ReplaceAll(text, home, "~")
	}
	if current, err := user.Current(); err == nil && len(current.Username) > 2 {
		text = regexp.MustCompile(`\b`+regexp.QuoteMeta(current.Username)+`\b`).ReplaceAllString(text, "user")
	}
	text = accountIdentifier.ReplaceAllString(text, `"$1":"<redacted-account>"`)
	for _, secret := range trialSecretPatterns {
		text = secret.pattern.ReplaceAllStringFunc(text, func(match string) string {
			if keptEmails[match] {
				return match
			}
			return secret.replacement
		})
	}
	if r.Secrets != nil {
		text = r.Secrets.String(text)
	}
	if !r.Started.IsZero() {
		text = isoTimestamp.ReplaceAllStringFunc(text, r.relative)
	}
	return text
}

func (r TrialRedactor) relative(match string) string {
	parsed, err := time.Parse(time.RFC3339Nano, match)
	if err != nil {
		return match
	}
	return time.Unix(0, 0).UTC().Add(parsed.Sub(r.Started)).Format(relativeTimeLayout)
}

func projectSlug(path string) string {
	return strings.NewReplacer("/", "-", ".", "-").Replace(path)
}

func (r TrialRedactor) SaveFile(src, dst string) error {
	raw, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	return os.WriteFile(dst, []byte(r.Text(string(raw))), 0o644)
}

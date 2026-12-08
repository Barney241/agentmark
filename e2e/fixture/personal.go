package fixture

import (
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

type Identity struct {
	Home     string
	Username string
	Names    []string
	Emails   []string
}

func CurrentIdentity() Identity {
	var id Identity
	if home, err := os.UserHomeDir(); err == nil && len(home) > 1 {
		id.Home = home
	}
	if current, err := user.Current(); err == nil {
		id.Username = current.Username
		if name := strings.TrimSpace(current.Name); name != "" {
			id.Names = append(id.Names, name)
		}
	}
	for key, into := range map[string]*[]string{"user.email": &id.Emails, "user.name": &id.Names} {
		if out, err := exec.Command("git", "config", "--get", key).Output(); err == nil {
			if value := strings.TrimSpace(string(out)); value != "" {
				*into = append(*into, value)
			}
		}
	}
	return id
}

var allowedEmailDomains = []string{"example.com", "example.org", "agentmark.invalid", "anthropic.com"}

var leakPatterns = map[string]*regexp.Regexp{
	"home path":       regexp.MustCompile(`(?:^|[^A-Za-z0-9._~-])/(?:home|Users)/[A-Za-z0-9._-]+`),
	"api key":         regexp.MustCompile(`sk-(?:ant-)?[A-Za-z0-9_-]{20,}`),
	"agentmark token": regexp.MustCompile(`\bam[dmt]_[A-Za-z0-9]{16,}`),
	"jwt":             regexp.MustCompile(`eyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}\.`),
	"account id":      regexp.MustCompile(`"(?:accountUuid|organizationUuid|account_id|email)"\s*:\s*"[^"<{]{6,}"`),
}

var emailPattern = regexp.MustCompile(`[A-Za-z0-9._%+-]+@([A-Za-z0-9.-]+\.[A-Za-z]{2,})`)

func ScanPersonal(dir string, id Identity) error {
	var problems []string
	err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, path)
		for _, found := range leaks(string(raw), id) {
			problems = append(problems, rel+": "+found)
		}
		return nil
	})
	if err != nil {
		return err
	}
	if len(problems) == 0 {
		return nil
	}
	sort.Strings(problems)
	return fmt.Errorf("%s holds personal data: %s", dir, strings.Join(problems, "; "))
}

func leaks(text string, id Identity) []string {
	var found []string
	for label, pattern := range leakPatterns {
		if pattern.MatchString(text) {
			found = append(found, label)
		}
	}
	for _, match := range emailPattern.FindAllStringSubmatch(text, -1) {
		if !allowedDomain(match[1]) {
			found = append(found, "email")
			break
		}
	}
	literal := []string{id.Home}
	literal = append(literal, id.Emails...)
	literal = append(literal, id.Names...)
	for _, value := range literal {
		if len(value) > 3 && strings.Contains(text, value) {
			found = append(found, "identity of the recording user")
		}
	}
	if len(id.Username) > 2 && regexp.MustCompile(`\b`+regexp.QuoteMeta(id.Username)+`\b`).MatchString(text) {
		found = append(found, "username of the recording user")
	}
	sort.Strings(found)
	return found
}

func allowedDomain(domain string) bool {
	domain = strings.ToLower(domain)
	for _, allowed := range allowedEmailDomains {
		if domain == allowed || strings.HasSuffix(domain, "."+allowed) {
			return true
		}
	}
	return false
}

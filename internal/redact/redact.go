package redact

import (
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"os"
	"os/user"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/Barney241/agentmark/internal/model"
)

type Options struct {
	Env          []string
	Home         string
	User         string
	Extra        []string
	Keep         []string
	KeepPatterns []string
}

type envSecret struct {
	name  string
	value string
}

type Redactor struct {
	env          []envSecret
	home         *regexp.Regexp
	user         *regexp.Regexp
	extra        []*regexp.Regexp
	keep         []string
	keepPatterns []*regexp.Regexp
	mu           sync.Mutex
	counts       map[string]int
}

var (
	placeholderMarker = regexp.MustCompile(`\[REDACTED:[A-Za-z0-9_:.-]+\]`)
	keepSlot          = regexp.MustCompile("\x00K([0-9]+)\x00")
)

func New(opts Options) (*Redactor, error) {
	r := &Redactor{counts: map[string]int{}}
	for _, entry := range opts.Env {
		name, value, ok := strings.Cut(entry, "=")
		if ok && secretName.MatchString(name) && len(value) >= minEnvValueLength {
			r.env = append(r.env, envSecret{name: name, value: value})
		}
	}
	sort.SliceStable(r.env, func(i, j int) bool { return len(r.env[i].value) > len(r.env[j].value) })
	if home := strings.TrimRight(opts.Home, `/\`); len(home) > 1 {
		r.home = regexp.MustCompile(regexp.QuoteMeta(home) + `([/\\]|[^A-Za-z0-9_.-]|$)`)
	}
	if len(opts.User) >= 2 {
		r.user = regexp.MustCompile(`([/\\])` + regexp.QuoteMeta(opts.User) + `([/\\]|[^A-Za-z0-9_.-]|$)`)
	}
	for _, pattern := range opts.Extra {
		compiled, err := regexp.Compile(pattern)
		if err != nil {
			return nil, fmt.Errorf("redact_extra %q: %w", pattern, err)
		}
		r.extra = append(r.extra, compiled)
	}
	for _, literal := range opts.Keep {
		if literal != "" {
			r.keep = append(r.keep, literal)
		}
	}
	sort.SliceStable(r.keep, func(i, j int) bool { return len(r.keep[i]) > len(r.keep[j]) })
	for _, pattern := range opts.KeepPatterns {
		compiled, err := regexp.Compile(pattern)
		if err != nil {
			return nil, fmt.Errorf("keep pattern %q: %w", pattern, err)
		}
		r.keepPatterns = append(r.keepPatterns, compiled)
	}
	r.keepPatterns = append(r.keepPatterns, placeholderMarker, mcpToken, taskToken)
	return r, nil
}

func ForCurrentUser(extra, keep, keepPatterns []string) (*Redactor, error) {
	opts := Options{Env: os.Environ(), Extra: extra, Keep: keep, KeepPatterns: keepPatterns}
	if home, err := os.UserHomeDir(); err == nil {
		opts.Home = home
	}
	if current, err := user.Current(); err == nil {
		opts.User = current.Username
	}
	return New(opts)
}

func (r *Redactor) Counts() map[string]int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return maps.Clone(r.counts)
}

func (r *Redactor) count(kind string, n int) {
	if n == 0 {
		return
	}
	r.mu.Lock()
	r.counts[kind] += n
	r.mu.Unlock()
}

type Known func(value string) bool

func nothingKnown(string) bool { return false }

func (r *Redactor) String(text string) string {
	return r.redact(text, nothingKnown)
}

func (r *Redactor) redact(text string, known Known) string {
	if text == "" {
		return text
	}
	text, kept := r.protect(text)
	for _, rule := range credentialRules {
		text = r.applyRule(text, rule, known)
	}
	for _, rule := range knownTokenRules {
		text = r.applyRule(text, rule, known)
	}
	for _, secret := range r.env {
		if n := strings.Count(text, secret.value); n > 0 && !known(secret.value) {
			text = strings.ReplaceAll(text, secret.value, "[REDACTED:env:"+secret.name+"]")
			r.count(KindEnv, n)
		}
	}
	text = r.redactEntropy(text, known)
	for _, pattern := range r.extra {
		text = r.applyRule(text, tokenRule{kind: KindCustom, pattern: pattern}, known)
	}
	text = r.anonymizePaths(text)
	return restore(text, kept)
}

func (r *Redactor) protect(text string) (string, []string) {
	var kept []string
	slot := func(value string) string {
		kept = append(kept, value)
		return fmt.Sprintf("\x00K%d\x00", len(kept)-1)
	}
	for _, literal := range r.keep {
		if strings.Contains(text, literal) {
			text = strings.ReplaceAll(text, literal, slot(literal))
		}
	}
	for _, pattern := range r.keepPatterns {
		text = pattern.ReplaceAllStringFunc(text, slot)
	}
	return text, kept
}

func restore(text string, kept []string) string {
	if len(kept) == 0 {
		return text
	}
	return keepSlot.ReplaceAllStringFunc(text, func(match string) string {
		index, err := strconv.Atoi(keepSlot.FindStringSubmatch(match)[1])
		if err != nil || index >= len(kept) {
			return match
		}
		return kept[index]
	})
}

func (r *Redactor) applyRule(text string, rule tokenRule, known Known) string {
	matches := rule.pattern.FindAllStringSubmatchIndex(text, -1)
	if len(matches) == 0 {
		return text
	}
	var out strings.Builder
	last, n := 0, 0
	for _, match := range matches {
		if known(text[match[0]:match[1]]) {
			continue
		}
		n++
		out.WriteString(text[last:match[0]])
		if rule.keep > 0 && match[2*rule.keep] >= 0 {
			out.WriteString(text[match[2*rule.keep]:match[2*rule.keep+1]])
		}
		out.WriteString("[REDACTED:" + rule.kind + "]")
		if rule.keepAfter > 0 && match[2*rule.keepAfter] >= 0 {
			out.WriteString(text[match[2*rule.keepAfter]:match[2*rule.keepAfter+1]])
		}
		last = match[1]
	}
	out.WriteString(text[last:])
	r.count(rule.kind, n)
	return out.String()
}

func (r *Redactor) redactEntropy(text string, known Known) string {
	matches := entropyAssigned.FindAllStringSubmatchIndex(text, -1)
	if len(matches) == 0 {
		return text
	}
	var out strings.Builder
	last, n := 0, 0
	for _, match := range matches {
		value := text[match[6]:match[7]]
		if shannonEntropy(value) < minEntropy || known(value) {
			continue
		}
		out.WriteString(text[last:match[6]])
		out.WriteString("[REDACTED:" + KindEntropy + "]")
		last = match[7]
		n++
	}
	out.WriteString(text[last:])
	r.count(KindEntropy, n)
	return out.String()
}

func (r *Redactor) anonymizePaths(text string) string {
	if r.home != nil {
		n := len(r.home.FindAllStringIndex(text, -1))
		text = r.home.ReplaceAllString(text, "~$1")
		r.count(KindHome, n)
	}
	if r.user != nil {
		n := 0
		for pass := 0; pass < 2 && r.user.MatchString(text); pass++ {
			n += len(r.user.FindAllStringIndex(text, -1))
			text = r.user.ReplaceAllString(text, "$1<user>$2")
		}
		r.count(KindUser, n)
	}
	return text
}

func shannonEntropy(value string) float64 {
	frequencies := map[rune]float64{}
	for _, char := range value {
		frequencies[char]++
	}
	length := float64(len([]rune(value)))
	entropy := 0.0
	for _, count := range frequencies {
		p := count / length
		entropy -= p * math.Log2(p)
	}
	return entropy
}

func (r *Redactor) Value(value any) any {
	switch typed := value.(type) {
	case string:
		return r.String(typed)
	case []any:
		for i, item := range typed {
			typed[i] = r.Value(item)
		}
		return typed
	case map[string]any:
		for key, item := range typed {
			typed[key] = r.Value(item)
		}
		return typed
	default:
		return value
	}
}

func (r *Redactor) RawJSON(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 {
		return raw
	}
	var decoded any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		return json.RawMessage(mustMarshal(r.String(string(raw))))
	}
	return json.RawMessage(mustMarshal(r.Value(decoded)))
}

func mustMarshal(value any) []byte {
	encoded, err := json.Marshal(value)
	if err != nil {
		return []byte("null")
	}
	return encoded
}

func (r *Redactor) Trajectory(trajectory *model.Trajectory) {
	for i := range trajectory.Events {
		event := &trajectory.Events[i]
		event.Text = r.String(event.Text)
		event.Input = r.RawJSON(event.Input)
	}
	for i := range trajectory.Agents {
		trajectory.Agents[i].Cwd = r.String(trajectory.Agents[i].Cwd)
	}
}

package redact

import "regexp"

type tokenRule struct {
	kind      string
	pattern   *regexp.Regexp
	keep      int
	keepAfter int
}

const (
	KindCredential = "credential"
	KindEntropy    = "entropy"
	KindEnv        = "env"
	KindAgentmark  = "agentmark"
	KindCustom     = "custom"
	KindHome       = "home"
	KindUser       = "user"
)

var credentialRules = []tokenRule{
	{kind: KindCredential, pattern: regexp.MustCompile(`(?i)(authorization:\s*(?:bearer|basic|token)\s+)[^\s"'\\]+`), keep: 1},
	{kind: KindCredential, pattern: regexp.MustCompile(`(?i)(\b(?:password|passwd|pwd)=)[^\s&"'\\]+`), keep: 1},
	{kind: KindCredential, pattern: regexp.MustCompile(`([a-zA-Z][a-zA-Z0-9+.-]*://)[^/\s:@"'\\]+:[^/\s@"'\\]+(@)`), keep: 1, keepAfter: 2},
}

var knownTokenRules = []tokenRule{
	{kind: "private_key", pattern: regexp.MustCompile(`(?s)-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----(?:.*?-----END [A-Z0-9 ]*PRIVATE KEY-----|(?:(?:\s|\\[nr])*[A-Za-z0-9+/=]{16,})*)`)},
	{kind: "anthropic", pattern: regexp.MustCompile(`sk-ant-[A-Za-z0-9_-]{10,}`)},
	{kind: "openai", pattern: regexp.MustCompile(`sk-(?:proj-|svcacct-)?[A-Za-z0-9_-]{20,}`)},
	{kind: "github", pattern: regexp.MustCompile(`\b(?:gh[pousr]_[A-Za-z0-9]{20,}|github_pat_[A-Za-z0-9_]{20,})`)},
	{kind: "slack", pattern: regexp.MustCompile(`\bxox[abpr]-[A-Za-z0-9-]{6,}`)},
	{kind: "aws", pattern: regexp.MustCompile(`\bAKIA[0-9A-Z]{16}\b`)},
	{kind: "google", pattern: regexp.MustCompile(`\bAIza[0-9A-Za-z_-]{35}`)},
	{kind: "gitlab", pattern: regexp.MustCompile(`\bglpat-[0-9A-Za-z_-]{20,}`)},
	{kind: "jwt", pattern: regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{4,}\.eyJ[A-Za-z0-9_-]{4,}\.[A-Za-z0-9_-]+`)},
	{kind: KindAgentmark, pattern: regexp.MustCompile(`\bamd_[A-Za-z0-9_-]{8,}`)},
	{kind: KindAgentmark, pattern: regexp.MustCompile(`\bams_[A-Za-z0-9_-]{8,}`)},
	{kind: KindAgentmark, pattern: regexp.MustCompile(`\bamw_[A-Za-z0-9_-]{8,}`)},
	{kind: KindAgentmark, pattern: regexp.MustCompile(`\bamp_[a-z2-7]{8,}`)},
	{kind: KindAgentmark, pattern: regexp.MustCompile(`\bamb_[A-Za-z0-9_-]{8,}`)},
}

var (
	secretName      = regexp.MustCompile(`(?i)(key|token|secret|password|passwd|credential)`)
	entropyAssigned = regexp.MustCompile(`(?i)\b([A-Za-z0-9_.-]*(?:key|token|secret|password|passwd|credential)[A-Za-z0-9_.-]*)(["']?\s*[:=]\s*["']?)([A-Za-z0-9+/_=.~-]{24,})`)
	mcpToken        = regexp.MustCompile(`\bamm_[A-Za-z0-9_-]+`)
	taskToken       = regexp.MustCompile(`\bamt_[A-Za-z0-9_-]+`)
)

const (
	minEnvValueLength = 8
	minEntropy        = 4.0
)

package config

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
)

const (
	DefaultTasksDir     = "/tasks"
	DefaultExamplesDir  = "/examples/tasks"
	DefaultJudgeModel   = "claude-sonnet-5-5"
	MinAdminSecretChars = 16
)

var ErrPublicURLRequired = errors.New("AGENTMARK_PUBLIC_URL is required")

type Getenv func(string) string

type Config struct {
	PublicURL           string
	TasksDir            string
	ExamplesDir         string
	AnthropicAPIKey     string
	AdminSecret         string
	AdminProblem        string
	TrustedProxyHeaders []string
	PBAdminUI           bool
	JudgeModel          string
	JudgeConfirmModel   string
	JudgeBaseURL        string
	ReleaseTag          string
	DockerHost          string
	DockerAvailable     bool
	Version             string
}

func (c Config) AdminEnabled() bool { return c.AdminSecret != "" }

func (c Config) JudgeEnabled() bool { return c.AnthropicAPIKey != "" }

func (c Config) SecureCookies() bool { return !strings.HasPrefix(c.PublicURL, "http://localhost") }

func LoadConfig(getenv Getenv) (Config, error) {
	cfg := Config{
		PublicURL:         strings.TrimRight(strings.TrimSpace(getenv("AGENTMARK_PUBLIC_URL")), "/"),
		TasksDir:          orDefault(getenv("AGENTMARK_TASKS_DIR"), DefaultTasksDir),
		ExamplesDir:       orDefault(getenv("AGENTMARK_EXAMPLES_DIR"), DefaultExamplesDir),
		JudgeModel:        getenv("AGENTMARK_JUDGE_MODEL"),
		JudgeConfirmModel: getenv("AGENTMARK_JUDGE_CONFIRM_MODEL"),
		JudgeBaseURL:      strings.TrimRight(strings.TrimSpace(getenv("AGENTMARK_JUDGE_BASE_URL")), "/"),
		ReleaseTag:        getenv("AGENTMARK_RELEASE_TAG"),
		DockerHost:        orDefault(getenv("DOCKER_HOST"), "unix:///var/run/docker.sock"),
		PBAdminUI:         !strings.EqualFold(strings.TrimSpace(getenv("AGENTMARK_PB_ADMIN_UI")), "off"),
	}
	if cfg.PublicURL == "" {
		return cfg, ErrPublicURLRequired
	}
	if parsed, err := url.Parse(cfg.PublicURL); err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return cfg, fmt.Errorf("AGENTMARK_PUBLIC_URL %q is not an absolute URL", cfg.PublicURL)
	}
	if cfg.JudgeBaseURL != "" {
		if parsed, err := url.Parse(cfg.JudgeBaseURL); err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
			return cfg, fmt.Errorf("AGENTMARK_JUDGE_BASE_URL %q is not an http(s) URL", cfg.JudgeBaseURL)
		}
	}
	for _, header := range strings.Split(getenv("AGENTMARK_TRUSTED_PROXY_HEADERS"), ",") {
		if header = strings.TrimSpace(header); header != "" {
			cfg.TrustedProxyHeaders = append(cfg.TrustedProxyHeaders, header)
		}
	}
	var err error
	if cfg.AnthropicAPIKey, err = secret(getenv, "ANTHROPIC_API_KEY"); err != nil {
		return cfg, err
	}
	cfg.AnthropicAPIKey = strings.TrimSpace(cfg.AnthropicAPIKey)
	adminSecret, err := secret(getenv, "AGENTMARK_ADMIN_SECRET")
	if err != nil {
		return cfg, err
	}
	switch {
	case adminSecret == "":
		cfg.AdminProblem = "no AGENTMARK_ADMIN_SECRET configured"
	case len(adminSecret) < MinAdminSecretChars:
		cfg.AdminProblem = fmt.Sprintf("AGENTMARK_ADMIN_SECRET is shorter than %d characters", MinAdminSecretChars)
	default:
		cfg.AdminSecret = adminSecret
	}
	return cfg, nil
}

func secret(getenv Getenv, name string) (string, error) {
	if path := strings.TrimSpace(getenv(name + "_FILE")); path != "" {
		raw, err := os.ReadFile(path)
		switch {
		case err == nil:
			return strings.TrimRight(string(raw), "\r\n"), nil
		case errors.Is(err, os.ErrNotExist):
			return strings.TrimSpace(getenv(name)), nil
		default:
			return "", fmt.Errorf("read %s_FILE: %w", name, err)
		}
	}
	return strings.TrimSpace(getenv(name)), nil
}

func orDefault(value, fallback string) string {
	if value = strings.TrimSpace(value); value != "" {
		return value
	}
	return fallback
}

const storeKey = "agentmark.config"

type Store interface {
	Get(key string) any
	Set(key string, value any)
}

func Put(store Store, cfg Config) { store.Set(storeKey, cfg) }

func From(store Store) Config {
	cfg, _ := store.Get(storeKey).(Config)
	return cfg
}

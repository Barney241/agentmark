package config

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func env(values map[string]string) Getenv {
	return func(key string) string { return values[key] }
}

func TestPublicURLIsRequired(t *testing.T) {
	_, err := LoadConfig(env(nil))
	if !errors.Is(err, ErrPublicURLRequired) || err.Error() != "AGENTMARK_PUBLIC_URL is required" {
		t.Fatalf("err = %v", err)
	}
}

func TestDefaults(t *testing.T) {
	cfg, err := LoadConfig(env(map[string]string{"AGENTMARK_PUBLIC_URL": "https://am.example.com/"}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.PublicURL != "https://am.example.com" || cfg.TasksDir != "/tasks" || cfg.ExamplesDir != "/examples/tasks" || !cfg.PBAdminUI {
		t.Fatalf("cfg = %+v", cfg)
	}
	if cfg.AdminEnabled() || cfg.JudgeEnabled() || cfg.AdminProblem != "no AGENTMARK_ADMIN_SECRET configured" {
		t.Fatalf("admin/judge should be disabled: %+v", cfg)
	}
	if !cfg.SecureCookies() {
		t.Fatal("https URL must use secure cookies")
	}
}

func TestFileVariantsWinOverEnv(t *testing.T) {
	dir := t.TempDir()
	adminFile := filepath.Join(dir, "admin_secret")
	keyFile := filepath.Join(dir, "anthropic_api_key")
	os.WriteFile(adminFile, []byte("from-file-secret-1234\n"), 0o600)
	os.WriteFile(keyFile, []byte("sk-ant-file\n"), 0o600)
	cfg, err := LoadConfig(env(map[string]string{
		"AGENTMARK_PUBLIC_URL":        "http://localhost:8090",
		"AGENTMARK_ADMIN_SECRET":      "from-env-secret-1234",
		"AGENTMARK_ADMIN_SECRET_FILE": adminFile,
		"ANTHROPIC_API_KEY":           "sk-ant-env",
		"ANTHROPIC_API_KEY_FILE":      keyFile,
	}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.AdminSecret != "from-file-secret-1234" || cfg.AnthropicAPIKey != "sk-ant-file" {
		t.Fatalf("cfg = %+v", cfg)
	}
	if cfg.SecureCookies() {
		t.Fatal("localhost http must drop Secure")
	}
}

func TestMissingSecretFilesLeaveFeaturesDisabled(t *testing.T) {
	cfg, err := LoadConfig(env(map[string]string{
		"AGENTMARK_PUBLIC_URL":        "http://localhost:8090",
		"AGENTMARK_ADMIN_SECRET_FILE": "/nonexistent/admin_secret",
		"ANTHROPIC_API_KEY_FILE":      "/nonexistent/anthropic_api_key",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.AdminEnabled() || cfg.JudgeEnabled() {
		t.Fatalf("cfg = %+v", cfg)
	}
}

func TestShortAdminSecretDisablesAdmin(t *testing.T) {
	cfg, err := LoadConfig(env(map[string]string{"AGENTMARK_PUBLIC_URL": "http://localhost:8090", "AGENTMARK_ADMIN_SECRET": "short"}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.AdminEnabled() || cfg.AdminProblem != "AGENTMARK_ADMIN_SECRET is shorter than 16 characters" {
		t.Fatalf("cfg = %+v", cfg)
	}
}

func TestTrustedProxyHeadersAndAdminUI(t *testing.T) {
	cfg, err := LoadConfig(env(map[string]string{
		"AGENTMARK_PUBLIC_URL":            "http://localhost:8090",
		"AGENTMARK_TRUSTED_PROXY_HEADERS": "X-Forwarded-For, X-Real-IP",
		"AGENTMARK_PB_ADMIN_UI":           "off",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.TrustedProxyHeaders) != 2 || cfg.TrustedProxyHeaders[1] != "X-Real-IP" || cfg.PBAdminUI {
		t.Fatalf("cfg = %+v", cfg)
	}
}

func TestJudgeBaseURLIsEmptyByDefaultAndMustBeHTTP(t *testing.T) {
	cfg, err := LoadConfig(env(map[string]string{"AGENTMARK_PUBLIC_URL": "https://am.example.com"}))
	if err != nil || cfg.JudgeBaseURL != "" {
		t.Fatalf("default judge base URL %q %v", cfg.JudgeBaseURL, err)
	}
	cfg, err = LoadConfig(env(map[string]string{"AGENTMARK_PUBLIC_URL": "https://am.example.com", "AGENTMARK_JUDGE_BASE_URL": " http://127.0.0.1:4100/ "}))
	if err != nil || cfg.JudgeBaseURL != "http://127.0.0.1:4100" {
		t.Fatalf("judge base URL %q %v", cfg.JudgeBaseURL, err)
	}
	for _, bad := range []string{"127.0.0.1:4100", "file:///etc/passwd", "http://"} {
		if _, err := LoadConfig(env(map[string]string{"AGENTMARK_PUBLIC_URL": "https://am.example.com", "AGENTMARK_JUDGE_BASE_URL": bad})); err == nil {
			t.Errorf("judge base URL %q was accepted", bad)
		}
	}
}

package cliconfig

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDefaultPathUsesUserConfigDir(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", "/xdg")
	path, err := DefaultPath()
	if err != nil {
		t.Fatal(err)
	}
	if path != "/xdg/agentmark/config.json" {
		t.Fatalf("path = %q", path)
	}
}

func TestSaveWritesOwnerOnlyAndLoadsBack(t *testing.T) {
	path := filepath.Join(t.TempDir(), "agentmark", "config.json")
	want := &Config{Server: "https://am.example.com", DeviceToken: "amd_x", RedactExtra: []string{"acme-[0-9]+"}}
	if err := Save(path, want); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %v", info.Mode().Perm())
	}
	got, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.Server != want.Server || got.DeviceToken != want.DeviceToken || len(got.RedactExtra) != 1 {
		t.Fatalf("got %+v", got)
	}
}

func TestLoadMissingFileIsEmptyConfig(t *testing.T) {
	cfg, err := Load(filepath.Join(t.TempDir(), "missing.json"))
	if err != nil || cfg.Server != "" {
		t.Fatalf("cfg=%+v err=%v", cfg, err)
	}
}

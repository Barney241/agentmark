package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"sort"
	"time"
)

type agentHome struct {
	harness   string
	dir       string
	source    string
	copied    []byte
	installed string
}

func prepareAgentHome(harness, root string, timeout time.Duration) (agentHome, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return agentHome{}, err
	}
	isolated := agentHome{harness: harness, dir: filepath.Join(root, "agent-home", harness)}
	if err := os.MkdirAll(isolated.dir, 0o700); err != nil {
		return agentHome{}, err
	}
	if err := os.WriteFile(filepath.Join(isolated.dir, "gitconfig"), nil, 0o600); err != nil {
		return agentHome{}, err
	}
	switch harness {
	case "codex":
		isolated.source = filepath.Join(firstNonEmpty(os.Getenv("AGENTMARK_CODEX_SOURCE_HOME"), filepath.Join(home, ".codex")), "auth.json")
		isolated.installed = filepath.Join(isolated.dir, "auth.json")
		isolated.copied, err = os.ReadFile(isolated.source)
		if err != nil {
			return agentHome{}, fmt.Errorf("codex credentials: %w", err)
		}
		return isolated, os.WriteFile(isolated.installed, isolated.copied, 0o600)
	default:
		isolated.source = filepath.Join(firstNonEmpty(os.Getenv("AGENTMARK_CLAUDE_SOURCE_HOME"), filepath.Join(home, ".claude")), ".credentials.json")
		isolated.installed = filepath.Join(isolated.dir, ".credentials.json")
		isolated.copied, err = os.ReadFile(isolated.source)
		if err != nil {
			return agentHome{}, fmt.Errorf("claude credentials: %w", err)
		}
		oauthOnly, err := claudeOAuthOnly(isolated.copied, timeout)
		if err != nil {
			return agentHome{}, err
		}
		return isolated, os.WriteFile(isolated.installed, oauthOnly, 0o600)
	}
}

func claudeOAuthOnly(raw []byte, timeout time.Duration) ([]byte, error) {
	var credentials map[string]json.RawMessage
	if err := json.Unmarshal(raw, &credentials); err != nil {
		return nil, fmt.Errorf("claude credentials: %w", err)
	}
	oauth, ok := credentials["claudeAiOauth"]
	if !ok {
		return nil, errors.New("claude credentials: no claudeAiOauth entry")
	}
	var expiry struct {
		ExpiresAt int64 `json:"expiresAt"`
	}
	if err := json.Unmarshal(oauth, &expiry); err != nil {
		return nil, err
	}
	deadline := time.Now().Add(timeout + 10*time.Minute)
	if time.UnixMilli(expiry.ExpiresAt).Before(deadline) {
		return nil, fmt.Errorf("claude access token expires at %s, before this trial could finish; refresh the main login first so the isolated copy never rotates the refresh token", time.UnixMilli(expiry.ExpiresAt).Format(time.RFC3339))
	}
	return json.Marshal(map[string]json.RawMessage{"claudeAiOauth": oauth})
}

func (h agentHome) env() []string {
	isolatedGit := []string{"GIT_CONFIG_GLOBAL=" + filepath.Join(h.dir, "gitconfig"), "GIT_CONFIG_NOSYSTEM=1"}
	if h.harness == "codex" {
		return append(isolatedGit, "CODEX_HOME="+h.dir)
	}
	return append(isolatedGit, "CLAUDE_CONFIG_DIR="+h.dir)
}

func (h agentHome) syncRotatedCredentials() error {
	current, err := os.ReadFile(h.installed)
	if err != nil {
		return err
	}
	if h.harness == "claude" {
		var installed, refreshed map[string]json.RawMessage
		if err := json.Unmarshal(current, &refreshed); err != nil {
			return err
		}
		if err := json.Unmarshal(h.copied, &installed); err != nil {
			return err
		}
		if bytes.Equal(compactJSON(installed["claudeAiOauth"]), compactJSON(refreshed["claudeAiOauth"])) {
			return nil
		}
		installed["claudeAiOauth"] = refreshed["claudeAiOauth"]
		merged, err := json.Marshal(installed)
		if err != nil {
			return err
		}
		current = merged
	} else if bytes.Equal(current, h.copied) {
		return nil
	}
	source, err := os.ReadFile(h.source)
	if err != nil {
		return err
	}
	if !bytes.Equal(source, h.copied) {
		log.Printf("warning: %s credentials rotated inside the isolated home while %s changed too; leaving %s untouched, the main login may need a re-login", h.harness, h.source, h.source)
		return nil
	}
	info, err := os.Stat(h.source)
	if err != nil {
		return err
	}
	staging := h.source + ".agentmark-sync"
	if err := os.WriteFile(staging, current, info.Mode().Perm()); err != nil {
		return err
	}
	log.Printf("%s refreshed its OAuth tokens inside the isolated home; wrote the rotated tokens back to %s so the main login keeps working", h.harness, h.source)
	return os.Rename(staging, h.source)
}

func compactJSON(raw json.RawMessage) []byte {
	var buffer bytes.Buffer
	if json.Compact(&buffer, raw) != nil {
		return raw
	}
	return buffer.Bytes()
}

func (h agentHome) nativeTranscripts() ([]string, error) {
	subdir := "projects"
	if h.harness == "codex" {
		subdir = "sessions"
	}
	var found []string
	err := filepath.WalkDir(filepath.Join(h.dir, subdir), func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !entry.IsDir() && filepath.Ext(path) == ".jsonl" {
			found = append(found, path)
		}
		return nil
	})
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("%s wrote no native session under %s", h.harness, filepath.Join(h.dir, subdir))
	}
	sort.Strings(found)
	return found, err
}

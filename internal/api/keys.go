package api

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/pocketbase/pocketbase/core"
)

const serverKeyFile = "agentmark.key"

var keyCache sync.Map

func serverKey(app core.App) ([]byte, error) {
	path := filepath.Join(app.DataDir(), serverKeyFile)
	if cached, ok := keyCache.Load(path); ok {
		return cached.([]byte), nil
	}
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		raw = []byte(hex.EncodeToString(randomBytes(32)))
		file, createErr := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if errors.Is(createErr, fs.ErrExist) {
			raw, err = os.ReadFile(path)
		} else if createErr != nil {
			return nil, createErr
		} else {
			_, err = file.Write(raw)
			if closeErr := file.Close(); err == nil {
				err = closeErr
			}
		}
	}
	if err != nil {
		return nil, err
	}
	key := []byte(strings.TrimSpace(string(raw)))
	keyCache.Store(path, key)
	return key, nil
}

func keyedDigest(key []byte, parts ...string) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(strings.Join(parts, "\x00")))
	return mac.Sum(nil)
}

func MCPToken(app core.App, assignmentTaskID string) (string, error) {
	key, err := serverKey(app)
	if err != nil {
		return "", err
	}
	digest := keyedDigest(key, "mcp", assignmentTaskID)
	return MCPTokenPrefix + strings.ToLower(crockford.EncodeToString(digest)[:32]), nil
}

func seedTag(seed, assignmentTaskID string) string {
	return hex.EncodeToString(keyedDigest([]byte(seed), assignmentTaskID))[:16]
}

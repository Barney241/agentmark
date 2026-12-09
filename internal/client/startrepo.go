package client

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/Barney241/agentmark/internal/redact"
)

var ErrRedactedPatch = errors.New("the diff no longer applies after secrets were redacted")

func StartRepoKnows(ctx context.Context, dir, root string) redact.Known {
	seen := map[string]bool{}
	return func(value string) bool {
		if found, ok := seen[value]; ok {
			return found
		}
		_, err := Git{Dir: dir}.Run(ctx, "grep", "-q", "-F", "-e", value, root, "--")
		seen[value] = err == nil
		return err == nil
	}
}

func CheckPatchApplies(ctx context.Context, dir, root string, patch []byte) error {
	if len(patch) == 0 {
		return nil
	}
	scratch, err := os.MkdirTemp("", "agentmark-apply-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(scratch)
	patchFile := filepath.Join(scratch, "submission.patch")
	if err := os.WriteFile(patchFile, patch, 0o600); err != nil {
		return err
	}
	git := Git{Dir: dir, ExtraEnv: []string{"GIT_INDEX_FILE=" + filepath.Join(scratch, "index")}}
	if _, err := git.Run(ctx, "read-tree", root); err != nil {
		return err
	}
	if _, err := git.Run(ctx, "apply", "--cached", "--check", patchFile); err != nil {
		return fmt.Errorf("%w: %v", ErrRedactedPatch, err)
	}
	return nil
}

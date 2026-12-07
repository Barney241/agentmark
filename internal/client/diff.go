package client

import (
	"context"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/Barney241/agentmark/internal/model"
)

const (
	HugeFileBytes   = 1 << 20
	NoteBinary      = "binary, not uploaded"
	NoteHuge        = "over 1 MB, not uploaded"
	resetBatchPaths = 200
)

var (
	agentConfigNames = map[string]bool{"CLAUDE.md": true, "AGENTS.md": true, "GEMINI.md": true, ".mcp.json": true, ".cursorrules": true, ".windsurfrules": true}
	agentConfigDirs  = map[string]bool{".claude": true, ".cursor": true, ".codex": true}
	editorNames      = map[string]bool{".DS_Store": true}
	editorDirs       = map[string]bool{".vscode": true, ".idea": true}
	agentConfigPaths = map[string]bool{".github/copilot-instructions.md": true}
)

type FileChange struct {
	Path    string `json:"path"`
	Added   int    `json:"added"`
	Removed int    `json:"removed"`
	Note    string `json:"note,omitempty"`
}

type Diff struct {
	Patch []byte          `json:"-"`
	Stats model.DiffStats `json:"diff_stats"`
	Files []FileChange    `json:"files"`
}

func (d Diff) Empty() bool { return len(d.Stats.Paths) == 0 }

type pathKind int

const (
	inScope pathKind = iota
	agentConfig
	ignoredConfig
)

func classify(p string) pathKind {
	if p == TaskFile || p == MetaDir || strings.HasPrefix(p, MetaDir+"/") {
		return ignoredConfig
	}
	if agentConfigPaths[p] {
		return agentConfig
	}
	segments := strings.Split(p, "/")
	for _, dir := range segments[:len(segments)-1] {
		if agentConfigDirs[dir] {
			return agentConfig
		}
		if editorDirs[dir] {
			return ignoredConfig
		}
	}
	base := path.Base(p)
	switch {
	case agentConfigNames[base]:
		return agentConfig
	case editorNames[base]:
		return ignoredConfig
	}
	return inScope
}

func BuildDiff(ctx context.Context, dir, root string) (Diff, error) {
	scratch, err := os.MkdirTemp("", "agentmark-index-*")
	if err != nil {
		return Diff{}, err
	}
	defer os.RemoveAll(scratch)
	git := Git{Dir: dir, ExtraEnv: []string{"GIT_INDEX_FILE=" + filepath.Join(scratch, "index")}}
	if _, err := git.Run(ctx, "read-tree", root); err != nil {
		return Diff{}, err
	}
	if _, err := git.Run(ctx, "add", "-A", "--", "."); err != nil {
		return Diff{}, err
	}
	numstat, err := git.Run(ctx, "diff", "--cached", "--no-renames", "--numstat", "-z", root)
	if err != nil {
		return Diff{}, err
	}
	diff := Diff{Stats: model.DiffStats{Paths: []string{}, SetupFiles: []string{}}, Files: []FileChange{}}
	var dropped []string
	for _, change := range parseNumstat(numstat) {
		switch classify(change.Path) {
		case agentConfig:
			diff.Stats.SetupFiles = append(diff.Stats.SetupFiles, change.Path)
			dropped = append(dropped, change.Path)
			continue
		case ignoredConfig:
			dropped = append(dropped, change.Path)
			continue
		}
		if change.Note == "" && oversized(dir, change.Path) {
			change.Note = NoteHuge
		}
		if change.Note != "" {
			dropped = append(dropped, change.Path)
		} else {
			diff.Stats.Added += change.Added
			diff.Stats.Removed += change.Removed
		}
		diff.Stats.Paths = append(diff.Stats.Paths, change.Path)
		diff.Files = append(diff.Files, change)
	}
	diff.Stats.Files = len(diff.Stats.Paths)
	for start := 0; start < len(dropped); start += resetBatchPaths {
		batch := dropped[start:min(start+resetBatchPaths, len(dropped))]
		if _, err := git.Run(ctx, append([]string{"reset", "-q", root, "--"}, batch...)...); err != nil {
			return Diff{}, err
		}
	}
	patch, err := git.Run(ctx, "diff", "--cached", "--no-renames", "--no-ext-diff", "--no-textconv", "--full-index", "--no-color", "--src-prefix=a/", "--dst-prefix=b/", root)
	if err != nil {
		return Diff{}, err
	}
	diff.Patch = []byte(patch)
	return diff, nil
}

func parseNumstat(out string) []FileChange {
	var changes []FileChange
	for record := range strings.SplitSeq(out, "\x00") {
		fields := strings.SplitN(record, "\t", 3)
		if len(fields) != 3 || fields[2] == "" {
			continue
		}
		change := FileChange{Path: fields[2]}
		if fields[0] == "-" && fields[1] == "-" {
			change.Note = NoteBinary
		} else {
			change.Added, _ = strconv.Atoi(fields[0])
			change.Removed, _ = strconv.Atoi(fields[1])
		}
		changes = append(changes, change)
	}
	return changes
}

func oversized(dir, rel string) bool {
	info, err := os.Lstat(filepath.Join(dir, filepath.FromSlash(rel)))
	return err == nil && info.Mode().IsRegular() && info.Size() > HugeFileBytes
}

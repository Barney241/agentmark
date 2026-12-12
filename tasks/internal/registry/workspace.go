package registry

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/Barney241/agentmark/tasks/internal/scoring"
)

var skippedDirs = map[string]bool{"node_modules": true, ".git": true, ".agentmark": true}

type Variant int

const (
	Starting Variant = iota
	Reference
)

type Mode string

const (
	HostMode   Mode = "host"
	DockerMode Mode = "docker"
)

func (t Task) Prepare(dst string, variant Variant) error {
	if err := CopyTree(t.Path("repo"), dst); err != nil {
		return fmt.Errorf("copy repo: %w", err)
	}
	if variant == Reference {
		if err := ApplyPatch(dst, t.Path("solution.patch")); err != nil {
			return err
		}
	}
	return t.OverlayHidden(dst)
}

func (t Task) OverlayHidden(dst string) error {
	if err := CopyTree(t.Path("hidden"), dst); err != nil {
		return fmt.Errorf("overlay hidden: %w", err)
	}
	return nil
}

func (t Task) RestoreProtected(dst string) error {
	for _, protected := range t.ProtectedPaths {
		if err := copyFile(t.Path("repo", protected), filepath.Join(dst, protected)); err != nil {
			return fmt.Errorf("restore %s: %w", protected, err)
		}
	}
	return nil
}

func (t Task) Executor(mode Mode, workspace string, limits scoring.Limits, deadline time.Time) (scoring.Executor, func(), error) {
	if mode == DockerMode {
		session, err := scoring.Docker{Root: workspace, Image: t.Image, Deps: t.Deps, Limits: limits}.Start(deadline)
		if err != nil {
			return nil, nil, err
		}
		return session, session.Close, nil
	}
	if err := t.LinkHostDeps(workspace); err != nil {
		return nil, nil, err
	}
	return scoring.Host{Root: workspace}, func() {}, nil
}

func (t Task) ScoreHidden(mode Mode, workspace string) (scoring.Score, error) {
	executor, closeExecutor, err := t.Executor(mode, workspace, t.Sandbox, time.Now().Add(t.Sandbox.Timeout))
	if err != nil {
		return scoring.Score{}, err
	}
	defer closeExecutor()
	return scoring.HiddenScore(executor, t.Path("hidden"), t.Runners)
}

func (t Task) RunSuites(mode Mode, workspace string) (string, error) {
	executor, closeExecutor, err := t.Executor(mode, workspace, scoring.IsolationOnly, time.Time{})
	if err != nil {
		return "", err
	}
	defer closeExecutor()
	var combined strings.Builder
	for _, runner := range t.Runners {
		targets := runner.Suite
		args := []string{"go", "test", "-count=1"}
		if runner.Kind == scoring.KindVitest {
			args = []string{"npx", "vitest", "run"}
		}
		if len(targets) == 0 && runner.Kind == scoring.KindGo {
			targets = []string{"./..."}
		}
		args = append(args, targets...)
		output, err := executor.Run(runner.Dir, 15*time.Minute, args...)
		combined.WriteString(output)
		if err != nil {
			return combined.String(), fmt.Errorf("%s suite in %q: %w", runner.Kind, runner.Dir, err)
		}
	}
	return combined.String(), nil
}

var depLocks sync.Map

func (t Task) LinkHostDeps(workspace string) error {
	if fileExists(filepath.Join(workspace, "pnpm-lock.yaml")) {
		return installPnpmWorkspace(workspace)
	}
	for _, dep := range t.Deps {
		cached, err := t.hostDepCache(dep)
		if err != nil {
			return err
		}
		link := filepath.Join(workspace, dep)
		if err := os.RemoveAll(link); err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
			return err
		}
		if err := os.Symlink(cached, link); err != nil {
			return err
		}
	}
	return nil
}

func installPnpmWorkspace(workspace string) error {
	output, err := Run(workspace, 10*time.Minute, "env", "COREPACK_ENABLE_DOWNLOAD_PROMPT=0", "corepack", "pnpm", "install", "--frozen-lockfile", "--offline", "--ignore-scripts", "--reporter=silent")
	if err != nil {
		return fmt.Errorf("pnpm install in %s: %w\n%s", workspace, err, output)
	}
	return nil
}

func (t Task) hostDepCache(dep string) (string, error) {
	packageDir := t.Path("repo", filepath.Dir(dep))
	lock, err := os.ReadFile(filepath.Join(packageDir, "package-lock.json"))
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(lock)
	base, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	root := filepath.Join(base, "agentmark-tasks", "deps", t.ID+"-"+hex.EncodeToString(sum[:8]))
	cached := filepath.Join(root, dep)
	mutex, _ := depLocks.LoadOrStore(cached, &sync.Mutex{})
	mutex.(*sync.Mutex).Lock()
	defer mutex.(*sync.Mutex).Unlock()
	if dirExists(cached) {
		return cached, nil
	}
	staging, err := os.MkdirTemp(base, "agentmark-deps-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(staging)
	for _, name := range []string{"package.json", "package-lock.json"} {
		if err := copyFile(filepath.Join(packageDir, name), filepath.Join(staging, name)); err != nil {
			return "", err
		}
	}
	if output, err := Run(staging, 10*time.Minute, "npm", "ci", "--prefer-offline", "--no-audit", "--no-fund", "--loglevel=error"); err != nil {
		return "", fmt.Errorf("npm ci for %s: %w\n%s", dep, err, output)
	}
	if err := os.MkdirAll(filepath.Dir(cached), 0o755); err != nil {
		return "", err
	}
	if err := os.Rename(filepath.Join(staging, "node_modules"), cached); err != nil {
		return "", err
	}
	return cached, nil
}

func (t Task) EnsureImage() error {
	if fileExists(t.Path("Dockerfile")) {
		if output, err := Run(t.Dir, 20*time.Minute, "docker", "build", "-q", "-t", t.Image, "."); err != nil {
			return fmt.Errorf("docker build %s: %w\n%s", t.Image, err, output)
		}
		return nil
	}
	if _, err := Run(t.Dir, time.Minute, "docker", "image", "inspect", t.Image); err == nil {
		return nil
	}
	if output, err := Run(t.Dir, 10*time.Minute, "docker", "pull", "-q", t.Image); err != nil {
		return fmt.Errorf("docker pull %s: %w\n%s", t.Image, err, output)
	}
	return nil
}

func DockerAvailable() bool {
	_, err := Run(".", 30*time.Second, "docker", "info", "--format", "{{.ServerVersion}}")
	return err == nil
}

func ApplyPatch(dir, patch string) error {
	absolute, err := filepath.Abs(patch)
	if err != nil {
		return err
	}
	output, err := Run(dir, 2*time.Minute, "git", "apply", "--whitespace=nowarn", absolute)
	if err != nil {
		return fmt.Errorf("apply %s: %w\n%s", filepath.Base(patch), err, output)
	}
	return nil
}

func PatchedFiles(patch string) ([]string, error) {
	absolute, err := filepath.Abs(patch)
	if err != nil {
		return nil, err
	}
	output, err := Run(os.TempDir(), time.Minute, "git", "apply", "--numstat", absolute)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w\n%s", filepath.Base(patch), err, output)
	}
	var files []string
	for line := range strings.SplitSeq(strings.TrimSpace(output), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 3 {
			files = append(files, fields[2])
		}
	}
	return files, nil
}

func InstallNodeDeps(root string) error {
	for _, dir := range findMarkers(root, "package.json") {
		if output, err := Run(dir, 10*time.Minute, "npm", "ci", "--prefer-offline", "--no-audit", "--no-fund", "--loglevel=error"); err != nil {
			return fmt.Errorf("npm ci in %s: %w\n%s", dir, err, output)
		}
	}
	return nil
}

func findMarkers(root, marker string) []string {
	var dirs []string
	filepath.WalkDir(root, func(current string, entry fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if entry.IsDir() && skippedDirs[entry.Name()] {
			return filepath.SkipDir
		}
		if !entry.IsDir() && entry.Name() == marker {
			dirs = append(dirs, filepath.Dir(current))
		}
		return nil
	})
	return dirs
}

func CopyTree(src, dst string) error {
	return filepath.WalkDir(src, func(current string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		relative, err := filepath.Rel(src, current)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, relative)
		if entry.IsDir() {
			if skippedDirs[entry.Name()] && current != src {
				return filepath.SkipDir
			}
			return os.MkdirAll(target, 0o755)
		}
		if !entry.Type().IsRegular() {
			return nil
		}
		return copyFile(current, target)
	})
}

func copyFile(src, dst string) error {
	info, err := os.Stat(src)
	if err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, info.Mode().Perm())
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

func Run(dir string, timeout time.Duration, name string, args ...string) (string, error) {
	command := exec.Command(name, args...)
	command.Dir = dir
	command.Env = scoring.HostEnvironment()
	var output bytes.Buffer
	command.Stdout = &output
	command.Stderr = &output
	if err := command.Start(); err != nil {
		return "", err
	}
	done := make(chan error, 1)
	go func() { done <- command.Wait() }()
	select {
	case err := <-done:
		return output.String(), err
	case <-time.After(timeout):
		command.Process.Kill()
		<-done
		return output.String(), fmt.Errorf("%s %s: timed out after %s", name, strings.Join(args, " "), timeout)
	}
}

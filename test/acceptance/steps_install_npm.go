package acceptance

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/cucumber/godog"

	"github.com/Barney241/agentmark/internal/packtest"
)

const npmPackageName = "@barney241/agentmark"

func (w *world) registerInstallNpm(sc *godog.ScenarioContext) {
	sc.Step(`^Node.js is installed$`, w.nodeInstalled)
	sc.Step(`^I run "npx @barney241/agentmark ([^"]*)"$`, w.runNpx)
	sc.Step(`^the archive for this machine is downloaded and its SHA-256 matches checksums.txt$`, w.nativeArchiveDownloadedAndVerified)
	sc.Step(`^the binary is cached under the user cache directory and nothing is installed to "([^"]*)"$`, w.cachedNotInstalled)
}

func (w *world) nodeInstalled() error {
	if _, err := exec.LookPath("node"); err != nil {
		return fmt.Errorf("%w: node is not on PATH, so the %s wrapper cannot run", godog.ErrSkip, npmPackageName)
	}
	return nil
}

func (w *world) runNpx(args string) error {
	if err := w.ensureInstallServer(); err != nil {
		return err
	}
	iw := w.install()
	entry, err := stageNpmPackage(filepath.Join(w.root, "npm-package"), release.version())
	if err != nil {
		return err
	}
	iw.runs = nil
	run, err := iw.runOnHost("node " + shellQuote(entry) + " " + iw.localize(args))
	if err != nil {
		return err
	}
	run.where = "npx " + npmPackageName
	run.binDir = iw.npmCacheDir()
	run.binSHA, _ = fileSHA256(filepath.Join(run.binDir, iw.target.binaryName()))
	iw.runs = append(iw.runs, run)
	return nil
}

func stageNpmPackage(dir, version string) (string, error) {
	if err := os.CopyFS(dir, os.DirFS(filepath.Join(packtest.RepoRoot(), "npm"))); err != nil {
		return "", err
	}
	manifestPath := filepath.Join(dir, "package.json")
	raw, err := os.ReadFile(manifestPath)
	if err != nil {
		return "", err
	}
	manifest := map[string]any{}
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return "", err
	}
	if manifest["name"] != npmPackageName {
		return "", fmt.Errorf("npm/package.json is %v, want %s", manifest["name"], npmPackageName)
	}
	manifest["version"] = version
	if raw, err = json.Marshal(manifest); err != nil {
		return "", err
	}
	if err := os.WriteFile(manifestPath, raw, 0o644); err != nil {
		return "", err
	}
	return filepath.Join(dir, "bin", "agentmark.js"), nil
}

func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", `'\''`) + "'"
}

func (iw *installWorld) npmCacheDir() string {
	root := filepath.Join(iw.home, ".cache")
	if runtime.GOOS == "darwin" {
		root = filepath.Join(iw.home, "Library", "Caches")
	}
	return filepath.Join(root, "agentmark", release.version())
}

func (w *world) nativeArchiveDownloadedAndVerified() error {
	iw := w.install()
	return w.archiveDownloadedAndVerified(iw.target.archiveName(release.version()))
}

func (w *world) cachedNotInstalled(dir string) error {
	iw := w.install()
	installed := filepath.Join(w.hostPath(dir), iw.target.binaryName())
	if _, err := os.Stat(installed); !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("%s exists; the npm wrapper must only cache the binary", installed)
	}
	return iw.eachRun(func(run installRun) error {
		if run.binSHA == "" {
			return fmt.Errorf("no binary cached in %s", run.binDir)
		}
		return executable(filepath.Join(run.binDir, iw.target.binaryName()))
	})
}

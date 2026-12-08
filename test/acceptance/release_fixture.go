package acceptance

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/Barney241/agentmark/internal/packtest"
)

type platform struct{ os, arch string }

func (p platform) String() string { return p.os + "/" + p.arch }

func (p platform) binaryName() string {
	if p.os == "windows" {
		return "agentmark.exe"
	}
	return "agentmark"
}

func (p platform) archiveName(version string) string {
	extension := ".tar.gz"
	if p.os == "windows" {
		extension = ".zip"
	}
	return fmt.Sprintf("agentmark_%s_%s_%s%s", version, p.os, p.arch, extension)
}

var releasePlatforms = []platform{
	{"linux", "amd64"}, {"linux", "arm64"}, {"darwin", "amd64"}, {"darwin", "arm64"}, {"windows", "amd64"},
}

type releaseFixture struct {
	tag          string
	dir          string
	binarySHA256 map[platform]string
}

func (r *releaseFixture) version() string { return strings.TrimPrefix(r.tag, "v") }

func (r *releaseFixture) assetPath(name string) string { return filepath.Join(r.dir, r.tag, name) }

var (
	releaseOnce sync.Once
	release     *releaseFixture
	releaseErr  error
)

func releaseFor(tag string) (*releaseFixture, error) {
	releaseOnce.Do(func() { release, releaseErr = buildRelease(tag) })
	if releaseErr == nil && release.tag != tag {
		return nil, fmt.Errorf("release fixture is %s, scenario wants %s", release.tag, tag)
	}
	return release, releaseErr
}

func removeReleaseFixture() {
	if release != nil {
		_ = os.RemoveAll(release.dir)
	}
}

func buildRelease(tag string) (*releaseFixture, error) {
	dir, err := os.MkdirTemp("", "agentmark-release-")
	if err != nil {
		return nil, err
	}
	fixture := &releaseFixture{tag: tag, dir: dir, binarySHA256: map[platform]string{}}
	if err := os.MkdirAll(filepath.Join(dir, tag), 0o755); err != nil {
		return nil, err
	}
	var sums []string
	for _, target := range releasePlatforms {
		binary := filepath.Join(dir, "build", target.os+"_"+target.arch, target.binaryName())
		if err := buildCLIFor(target, fixture.version(), binary); err != nil {
			return nil, err
		}
		if fixture.binarySHA256[target], err = fileSHA256(binary); err != nil {
			return nil, err
		}
		archive := target.archiveName(fixture.version())
		if err := packArchive(binary, fixture.assetPath(archive)); err != nil {
			return nil, err
		}
		sum, err := fileSHA256(fixture.assetPath(archive))
		if err != nil {
			return nil, err
		}
		sums = append(sums, sum+"  "+archive)
	}
	sort.Strings(sums)
	return fixture, os.WriteFile(fixture.assetPath("checksums.txt"), []byte(strings.Join(sums, "\n")+"\n"), 0o644)
}

func buildCLIFor(target platform, version, out string) error {
	ctx, cancel := context.WithTimeout(context.Background(), cliBuildWait)
	defer cancel()
	cmd := exec.CommandContext(ctx, "go", "build", "-trimpath", "-ldflags", "-s -w -X main.version="+version, "-o", out, "./cmd/agentmark")
	cmd.Dir = packtest.RepoRoot()
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS="+target.os, "GOARCH="+target.arch)
	if output, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("build agentmark for %s: %w: %s", target, err, output)
	}
	return nil
}

func packArchive(binary, archive string) error {
	content, err := os.ReadFile(binary)
	if err != nil {
		return err
	}
	file, err := os.Create(archive)
	if err != nil {
		return err
	}
	defer file.Close()
	if strings.HasSuffix(archive, ".zip") {
		return packZip(file, filepath.Base(binary), content)
	}
	return packTarGz(file, filepath.Base(binary), content)
}

func packZip(out io.Writer, name string, content []byte) error {
	archive := zip.NewWriter(out)
	entry, err := archive.Create(name)
	if err != nil {
		return err
	}
	if _, err := entry.Write(content); err != nil {
		return err
	}
	return archive.Close()
}

func packTarGz(out io.Writer, name string, content []byte) error {
	compressed := gzip.NewWriter(out)
	archive := tar.NewWriter(compressed)
	if err := archive.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(content))}); err != nil {
		return err
	}
	if _, err := archive.Write(content); err != nil {
		return err
	}
	if err := archive.Close(); err != nil {
		return err
	}
	return compressed.Close()
}

func fileSHA256(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

type releaseServer struct {
	*httptest.Server
	fixture  *releaseFixture
	mu       sync.Mutex
	fetched  []string
	tampered bool
}

func newReleaseServer(fixture *releaseFixture) *releaseServer {
	s := &releaseServer{fixture: fixture}
	s.Server = httptest.NewServer(http.HandlerFunc(s.serveAsset))
	return s
}

func (s *releaseServer) serveAsset(rw http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	s.fetched = append(s.fetched, r.URL.Path)
	tampered := s.tampered
	s.mu.Unlock()
	name := filepath.Base(r.URL.Path)
	if r.URL.Path != "/"+s.fixture.tag+"/"+name {
		http.NotFound(rw, r)
		return
	}
	content, err := os.ReadFile(s.fixture.assetPath(name))
	if err != nil {
		http.NotFound(rw, r)
		return
	}
	if tampered && name != "checksums.txt" {
		content = append(content, 0)
	}
	_, _ = rw.Write(content)
}

func (s *releaseServer) tamper() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tampered = true
}

func (s *releaseServer) served(asset string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, path := range s.fetched {
		if path == "/"+s.fixture.tag+"/"+asset {
			return true
		}
	}
	return false
}

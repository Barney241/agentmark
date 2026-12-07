package acceptance

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/cucumber/godog"

	"github.com/Barney241/agentmark/internal/packtest"
)

const (
	dockerEnv       = "AGENTMARK_ACCEPTANCE_DOCKER"
	acceptanceImage = "agentmark:acceptance"
	dockerSocket    = "/var/run/docker.sock"
)

type composeProject struct {
	name       string
	secretsDir string
	tasksDir   string
	port       int
	version    string
}

func requireDocker() error {
	if os.Getenv(dockerEnv) != "1" {
		return fmt.Errorf("%w: set %s=1 to run docker scenarios", godog.ErrSkip, dockerEnv)
	}
	return nil
}

func (w *world) newCompose() (*composeProject, error) {
	if err := requireDocker(); err != nil {
		return nil, err
	}
	if err := os.Chmod(w.root, 0o755); err != nil {
		return nil, err
	}
	port, err := freePort()
	if err != nil {
		return nil, err
	}
	project := &composeProject{
		name:       fmt.Sprintf("agentmark-acceptance-%d", port),
		secretsDir: filepath.Join(w.root, "secrets"),
		tasksDir:   w.packDir,
		port:       port,
		version:    "acceptance",
	}
	if err := os.MkdirAll(project.secretsDir, 0o755); err != nil {
		return nil, err
	}
	w.compose = project
	w.cleanups = append(w.cleanups, project.down)
	return project, nil
}

func freePort() (int, error) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer listener.Close()
	return listener.Addr().(*net.TCPAddr).Port, nil
}

func (c *composeProject) env() []string {
	return append(os.Environ(),
		"AGENTMARK_PORT="+strconv.Itoa(c.port),
		"AGENTMARK_PUBLIC_URL="+c.baseURL(),
		"AGENTMARK_SECRETS_PATH="+c.secretsDir,
		"AGENTMARK_TASKS_PATH="+c.tasksDir,
		"AGENTMARK_IMAGE="+acceptanceImage,
		"AGENTMARK_VERSION="+c.version,
		"DOCKER_GID="+dockerGroupID(),
	)
}

func dockerGroupID() string {
	info, err := os.Stat(dockerSocket)
	if err != nil {
		return "0"
	}
	if stat, ok := info.Sys().(*syscall.Stat_t); ok {
		return strconv.FormatUint(uint64(stat.Gid), 10)
	}
	return "0"
}

func (c *composeProject) baseURL() string { return fmt.Sprintf("http://127.0.0.1:%d", c.port) }

func (c *composeProject) compose(args ...string) (string, error) {
	full := append([]string{"compose", "-p", c.name, "-f", filepath.Join(packtest.RepoRoot(), "compose.yaml")}, args...)
	cmd := exec.Command("docker", full...)
	cmd.Dir = packtest.RepoRoot()
	cmd.Env = c.env()
	out, err := cmd.CombinedOutput()
	if err != nil {
		return string(out), fmt.Errorf("docker %s: %w\n%s", strings.Join(full, " "), err, out)
	}
	return string(out), nil
}

func (c *composeProject) up() error {
	_, err := c.compose("up", "-d", "--build", "--wait", "--wait-timeout", "180")
	return err
}

func (c *composeProject) down() {
	_, _ = c.compose("down", "-v", "--remove-orphans")
}

func (c *composeProject) logs() (string, error) {
	return c.compose("logs", "--no-color", "agentmarkd")
}

func (c *composeProject) get(path string) (int, []byte, error) {
	client := http.Client{Timeout: 10 * time.Second}
	resp, err := client.Get(c.baseURL() + path)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	return resp.StatusCode, body, err
}

func (c *composeProject) containerMounts() ([]dockerMount, error) {
	id, err := c.compose("ps", "-q", "agentmarkd")
	if err != nil {
		return nil, err
	}
	out, err := docker("inspect", "-f", "{{json .Mounts}}", strings.TrimSpace(id))
	if err != nil {
		return nil, err
	}
	var mounts []dockerMount
	return mounts, json.Unmarshal([]byte(out), &mounts)
}

type dockerMount struct {
	Destination string
	RW          bool
}

func docker(args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	var out bytes.Buffer
	cmd := exec.CommandContext(ctx, "docker", args...)
	cmd.Dir = packtest.RepoRoot()
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Run(); err != nil {
		return out.String(), fmt.Errorf("docker %s: %w\n%s", strings.Join(args, " "), err, out.String())
	}
	return out.String(), nil
}

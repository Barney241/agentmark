package harness

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"
	"time"
)

const (
	serverBootWait = 60 * time.Second
	buildWait      = 5 * time.Minute
	AdminSecret    = "e2e-admin-secret-0123456789abcdef"
)

type Binaries struct {
	Server string
	CLI    string
}

func Build(ctx context.Context, repoRoot, outDir, version string) (Binaries, error) {
	ctx, cancel := context.WithTimeout(ctx, buildWait)
	defer cancel()
	bins := Binaries{Server: filepath.Join(outDir, "agentmarkd"), CLI: filepath.Join(outDir, "agentmark")}
	for out, pkg := range map[string]string{bins.Server: "./cmd/agentmarkd", bins.CLI: "./cmd/agentmark"} {
		cmd := exec.CommandContext(ctx, "go", "build", "-trimpath", "-ldflags", "-X main.version="+version, "-o", out, pkg)
		cmd.Dir = repoRoot
		cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
		if output, err := cmd.CombinedOutput(); err != nil {
			return bins, fmt.Errorf("build %s: %w: %s", pkg, err, output)
		}
	}
	return bins, nil
}

type ServerConfig struct {
	Binary      string
	DataDir     string
	TasksDir    string
	ExamplesDir string
	Env         []string
}

type Server struct {
	URL  string
	cmd  *exec.Cmd
	log  *lockedBuffer
	done chan error
}

type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func freePort() (int, error) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer listener.Close()
	return listener.Addr().(*net.TCPAddr).Port, nil
}

func StartServer(ctx context.Context, cfg ServerConfig) (*Server, error) {
	port, err := freePort()
	if err != nil {
		return nil, err
	}
	address := "127.0.0.1:" + strconv.Itoa(port)
	server := &Server{URL: "http://" + address, log: &lockedBuffer{}, done: make(chan error, 1)}
	server.cmd = exec.Command(cfg.Binary, "serve", "--http", address, "--dir", cfg.DataDir)
	server.cmd.Env = append(baseEnv(),
		"AGENTMARK_PUBLIC_URL="+server.URL,
		"AGENTMARK_TASKS_DIR="+cfg.TasksDir,
		"AGENTMARK_EXAMPLES_DIR="+cfg.ExamplesDir,
		"AGENTMARK_ADMIN_SECRET="+AdminSecret,
	)
	server.cmd.Env = append(server.cmd.Env, cfg.Env...)
	server.cmd.Stdout, server.cmd.Stderr = server.log, server.log
	if err := server.cmd.Start(); err != nil {
		return nil, err
	}
	go func() { server.done <- server.cmd.Wait() }()
	if err := server.waitReady(ctx); err != nil {
		server.Stop()
		return nil, fmt.Errorf("%w\n%s", err, server.Log())
	}
	return server, nil
}

func baseEnv() []string {
	var env []string
	for _, name := range []string{"PATH", "HOME", "TMPDIR", "DOCKER_HOST", "DOCKER_CONFIG"} {
		if value, ok := os.LookupEnv(name); ok {
			env = append(env, name+"="+value)
		}
	}
	return env
}

func (s *Server) waitReady(ctx context.Context) error {
	deadline := time.Now().Add(serverBootWait)
	for time.Now().Before(deadline) {
		select {
		case err := <-s.done:
			return fmt.Errorf("agentmarkd exited during boot: %v", err)
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
		response, err := http.Get(s.URL + "/api/am/version")
		if err == nil {
			response.Body.Close()
			if response.StatusCode == http.StatusOK {
				return nil
			}
		}
	}
	return errors.New("agentmarkd did not answer /api/am/version in time")
}

func (s *Server) Log() string { return s.log.String() }

func (s *Server) Stop() {
	if s.cmd == nil || s.cmd.Process == nil {
		return
	}
	_ = s.cmd.Process.Signal(os.Interrupt)
	select {
	case <-s.done:
	case <-time.After(10 * time.Second):
		_ = s.cmd.Process.Kill()
		<-s.done
	}
	s.cmd = nil
}

package scoring

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"time"
)

type Host struct {
	Root string
}

func (h Host) Run(dir string, timeout time.Duration, args ...string) (string, error) {
	return run(filepath.Join(h.Root, filepath.FromSlash(dir)), timeout, args...)
}

func (h Host) ReadFile(relative string) ([]byte, error) {
	return os.ReadFile(filepath.Join(h.Root, filepath.FromSlash(relative)))
}

type Limits struct {
	Tmp     string
	Memory  string
	CPUs    int
	Pids    int
	Timeout time.Duration
}

var DefaultLimits = Limits{Tmp: "320m", Memory: "1g", CPUs: 1, Pids: 256, Timeout: 300 * time.Second}

var IsolationOnly = Limits{}

func (l Limits) dockerFlags() []string {
	tmpfs := "/tmp:exec,mode=1777"
	if l.Tmp != "" {
		tmpfs += ",size=" + l.Tmp
	}
	flags := []string{"--tmpfs", tmpfs}
	if l.Memory != "" {
		flags = append(flags, "--memory", l.Memory, "--memory-swap", l.Memory)
	}
	if l.CPUs > 0 {
		flags = append(flags, "--cpus", fmt.Sprint(l.CPUs))
	}
	if l.Pids > 0 {
		flags = append(flags, "--pids-limit", fmt.Sprint(l.Pids))
	}
	return flags
}

type Docker struct {
	Root   string
	Image  string
	Deps   []string
	Limits Limits
}

const workMount = "/work"

type DockerSession struct {
	docker    Docker
	container string
	deadline  time.Time
}

func (d Docker) Start(deadline time.Time) (*DockerSession, error) {
	command := []string{"docker", "run", "-d", "--rm", "--network", "none",
		"--label", "agentmark.validate=1",
		"--user", fmt.Sprintf("%d:%d", os.Getuid(), os.Getgid()),
		"--read-only",
		"--cap-drop", "ALL", "--security-opt", "no-new-privileges",
	}
	command = append(command, d.Limits.dockerFlags()...)
	command = append(command,
		"-e", "HOME=/tmp", "-e", "XDG_CACHE_HOME=/tmp/cache", "-e", "GOCACHE=/tmp/go-build",
		"-e", "npm_config_cache=/tmp/npm", "-e", "GOPROXY=off", "-e", "GOTOOLCHAIN=local", "-e", "CI=1",
		"-v", d.Root+":"+workMount,
		"-w", workMount,
		d.Image,
		"sh", "-c", d.linkDepsScript()+"exec tail -f /dev/null")
	output, err := run(d.Root, 5*time.Minute, command...)
	if err != nil {
		return nil, fmt.Errorf("start grading container: %w\n%s", err, output)
	}
	return &DockerSession{docker: d, container: strings.TrimSpace(lastLine(output)), deadline: deadline}, nil
}

func (s *DockerSession) Run(dir string, timeout time.Duration, args ...string) (string, error) {
	if !s.deadline.IsZero() {
		remaining := time.Until(s.deadline)
		if remaining <= 0 {
			return "", fmt.Errorf("sandbox timeout of %s exhausted before %s", s.docker.Limits.Timeout, strings.Join(args, " "))
		}
		timeout = min(timeout, remaining)
	}
	command := append([]string{"docker", "exec", "-w", path.Join(workMount, cleanDir(dir)), s.container}, args...)
	output, err := run(s.docker.Root, timeout, command...)
	if err != nil && s.oomKilled() {
		return output, fmt.Errorf("%s: out of memory under the %s sandbox limit: %w", strings.Join(args, " "), s.docker.Limits.Memory, err)
	}
	return output, err
}

func (s *DockerSession) ReadFile(relative string) ([]byte, error) {
	return os.ReadFile(filepath.Join(s.docker.Root, filepath.FromSlash(relative)))
}

func (s *DockerSession) Close() {
	run(s.docker.Root, time.Minute, "docker", "rm", "-f", s.container)
}

func (s *DockerSession) oomKilled() bool {
	output, err := run(s.docker.Root, time.Minute, "docker", "inspect", "-f", "{{.State.OOMKilled}}", s.container)
	return err == nil && strings.TrimSpace(output) == "true"
}

func lastLine(output string) string {
	lines := strings.Split(strings.TrimSpace(output), "\n")
	return lines[len(lines)-1]
}

func (d Docker) linkDepsScript() string {
	var script strings.Builder
	for _, dep := range d.Deps {
		target := path.Join(workMount, cleanDir(dep))
		source := path.Join("/deps", cleanDir(dep))
		fmt.Fprintf(&script, "rm -rf %q && mkdir -p %q && ln -s %q %q && ", target, path.Dir(target), source, target)
	}
	return script.String()
}

func run(dir string, timeout time.Duration, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	command := exec.CommandContext(ctx, args[0], args[1:]...)
	command.Dir = dir
	command.Env = HostEnvironment()
	command.WaitDelay = 10 * time.Second
	var output bytes.Buffer
	command.Stdout = &output
	command.Stderr = &output
	err := command.Run()
	if ctx.Err() != nil {
		return output.String(), fmt.Errorf("%s: timed out after %s", strings.Join(args, " "), timeout)
	}
	return output.String(), err
}

func HostEnvironment() []string {
	var env []string
	for _, entry := range os.Environ() {
		if !strings.HasPrefix(entry, "GOFLAGS=") {
			env = append(env, entry)
		}
	}
	return append(env, "GOFLAGS=-mod=mod", "CI=1", "NO_COLOR=1", "FORCE_COLOR=0")
}

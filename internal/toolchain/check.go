package toolchain

import (
	"context"
	"os"
	"os/exec"
	"runtime"
	"time"
)

const probeTimeout = 10 * time.Second

type State string

const (
	Found         State = "ok"
	Missing       State = "missing"
	TooOld        State = "too old"
	VersionUnread State = "version unknown"
)

type Result struct {
	Requirement Requirement
	State       State
	Found       string
}

func (r Result) Problem() bool { return r.State == Missing || r.State == TooOld }

type System struct {
	Platform Platform
	Arch     string
	LookPath func(name string) (string, error)
	Output   func(ctx context.Context, path string, args ...string) ([]byte, error)
}

const nixosMarker = "/etc/NIXOS"

func Host() System {
	return System{Platform: hostPlatform(), Arch: runtime.GOARCH, LookPath: exec.LookPath, Output: commandOutput}
}

func hostPlatform() Platform {
	if runtime.GOOS == "darwin" {
		return MacOS
	}
	if _, err := os.Stat(nixosMarker); err == nil {
		return NixOS
	}
	return Linux
}

func commandOutput(ctx context.Context, path string, args ...string) ([]byte, error) {
	probe := exec.CommandContext(ctx, path, args...)
	probe.Dir = os.TempDir()
	probe.Env = append(os.Environ(), "GOTOOLCHAIN=local")
	return probe.CombinedOutput()
}

func (s System) Check(ctx context.Context, requirements []Requirement) []Result {
	results := make([]Result, 0, len(requirements))
	for _, requirement := range requirements {
		results = append(results, s.check(ctx, requirement))
	}
	return results
}

func (s System) check(ctx context.Context, requirement Requirement) Result {
	result := Result{Requirement: requirement}
	path, err := s.LookPath(requirement.Tool)
	if err != nil {
		result.State = Missing
		return result
	}
	result.Found = s.installedVersion(ctx, requirement.Tool, path)
	result.State = judge(requirement, result.Found)
	return result
}

func (s System) installedVersion(ctx context.Context, tool, path string) string {
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	output, err := s.Output(ctx, path, versionArgs(tool)...)
	if err != nil && len(output) == 0 {
		return ""
	}
	return VersionIn(string(output))
}

func judge(requirement Requirement, found string) State {
	if requirement.MinVersion == "" {
		return Found
	}
	have, ok := ParseVersion(found)
	if !ok {
		return VersionUnread
	}
	minimum, _ := ParseVersion(requirement.MinVersion)
	if !have.AtLeast(minimum) {
		return TooOld
	}
	return Found
}

func (s System) FoundAgents() []string {
	var found []string
	for _, agent := range Agents {
		for _, command := range agent.Commands {
			if _, err := s.LookPath(command); err == nil {
				found = append(found, agent.Name)
				break
			}
		}
	}
	return found
}

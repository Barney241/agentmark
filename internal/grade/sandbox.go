package grade

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/Barney241/agentmark/taskpack"
)

type Sandbox struct {
	Docker *Docker
}

func (s Sandbox) Run(ctx context.Context, spec Spec) (Run, error) {
	if spec.Timeout <= 0 {
		spec.Timeout = SandboxTimeout
	}
	nonce := randomHex(8)
	config := BuildContainerConfig(spec, nonce)
	id, err := s.Docker.create(ctx, config)
	if err != nil {
		return Run{}, err
	}
	cleanupCtx := context.WithoutCancel(ctx)
	started := false
	defer func() {
		if !started {
			_ = s.Docker.remove(cleanupCtx, id)
		}
	}()
	attached, err := s.Docker.attach(ctx, id)
	if err != nil {
		return Run{}, err
	}
	defer attached.conn.Close()
	waitResult := make(chan waitOutcome, 1)
	go func() {
		code, err := s.Docker.wait(cleanupCtx, id)
		waitResult <- waitOutcome{code: code, err: err}
	}()
	begin := time.Now()
	if err := s.Docker.start(ctx, id); err != nil {
		return Run{}, err
	}
	started = true
	go func() { _ = attached.send(spec.Workspace) }()

	stdout := &cappedBuffer{limit: SandboxLogCap}
	stderr := &cappedBuffer{limit: sandboxStderrCap}
	streamDone := make(chan error, 1)
	go func() { streamDone <- demultiplex(attached.reader, stdout, stderr) }()

	timer := time.NewTimer(spec.Timeout)
	defer timer.Stop()
	run := Run{}
	select {
	case <-streamDone:
	case <-timer.C:
		run.TimedOut = true
		_ = s.Docker.kill(cleanupCtx, id)
	case <-ctx.Done():
		_ = s.Docker.kill(cleanupCtx, id)
		return Run{}, ctx.Err()
	}
	select {
	case outcome := <-waitResult:
		run.ExitCode = outcome.code
	case <-time.After(removalGraceTimeout):
		_ = s.Docker.remove(cleanupCtx, id)
	}
	run.Elapsed = time.Since(begin)
	run.Outputs, run.LogTail = parseSandboxOutput(spec.Plan, nonce, stdout.Bytes(), stderr.Bytes())
	if run.TimedOut {
		for i := range run.Outputs {
			run.Outputs[i].TimedOut = true
		}
	}
	return run, nil
}

type waitOutcome struct {
	code int
	err  error
}

func BuildContainerConfig(spec Spec, nonce string) ContainerConfig {
	env := append(append([]string{}, SandboxEnv...), spec.Env...)
	return ContainerConfig{
		Image:        spec.Image,
		Cmd:          []string{"sh", "-c", SandboxScript(spec, nonce)},
		Env:          env,
		User:         SandboxUser,
		WorkingDir:   "/work",
		Labels:       map[string]string{JobLabel: spec.JobID},
		AttachStdin:  true,
		AttachStdout: true,
		AttachStderr: true,
		OpenStdin:    true,
		StdinOnce:    true,
		HostConfig: HostConfig{
			NetworkMode:    "none",
			ReadonlyRootfs: true,
			Tmpfs:          map[string]string{"/work": WorkTmpfs, "/tmp": TmpTmpfs},
			Memory:         SandboxMemory,
			MemorySwap:     SandboxMemory,
			NanoCPUs:       SandboxNanoCPUs,
			PidsLimit:      SandboxPids,
			CapDrop:        []string{"ALL"},
			SecurityOpt:    []string{"no-new-privileges"},
			AutoRemove:     true,
			LogConfig:      LogConfig{Type: "json-file", Config: map[string]string{"max-size": "1m", "max-file": "1"}},
		},
	}
}

func marker(nonce, kind string, index int) string {
	return fmt.Sprintf("<<agentmark:%s:%s:%d>>", nonce, kind, index)
}

var WritableDepsCaches = []string{".vite", ".vite-temp", ".vitest", ".cache"}

var linkDepsFunction = `link_deps() {
  mkdir -p "$(dirname "$2")" && rm -rf "$2" || return 1
  if [ ! -d "$1" ]; then ln -s "$1" "$2"; return; fi
  mkdir "$2" || return 1
  for entry in "$1"/* "$1"/.[!.]* "$1"/..?*; do
    [ -e "$entry" ] || [ -L "$entry" ] || continue
    case "${entry##*/}" in
      ` + strings.Join(WritableDepsCaches, "|") + `) mkdir -p "$2/${entry##*/}" ;;
      *) ln -s "$entry" "$2/${entry##*/}" || return 1 ;;
    esac
  done
}
`

func SandboxScript(spec Spec, nonce string) string {
	var script strings.Builder
	script.WriteString("tar -x -C /work || exit 97\n")
	if len(spec.Deps) > 0 {
		script.WriteString(linkDepsFunction)
	}
	for _, dep := range spec.Deps {
		rel := strings.Trim(path.Clean("/"+dep), "/")
		fmt.Fprintf(&script, "link_deps %s %s || exit 98\n", shellQuote("/deps/"+rel), shellQuote("/work/"+rel))
	}
	for _, runner := range spec.Plan.Runners {
		quoted := make([]string, 0, len(runner.Command()))
		for _, arg := range runner.Command() {
			quoted = append(quoted, shellQuote(arg))
		}
		fmt.Fprintf(&script, "echo %s\n", shellQuote(marker(nonce, "begin", runner.Index)))
		fmt.Fprintf(&script, "(cd %s && %s) 2>&1\n", shellQuote(runner.WorkDir()), strings.Join(quoted, " "))
		fmt.Fprintf(&script, "echo \"%s$?>>\"\n", strings.TrimSuffix(marker(nonce, "end", runner.Index), ">>")+":")
		if report := runner.ReportPath(); report != "" {
			fmt.Fprintf(&script, "echo %s\ncat %s 2>/dev/null\necho\necho %s\n",
				shellQuote(marker(nonce, "report", runner.Index)), shellQuote(report), shellQuote(marker(nonce, "report-end", runner.Index)))
		}
	}
	return script.String()
}

func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", `'"'"'`) + "'"
}

func parseSandboxOutput(plan taskpack.Plan, nonce string, stdout, stderr []byte) ([]taskpack.RunnerOutput, string) {
	outputs := map[int]*taskpack.RunnerOutput{}
	for _, runner := range plan.Runners {
		outputs[runner.Index] = &taskpack.RunnerOutput{Index: runner.Index, ExitCode: -1}
	}
	prefix := "<<agentmark:" + nonce + ":"
	var current *taskpack.RunnerOutput
	inReport := false
	var logText bytes.Buffer
	scanner := bufio.NewScanner(bytes.NewReader(stdout))
	scanner.Buffer(make([]byte, 64*1024), SandboxLogCap+1024)
	for scanner.Scan() {
		line := scanner.Bytes()
		if rest, ok := strings.CutPrefix(string(line), prefix); ok {
			kind, index, code := parseMarker(rest)
			output := outputs[index]
			switch kind {
			case "begin":
				current, inReport = output, false
			case "end":
				if output != nil {
					output.ExitCode = code
				}
				current = nil
			case "report":
				current, inReport = output, true
			case "report-end":
				current, inReport = nil, false
			}
			continue
		}
		if current == nil {
			logText.Write(line)
			logText.WriteByte('\n')
			continue
		}
		if inReport {
			current.Report = append(current.Report, line...)
			current.Report = append(current.Report, '\n')
			continue
		}
		current.Stdout = append(current.Stdout, line...)
		current.Stdout = append(current.Stdout, '\n')
		logText.WriteString(humanLine(line))
	}
	logText.Write(stderr)
	result := make([]taskpack.RunnerOutput, 0, len(outputs))
	for _, runner := range plan.Runners {
		result = append(result, *outputs[runner.Index])
	}
	return result, tailLines(logText.String(), LogTailLines)
}

func parseMarker(rest string) (string, int, int) {
	rest = strings.TrimSuffix(rest, ">>")
	parts := strings.Split(rest, ":")
	if len(parts) < 2 {
		return "", 0, 0
	}
	index, _ := strconv.Atoi(parts[1])
	code := 0
	if len(parts) > 2 {
		code, _ = strconv.Atoi(parts[2])
	}
	return parts[0], index, code
}

func humanLine(line []byte) string {
	var event struct {
		Output *string `json:"Output"`
	}
	if json.Unmarshal(line, &event) == nil {
		if event.Output == nil {
			return ""
		}
		return *event.Output
	}
	return string(line) + "\n"
}

func tailLines(text string, n int) string {
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}

func randomHex(n int) string {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		panic(err)
	}
	return hex.EncodeToString(buf)
}

func IsDockerUnavailable(err error) bool { return errors.Is(err, ErrDockerUnavailable) }

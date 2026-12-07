package grade

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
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
	spec.Limits = spec.Limits.OrDefaults(taskpack.DefaultSandboxLimits)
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

	stdout := &tailBuffer{limit: SandboxLogCap}
	stderr := &tailBuffer{limit: sandboxStderrCap}
	streamDone := make(chan error, 1)
	go func() { streamDone <- demultiplex(attached.reader, stdout, stderr) }()

	timer := time.NewTimer(spec.Limits.Timeout())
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
	run.Outputs, run.LogTail = ParseSandboxOutput(spec.Plan, nonce, stdout.Bytes(), stderr.Bytes())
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
	limits := spec.Limits.OrDefaults(taskpack.DefaultSandboxLimits)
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
			Tmpfs:          map[string]string{"/work": WorkTmpfs, "/tmp": TmpTmpfs(limits)},
			Memory:         limits.MemoryBytes,
			MemorySwap:     limits.MemoryBytes,
			NanoCPUs:       limits.NanoCPUs(),
			PidsLimit:      SandboxPids,
			CapDrop:        []string{"ALL"},
			SecurityOpt:    []string{"no-new-privileges"},
			AutoRemove:     true,
			LogConfig:      LogConfig{Type: "json-file", Config: map[string]string{"max-size": "1m", "max-file": "1"}},
		},
	}
}

func Marker(nonce, kind string, index int) string {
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

const SandboxOutputDir = "/tmp/.agentmark"

const killStrayProcesses = "kill -9 -1 2>/dev/null; kill -9 -1 2>/dev/null\n"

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
	fmt.Fprintf(&script, "mkdir -p %s || exit 96\n", shellQuote(SandboxOutputDir))
	limits := RunnerCaptureLimits(len(spec.Plan.Runners))
	for _, runner := range spec.Plan.Runners {
		quoted := make([]string, 0, len(runner.Command()))
		for _, arg := range runner.Command() {
			quoted = append(quoted, shellQuote(arg))
		}
		output := runnerOutputFile(runner.Index)
		fmt.Fprintf(&script, "rm -rf %s\n", shellQuote(output))
		if report := runner.ReportPath(); report != "" {
			fmt.Fprintf(&script, "rm -rf %s\n", shellQuote(report))
		}
		fmt.Fprintf(&script, "(cd %s && %s) > %s 2>&1\n", shellQuote(runner.WorkDir()), strings.Join(quoted, " "), shellQuote(output))
		fmt.Fprintf(&script, "code_%d=$?\n", runner.Index)
		script.WriteString(killStrayProcesses)
		captureRunner(&script, runner, output, limits)
	}
	fmt.Fprintf(&script, "echo\necho %s\n", shellQuote(ResultsMarker(nonce)))
	for _, runner := range spec.Plan.Runners {
		emitCaptured(&script, Marker(nonce, "begin", runner.Index), fmt.Sprintf("out_%d", runner.Index))
		fmt.Fprintf(&script, "echo \"%s$code_%d>>\"\n", strings.TrimSuffix(Marker(nonce, "end", runner.Index), ">>")+":", runner.Index)
		if runner.Runner.Kind == taskpack.RunnerGo {
			emitCaptured(&script, Marker(nonce, "results", runner.Index), fmt.Sprintf("results_%d", runner.Index))
			fmt.Fprintf(&script, "echo %s\n", shellQuote(Marker(nonce, "results-end", runner.Index)))
		}
		if runner.ReportPath() != "" {
			emitCaptured(&script, Marker(nonce, "report", runner.Index), fmt.Sprintf("report_%d", runner.Index))
			fmt.Fprintf(&script, "echo %s\n", shellQuote(Marker(nonce, "report-end", runner.Index)))
		}
	}
	return script.String()
}

type CaptureLimits struct {
	Log     int
	Results int
}

func RunnerCaptureLimits(runners int) CaptureLimits {
	perRunner := SandboxLogCap*3/4/max(runners, 1) - 2*captureSlack
	return CaptureLimits{Log: perRunner / 4, Results: perRunner - perRunner/4}
}

const goResultEventPattern = `^\{("Time":"[^"]*",)?"Action":"(start|run|pause|cont|pass|bench|fail|skip)"`

func captureRunner(script *strings.Builder, runner taskpack.RunnerPlan, output string, limits CaptureLimits) {
	quoted := shellQuote(output)
	pattern := shellQuote(goResultEventPattern)
	switch {
	case runner.Runner.Kind == taskpack.RunnerGo:
		fmt.Fprintf(script, "results_%d=$(grep -E %s %s 2>/dev/null | head -c %d | base64)\n", runner.Index, pattern, quoted, limits.Results)
		fmt.Fprintf(script, "out_%d=$(grep -v -E %s %s 2>/dev/null | head -c %d | base64)\n", runner.Index, pattern, quoted, limits.Log)
	default:
		fmt.Fprintf(script, "out_%d=$(head -c %d %s 2>/dev/null | base64)\n", runner.Index, limits.Log, quoted)
	}
	fmt.Fprintf(script, "rm -rf %s\n", quoted)
	if report := runner.ReportPath(); report != "" {
		captureEncoded(script, fmt.Sprintf("report_%d", runner.Index), report, limits.Results)
	}
}

func ResultsMarker(nonce string) string {
	return "<<agentmark:" + nonce + ":results>>"
}

func runnerOutputFile(index int) string {
	return fmt.Sprintf("%s/out-%d", SandboxOutputDir, index)
}

func captureEncoded(script *strings.Builder, variable, file string, limit int) {
	fmt.Fprintf(script, "%s=$(head -c %d %s 2>/dev/null | base64)\nrm -rf %s\n", variable, limit, shellQuote(file), shellQuote(file))
}

func emitCaptured(script *strings.Builder, opening, variable string) {
	fmt.Fprintf(script, "echo %s\nprintf '%%s\\n' \"$%s\"\n", shellQuote(opening), variable)
}

func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", `'"'"'`) + "'"
}

func ParseSandboxOutput(plan taskpack.Plan, nonce string, stdout, stderr []byte) ([]taskpack.RunnerOutput, string) {
	outputs := map[int]*taskpack.RunnerOutput{}
	for _, runner := range plan.Runners {
		outputs[runner.Index] = &taskpack.RunnerOutput{Index: runner.Index, ExitCode: -1}
	}
	prefix := "<<agentmark:" + nonce + ":"
	var current *taskpack.RunnerOutput
	currentBlock := ""
	var encoded strings.Builder
	var logText bytes.Buffer
	received := map[string]map[int]bool{"begin": {}, "results": {}, "report": {}}
	events := map[int][]byte{}
	submissionOutput, harnessOutput := splitAtLastResultsMarker(stdout, nonce)
	logText.Write(submissionOutput)
	scanner := bufio.NewScanner(bytes.NewReader(harnessOutput))
	scanner.Buffer(make([]byte, 64*1024), SandboxLogCap+1024)
	for scanner.Scan() {
		line := scanner.Text()
		rest, isMarker := strings.CutPrefix(line, prefix)
		if !isMarker {
			if current != nil {
				encoded.WriteString(line)
			} else {
				logText.WriteString(line + "\n")
			}
			continue
		}
		kind, index, code := parseMarker(rest)
		output := outputs[index]
		opening, closing := blockOf(kind)
		switch {
		case opening != "":
			current, currentBlock = output, opening
			encoded.Reset()
		case closing != "":
			if output != nil && current == output && currentBlock == closing && !received[closing][index] {
				received[closing][index] = true
				decoded := decodeBlock(encoded.String())
				switch closing {
				case "begin":
					output.Stdout, output.ExitCode = decoded, code
				case "results":
					events[index] = decoded
				case "report":
					output.Report = decoded
				}
			}
			current, currentBlock = nil, ""
		}
	}
	result := make([]taskpack.RunnerOutput, 0, len(outputs))
	for _, runner := range plan.Runners {
		output := *outputs[runner.Index]
		for _, line := range bytes.Split(output.Stdout, []byte("\n")) {
			if len(line) > 0 {
				logText.WriteString(humanLine(line))
			}
		}
		output.Stdout = joinLines(output.Stdout, events[runner.Index])
		result = append(result, output)
	}
	logText.Write(stderr)
	return result, tailLines(logText.String(), LogTailLines)
}

func blockOf(kind string) (string, string) {
	switch kind {
	case "begin", "results", "report":
		return kind, ""
	case "end":
		return "", "begin"
	case "results-end":
		return "", "results"
	case "report-end":
		return "", "report"
	}
	return "", ""
}

func joinLines(log, events []byte) []byte {
	if len(events) == 0 {
		return log
	}
	joined := append([]byte{}, log...)
	if len(joined) > 0 && !bytes.HasSuffix(joined, []byte("\n")) {
		joined = append(joined, '\n')
	}
	return append(joined, events...)
}

func splitAtLastResultsMarker(stdout []byte, nonce string) ([]byte, []byte) {
	line := []byte("\n" + ResultsMarker(nonce) + "\n")
	at := bytes.LastIndex(stdout, line)
	if at < 0 {
		return stdout, nil
	}
	return stdout[:at+1], stdout[at+len(line):]
}

func decodeBlock(encoded string) []byte {
	decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(encoded))
	if err != nil {
		return nil
	}
	return decoded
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

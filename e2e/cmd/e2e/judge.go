package main

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Barney241/agentmark/e2e/fakeanthropic"
	"github.com/Barney241/agentmark/e2e/fixture"
)

const (
	judgeReplay     = "replay"
	judgeReal       = "real"
	judgeNone       = "none"
	anthropicAPI    = "https://api.anthropic.com"
	replayAPIKey    = "sk-e2e-replay-not-a-key"
	judgeBaseURLEnv = "AGENTMARK_JUDGE_BASE_URL"
	apiKeyFileEnv   = "ANTHROPIC_API_KEY_FILE"
	briefFile       = "brief.md"
	maxMarkerPrefix = 120
)

type judgeRig struct {
	Env    []string
	mode   string
	fake   *fakeanthropic.Server
	record string
}

func (j *judgeRig) Close() {
	if j.fake != nil {
		j.fake.Close()
	}
}

func (j *judgeRig) RecordedDir() string { return j.record }

func (j *judgeRig) Report() error {
	if j.fake == nil {
		return nil
	}
	calls := j.fake.Calls()
	failed := 0
	counts := map[string]int{}
	for _, call := range calls {
		counts[call.Kind]++
		if call.Status != 200 {
			failed++
		}
	}
	fmt.Printf("judge (%s): %d call(s) %v, %d failed\n", j.mode, len(calls), counts, failed)
	if j.record != "" {
		usage, err := fakeanthropic.Usage(j.record)
		if err == nil {
			fmt.Printf("judge tokens: %v\n", usage)
		}
	}
	if len(calls) == 0 {
		return fmt.Errorf("the judge was never called")
	}
	if failed > 0 {
		return fmt.Errorf("%d judge call(s) failed", failed)
	}
	return nil
}

func startJudge(mode, tasksDir string, fixtures []*fixture.Fixture, recordDir string) (*judgeRig, error) {
	rig := &judgeRig{mode: mode}
	switch mode {
	case judgeNone:
		return rig, nil
	case judgeReplay:
		sets := make([]fakeanthropic.Set, 0, len(fixtures))
		for _, fx := range fixtures {
			marker, err := briefMarker(filepath.Join(tasksDir, fx.Meta.TaskID, briefFile))
			if err != nil {
				return nil, err
			}
			sets = append(sets, fakeanthropic.Set{Marker: marker, Dir: fx.JudgeDir()})
		}
		fake, err := fakeanthropic.Replay(sets)
		if err != nil {
			return nil, err
		}
		rig.fake = fake
		rig.Env = []string{judgeBaseURLEnv + "=" + fake.URL, "ANTHROPIC_API_KEY=" + replayAPIKey}
		return rig, nil
	case judgeReal:
		keyFile := os.Getenv(apiKeyFileEnv)
		if keyFile == "" {
			return nil, fmt.Errorf("-judge real needs %s", apiKeyFileEnv)
		}
		if recordDir == "" {
			dir, err := os.MkdirTemp("", "agentmark-judge-")
			if err != nil {
				return nil, err
			}
			recordDir = dir
		}
		fake, err := fakeanthropic.Record(anthropicAPI, recordDir)
		if err != nil {
			return nil, err
		}
		rig.fake, rig.record = fake, recordDir
		rig.Env = []string{judgeBaseURLEnv + "=" + fake.URL, apiKeyFileEnv + "=" + keyFile}
		return rig, nil
	}
	return nil, fmt.Errorf("unknown -judge %q (want replay, real or none)", mode)
}

func briefMarker(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		if line := strings.TrimSpace(scanner.Text()); line != "" {
			if len(line) > maxMarkerPrefix {
				line = line[:maxMarkerPrefix]
			}
			return line, nil
		}
	}
	return "", fmt.Errorf("%s is empty", path)
}

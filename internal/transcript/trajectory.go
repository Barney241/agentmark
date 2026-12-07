package transcript

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"github.com/Barney241/agentmark/internal/model"
)

const (
	MaxTrajectoryGzipBytes   = 20 << 20
	maxTrajectoryPlainBytes  = 512 << 20
	fallbackToolResultBytes  = 512
	fallbackTextBytes        = 2 << 10
	fallbackToolInputBytes   = 1 << 10
	fallbackAddedHashesLimit = 2000
)

var ErrTrajectoryTooLarge = errors.New("trajectory exceeds 20 MB gzip")

func Encode(trajectory *model.Trajectory) ([]byte, error) {
	encoded, err := gzipJSON(trajectory)
	if err != nil || len(encoded) <= MaxTrajectoryGzipBytes {
		return encoded, err
	}
	shrinkForSize(trajectory)
	if encoded, err = gzipJSON(trajectory); err != nil {
		return nil, err
	}
	if len(encoded) > MaxTrajectoryGzipBytes {
		return nil, ErrTrajectoryTooLarge
	}
	return encoded, nil
}

func Write(w io.Writer, trajectory *model.Trajectory) error {
	encoded, err := Encode(trajectory)
	if err != nil {
		return err
	}
	_, err = w.Write(encoded)
	return err
}

func gzipJSON(trajectory *model.Trajectory) ([]byte, error) {
	var buffer bytes.Buffer
	zipper := gzip.NewWriter(&buffer)
	encoder := json.NewEncoder(zipper)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(trajectory); err != nil {
		return nil, err
	}
	if err := zipper.Close(); err != nil {
		return nil, err
	}
	return buffer.Bytes(), nil
}

func shrinkForSize(trajectory *model.Trajectory) {
	for i := range trajectory.Events {
		event := &trajectory.Events[i]
		switch event.Kind {
		case model.EventToolResult:
			event.Text = TruncateMiddle(event.Text, fallbackToolResultBytes)
		default:
			event.Text = TruncateMiddle(event.Text, fallbackTextBytes)
		}
		if len(event.Input) > fallbackToolInputBytes {
			var decoded any
			if json.Unmarshal(event.Input, &decoded) == nil {
				event.Input, _ = TruncateInput(decoded, fallbackToolInputBytes)
			}
		}
		if len(event.AddedLineHashes) > fallbackAddedHashesLimit {
			event.AddedLineHashes = event.AddedLineHashes[:fallbackAddedHashesLimit]
		}
	}
}

func Read(r io.Reader) (*model.Trajectory, error) {
	unzipper, err := gzip.NewReader(r)
	if err != nil {
		return nil, fmt.Errorf("trajectory is not gzip: %w", err)
	}
	defer unzipper.Close()
	limited := io.LimitReader(unzipper, maxTrajectoryPlainBytes+1)
	plain, err := io.ReadAll(limited)
	if err != nil {
		return nil, err
	}
	if len(plain) > maxTrajectoryPlainBytes {
		return nil, ErrTrajectoryTooLarge
	}
	return Decode(plain)
}

func Decode(plain []byte) (*model.Trajectory, error) {
	var trajectory model.Trajectory
	decoder := json.NewDecoder(bytes.NewReader(plain))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&trajectory); err != nil {
		return nil, fmt.Errorf("trajectory json: %w", err)
	}
	if err := Validate(&trajectory); err != nil {
		return nil, err
	}
	return &trajectory, nil
}

func Validate(trajectory *model.Trajectory) error {
	if trajectory.Version != model.TrajectoryVersion {
		return fmt.Errorf("trajectory version %d, want %d", trajectory.Version, model.TrajectoryVersion)
	}
	agents := map[string]bool{}
	for _, agent := range trajectory.Agents {
		if agent.ID == "" || agents[agent.ID] {
			return fmt.Errorf("agent id %q missing or duplicated", agent.ID)
		}
		agents[agent.ID] = true
		switch agent.Kind {
		case model.AgentMain, model.AgentSubagent:
		default:
			return fmt.Errorf("agent %s kind %q", agent.ID, agent.Kind)
		}
		switch agent.ParentLink {
		case model.ParentNative, model.ParentTime, model.ParentNone:
		default:
			return fmt.Errorf("agent %s parent_link %q", agent.ID, agent.ParentLink)
		}
	}
	for _, agent := range trajectory.Agents {
		if agent.Parent != nil && !agents[*agent.Parent] {
			return fmt.Errorf("agent %s parent %q unknown", agent.ID, *agent.Parent)
		}
	}
	var previous int64
	for _, event := range trajectory.Events {
		if !agents[event.Agent] {
			return fmt.Errorf("event %d agent %q unknown", event.Seq, event.Agent)
		}
		if event.Seq <= previous {
			return fmt.Errorf("event seq %d not increasing", event.Seq)
		}
		previous = event.Seq
		switch event.Kind {
		case model.EventUser, model.EventAssistant, model.EventToolCall, model.EventToolResult, model.EventCompaction, model.EventSpawn:
		default:
			return fmt.Errorf("event %d kind %q", event.Seq, event.Kind)
		}
		if event.Kind == model.EventSpawn && !agents[event.Child] {
			return fmt.Errorf("event %d spawns unknown agent %q", event.Seq, event.Child)
		}
		if len(event.Input) > MaxToolInputBytes || len(event.Text) > MaxTextBytes+64 {
			return fmt.Errorf("event %d exceeds size limits", event.Seq)
		}
	}
	return nil
}

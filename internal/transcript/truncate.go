package transcript

import (
	"bytes"
	"encoding/json"
	"fmt"
	"unicode/utf8"

	"github.com/Barney241/agentmark/internal/model"
	"github.com/Barney241/agentmark/internal/redact"
)

const (
	MaxToolInputBytes  = 4 << 10
	MaxToolResultBytes = 4 << 10
	MaxTextBytes       = 16 << 10
	minKeptLeafBytes   = 256
	maxShrinkRounds    = 64
)

func truncationMarker(removed int) string {
	return fmt.Sprintf("…[truncated %d KB]…", (removed+1023)/1024)
}

func runeStart(text string, index int) int {
	for index > 0 && index < len(text) && !utf8.RuneStart(text[index]) {
		index--
	}
	return index
}

func TruncateMiddle(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	head := runeStart(text, limit/2)
	tail := runeStart(text, len(text)-limit/2)
	if tail < head {
		tail = head
	}
	return text[:head] + truncationMarker(tail-head) + text[tail:]
}

func truncateHead(text string, keep int) string {
	if len(text) <= keep {
		return text
	}
	cut := runeStart(text, keep)
	return text[:cut] + truncationMarker(len(text)-cut)
}

type stringLeaf struct {
	get func() string
	set func(string)
}

func collectLeaves(value any, leaves *[]stringLeaf) {
	switch typed := value.(type) {
	case map[string]any:
		for key, item := range typed {
			if text, ok := item.(string); ok {
				*leaves = append(*leaves, stringLeaf{
					get: func() string { return text },
					set: func(next string) { typed[key] = next; text = next },
				})
				continue
			}
			collectLeaves(item, leaves)
		}
	case []any:
		for i, item := range typed {
			if text, ok := item.(string); ok {
				*leaves = append(*leaves, stringLeaf{
					get: func() string { return text },
					set: func(next string) { typed[i] = next; text = next },
				})
				continue
			}
			collectLeaves(item, leaves)
		}
	}
}

func marshalInput(value any) (json.RawMessage, error) {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return nil, err
	}
	return bytes.TrimRight(buffer.Bytes(), "\n"), nil
}

func longestFittingHead(text string, minKeep int, fits func(string) bool) (string, bool) {
	low, high := minKeep, len(text)
	if !fits(truncateHead(text, low)) {
		return truncateHead(text, low), false
	}
	for low < high {
		middle := (low + high + 1) / 2
		if fits(truncateHead(text, middle)) {
			low = middle
		} else {
			high = middle - 1
		}
	}
	return truncateHead(text, low), true
}

func TruncateInput(value any, limit int) (json.RawMessage, error) {
	if value == nil {
		return nil, nil
	}
	encoded, err := marshalInput(value)
	if err != nil || len(encoded) <= limit {
		return encoded, err
	}
	fitsAlone := func(candidate string) bool {
		out, err := marshalInput(candidate)
		return err == nil && len(out) <= limit
	}
	if text, ok := value.(string); ok {
		fitted, _ := longestFittingHead(text, 0, fitsAlone)
		return marshalInput(fitted)
	}
	var leaves []stringLeaf
	collectLeaves(value, &leaves)
	fitsWhole := func(leaf stringLeaf) func(string) bool {
		return func(candidate string) bool {
			previous := leaf.get()
			leaf.set(candidate)
			out, err := marshalInput(value)
			leaf.set(previous)
			return err == nil && len(out) <= limit
		}
	}
	for round := 0; round < maxShrinkRounds && len(encoded) > limit; round++ {
		longest := -1
		for i, leaf := range leaves {
			if len(leaf.get()) > minKeptLeafBytes && (longest < 0 || len(leaf.get()) > len(leaves[longest].get())) {
				longest = i
			}
		}
		if longest < 0 {
			break
		}
		leaf := leaves[longest]
		fitted, _ := longestFittingHead(leaf.get(), minKeptLeafBytes, fitsWhole(leaf))
		leaf.set(fitted)
		if encoded, err = marshalInput(value); err != nil {
			return nil, err
		}
	}
	if len(encoded) <= limit {
		return encoded, nil
	}
	fitsWrapped := func(candidate string) bool {
		out, err := marshalInput(map[string]string{"truncated": candidate})
		return err == nil && len(out) <= limit
	}
	fitted, _ := longestFittingHead(string(encoded), 0, fitsWrapped)
	return marshalInput(map[string]string{"truncated": fitted})
}

func RedactTrajectory(redactor *redact.Redactor, trajectory *model.Trajectory) error {
	redactor.Trajectory(trajectory)
	for i := range trajectory.Events {
		event := &trajectory.Events[i]
		event.Text = limitText(event.Kind, event.Text)
		if len(event.Input) <= MaxToolInputBytes {
			continue
		}
		var input any
		if err := json.Unmarshal(event.Input, &input); err != nil {
			return fmt.Errorf("event %d input: %w", event.Seq, err)
		}
		truncated, err := TruncateInput(input, MaxToolInputBytes)
		if err != nil {
			return fmt.Errorf("event %d input: %w", event.Seq, err)
		}
		event.Input = truncated
	}
	return nil
}

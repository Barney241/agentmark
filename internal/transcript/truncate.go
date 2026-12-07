package transcript

import (
	"encoding/json"
	"fmt"
	"unicode/utf8"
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

func TruncateInput(value any, limit int) (json.RawMessage, error) {
	if value == nil {
		return nil, nil
	}
	encoded, err := json.Marshal(value)
	if err != nil || len(encoded) <= limit {
		return encoded, err
	}
	if text, ok := value.(string); ok {
		return json.Marshal(truncateHead(text, limit-64))
	}
	var leaves []stringLeaf
	collectLeaves(value, &leaves)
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
		excess := len(encoded) - limit + 64
		keep := max(minKeptLeafBytes, len(leaf.get())-excess)
		leaf.set(truncateHead(leaf.get(), keep))
		if encoded, err = json.Marshal(value); err != nil {
			return nil, err
		}
	}
	if len(encoded) > limit {
		return json.Marshal(map[string]string{"truncated": truncateHead(string(encoded), limit-64)})
	}
	return encoded, nil
}

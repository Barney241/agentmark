package fixture

import (
	"bufio"
	"bytes"
	"encoding/json"
	"os"
	"strings"
)

const mcpToolPrefix = "mcp__"

type MCPCall struct {
	Tool      string
	Arguments json.RawMessage
}

type claudeLine struct {
	Type    string `json:"type"`
	Message struct {
		Content json.RawMessage `json:"content"`
	} `json:"message"`
}

type claudeBlock struct {
	Type  string          `json:"type"`
	Name  string          `json:"name"`
	Input json.RawMessage `json:"input"`
}

func (f *Fixture) MCPCalls() ([]MCPCall, error) {
	files, err := f.Transcripts()
	if err != nil {
		return nil, err
	}
	var calls []MCPCall
	for _, file := range files {
		if file.Provider != ProviderClaude {
			continue
		}
		raw, err := os.ReadFile(file.Path)
		if err != nil {
			return nil, err
		}
		calls = append(calls, claudeMCPCalls(raw)...)
	}
	return calls, nil
}

func claudeMCPCalls(raw []byte) []MCPCall {
	var calls []MCPCall
	scanner := bufio.NewScanner(bytes.NewReader(raw))
	scanner.Buffer(make([]byte, 0, 1<<20), 64<<20)
	for scanner.Scan() {
		var line claudeLine
		if json.Unmarshal(scanner.Bytes(), &line) != nil || line.Type != "assistant" {
			continue
		}
		var blocks []claudeBlock
		if json.Unmarshal(line.Message.Content, &blocks) != nil {
			continue
		}
		for _, block := range blocks {
			if block.Type != "tool_use" || !strings.HasPrefix(block.Name, mcpToolPrefix) {
				continue
			}
			parts := strings.SplitN(strings.TrimPrefix(block.Name, mcpToolPrefix), "__", 2)
			if len(parts) != 2 {
				continue
			}
			calls = append(calls, MCPCall{Tool: parts[1], Arguments: block.Input})
		}
	}
	return calls
}

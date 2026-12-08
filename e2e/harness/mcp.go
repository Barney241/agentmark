package harness

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"

	"github.com/Barney241/agentmark/e2e/fixture"
)

type rpcRequest struct {
	JSONRPC string `json:"jsonrpc"`
	ID      int    `json:"id"`
	Method  string `json:"method"`
	Params  any    `json:"params"`
}

func ReplayMCP(ctx context.Context, live fixture.Live, calls []fixture.MCPCall) error {
	client := &http.Client{Timeout: httpTimeout}
	for i, call := range calls {
		arguments := json.RawMessage(live.Substitute(string(call.Arguments)))
		if len(arguments) == 0 {
			arguments = json.RawMessage(`{}`)
		}
		body, err := json.Marshal(rpcRequest{JSONRPC: "2.0", ID: i + 1, Method: "tools/call", Params: map[string]any{"name": call.Tool, "arguments": arguments}})
		if err != nil {
			return err
		}
		request, err := http.NewRequestWithContext(ctx, http.MethodPost, live.ServerURL+"/mcp", bytes.NewReader(body))
		if err != nil {
			return err
		}
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("Accept", "application/json, text/event-stream")
		request.Header.Set("Authorization", "Bearer "+live.MCPToken)
		response, err := client.Do(request)
		if err != nil {
			return err
		}
		reply, _ := io.ReadAll(response.Body)
		response.Body.Close()
		if response.StatusCode != http.StatusOK {
			return fmt.Errorf("mcp %s: %d %s", call.Tool, response.StatusCode, reply)
		}
	}
	return nil
}

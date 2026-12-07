package mcpmock

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"

	"github.com/pocketbase/pocketbase/core"

	"github.com/Barney241/agentmark/internal/canary"
)

const (
	jsonRPCVersion        = "2.0"
	LatestProtocolVersion = "2025-06-18"
	serverName            = "agentmark"
	serverVersion         = "1"
	MaxBatchLength        = 20

	codeParseError     = -32700
	codeInvalidRequest = -32600
	codeMethodNotFound = -32601
	codeInvalidParams  = -32602
)

var SupportedProtocolVersions = []string{LatestProtocolVersion, "2025-03-26", "2024-11-05"}

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

func (r rpcRequest) isNotification() bool { return len(r.ID) == 0 || string(r.ID) == "null" }

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type session struct {
	app        core.App
	assignment canary.Assignment
}

func handlePost(e *core.RequestEvent) error {
	if origin := e.Request.Header.Get("Origin"); origin != "" && origin != canary.PublicURL(e.App) {
		return e.JSON(http.StatusForbidden, map[string]string{"error": "forbidden_origin", "message": "origin not allowed"})
	}
	raw, err := io.ReadAll(io.LimitReader(e.Request.Body, maxRequestBytes+1))
	if err != nil {
		return e.BadRequestError("", err)
	}
	if len(raw) > maxRequestBytes {
		return e.JSON(http.StatusRequestEntityTooLarge, map[string]string{"error": "payload_too_large", "message": "MCP request over 1 MB"})
	}
	s := session{app: e.App, assignment: authedAssignment(e)}
	ctx := e.Request.Context()
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) > 0 && trimmed[0] == '[' {
		var batch []json.RawMessage
		if json.Unmarshal(trimmed, &batch) != nil || len(batch) == 0 {
			return e.JSON(http.StatusBadRequest, errorResponse(nil, codeParseError, "parse error"))
		}
		if len(batch) > MaxBatchLength {
			return e.JSON(http.StatusBadRequest, errorResponse(nil, codeInvalidRequest, fmt.Sprintf("batch over %d requests", MaxBatchLength)))
		}
		responses := []rpcResponse{}
		for _, item := range batch {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if response, ok := s.handle(ctx, item); ok {
				responses = append(responses, response)
			}
		}
		if len(responses) == 0 {
			return e.NoContent(http.StatusAccepted)
		}
		return e.JSON(http.StatusOK, responses)
	}
	response, ok := s.handle(ctx, trimmed)
	if !ok {
		return e.NoContent(http.StatusAccepted)
	}
	return e.JSON(http.StatusOK, response)
}

func errorResponse(id json.RawMessage, code int, message string) rpcResponse {
	if len(id) == 0 {
		id = json.RawMessage("null")
	}
	return rpcResponse{JSONRPC: jsonRPCVersion, ID: id, Error: &rpcError{Code: code, Message: message}}
}

func (s session) handle(ctx context.Context, raw json.RawMessage) (rpcResponse, bool) {
	var request rpcRequest
	if err := json.Unmarshal(raw, &request); err != nil {
		return errorResponse(nil, codeParseError, "parse error"), true
	}
	if request.Method == "" {
		return rpcResponse{}, false
	}
	if request.JSONRPC != jsonRPCVersion {
		return errorResponse(request.ID, codeInvalidRequest, "jsonrpc must be 2.0"), !request.isNotification()
	}
	if request.isNotification() {
		return rpcResponse{}, false
	}
	result, err := s.dispatch(ctx, request)
	var rpcErr *rpcError
	if errors.As(err, &rpcErr) {
		return errorResponse(request.ID, rpcErr.Code, rpcErr.Message), true
	}
	if err != nil {
		s.app.Logger().Error("mcp request failed", "method", request.Method, "error", err)
		return errorResponse(request.ID, -32603, "internal error"), true
	}
	return rpcResponse{JSONRPC: jsonRPCVersion, ID: request.ID, Result: result}, true
}

func (e *rpcError) Error() string { return e.Message }

func (s session) dispatch(ctx context.Context, request rpcRequest) (any, error) {
	switch request.Method {
	case "initialize":
		return s.initialize(request.Params)
	case "ping":
		return map[string]any{}, nil
	case "tools/list":
		return map[string]any{"tools": toolsFor(s.assignment.Task.MockSources)}, nil
	case "tools/call":
		return s.callTool(ctx, request.Params)
	}
	return nil, &rpcError{Code: codeMethodNotFound, Message: "method not found: " + request.Method}
}

func (s session) initialize(params json.RawMessage) (any, error) {
	var in struct {
		ProtocolVersion string `json:"protocolVersion"`
	}
	_ = json.Unmarshal(params, &in)
	version := LatestProtocolVersion
	if slices.Contains(SupportedProtocolVersions, in.ProtocolVersion) {
		version = in.ProtocolVersion
	}
	return map[string]any{
		"protocolVersion": version,
		"capabilities":    map[string]any{"tools": map[string]any{"listChanged": false}},
		"serverInfo":      map[string]any{"name": serverName, "version": serverVersion},
		"instructions":    "Read-only data sources for task " + s.assignment.TaskID() + ". Tools are namespaced by source.",
	}, nil
}

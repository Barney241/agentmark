package mcpmock

import (
	"crypto/subtle"
	"database/sql"
	"errors"
	"net/http"
	"strings"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"

	"github.com/Barney241/agentmark/internal/api"
	"github.com/Barney241/agentmark/internal/canary"
)

const assignmentKey = "agentmark.mcp_assignment"

var errInvalidToken = errors.New("invalid MCP token")

func guard(e *core.RequestEvent) error {
	assignment, err := Authenticate(e.App, bearerToken(e.Request))
	if errors.Is(err, errInvalidToken) {
		return unauthorized(e)
	}
	if err != nil {
		return e.InternalServerError("", err)
	}
	loaded, err := canary.LoadAssignmentRecord(e.Request.Context(), e.App, assignment)
	if err != nil {
		return e.InternalServerError("", err)
	}
	if loaded.Withdrawn() {
		return unauthorized(e)
	}
	e.Set(assignmentKey, loaded)
	return nil
}

func unauthorized(e *core.RequestEvent) error {
	e.Response.Header().Set("WWW-Authenticate", `Bearer realm="agentmark"`)
	return e.JSON(http.StatusUnauthorized, map[string]string{"error": api.ErrUnauthorized, "message": "missing, wrong or revoked MCP token"})
}

func Authenticate(app core.App, token string) (*core.Record, error) {
	if !strings.HasPrefix(token, api.MCPTokenPrefix) {
		return nil, errInvalidToken
	}
	assignment, err := app.FindFirstRecordByFilter("assignment_tasks", "mcp_token_hash = {:h}", dbx.Params{"h": api.Hash(token)})
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errInvalidToken
	}
	if err != nil {
		return nil, err
	}
	current, err := api.MCPToken(app, assignment.Id)
	if err != nil {
		return nil, err
	}
	if subtle.ConstantTimeCompare([]byte(current), []byte(token)) != 1 {
		return nil, errInvalidToken
	}
	return assignment, nil
}

func bearerToken(r *http.Request) string {
	header := r.Header.Get("Authorization")
	const prefix = "Bearer "
	if len(header) <= len(prefix) || !strings.EqualFold(header[:len(prefix)], prefix) {
		return ""
	}
	return strings.TrimSpace(header[len(prefix):])
}

func authedAssignment(e *core.RequestEvent) canary.Assignment {
	assignment, _ := e.Get(assignmentKey).(canary.Assignment)
	return assignment
}

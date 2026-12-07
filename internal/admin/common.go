package admin

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/pocketbase/pocketbase/core"

	"github.com/Barney241/agentmark/internal/store"
)

const maxAdminBody = 1 << 20

func decodeBody(body io.Reader, dst any) error {
	err := json.NewDecoder(body).Decode(dst)
	if errors.Is(err, io.EOF) {
		return nil
	}
	return err
}

func decodeJSON(e *core.RequestEvent, dst any) error {
	return decodeBody(http.MaxBytesReader(e.Response, e.Request.Body, maxAdminBody), dst)
}

func audit(e *core.RequestEvent, action, target string, before, after map[string]any, reason string) error {
	return store.Audit(e.App, e, store.AuditEntry{
		Action: action, Target: target, Before: before, After: after, Reason: reason, IPHash: ipHash(e),
	})
}

func snapshot(record *core.Record, fields ...string) map[string]any {
	out := map[string]any{}
	for _, field := range fields {
		out[field] = record.Get(field)
	}
	return out
}

func notFound(e *core.RequestEvent) error {
	return fail(e, http.StatusNotFound, ErrNotFound, "not found")
}

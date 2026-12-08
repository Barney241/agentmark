//go:build dev

package devfixtures

import (
	"net/http"

	"github.com/pocketbase/pocketbase/core"
)

func rejudge(e *core.RequestEvent) error {
	return e.JSON(http.StatusOK, map[string]any{"jobs": []map[string]string{{"id": "jobrejudge00001", "kind": "judge", "status": "queued"}}})
}

package admin_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/Barney241/agentmark/internal/admin"
	"github.com/Barney241/agentmark/internal/apptest"
	"github.com/Barney241/agentmark/internal/registry/routes"
)

func TestAuditLogHasNoWriteRoute(t *testing.T) {
	var auditRoutes []routes.Route
	for _, route := range routes.All() {
		if strings.Contains(route.Path, "audit") {
			auditRoutes = append(auditRoutes, route)
		}
	}
	if len(auditRoutes) != 1 || auditRoutes[0].Method != http.MethodGet || auditRoutes[0].Path != admin.AuditPath {
		t.Fatalf("audit routes %+v, want only GET %s", auditRoutes, admin.AuditPath)
	}
}

func TestAuditLogCollectionRejectsWritesFromTheRecordsAPI(t *testing.T) {
	app := apptest.New(t, apptest.Config(t, nil))
	login := app.Do(http.MethodPost, admin.LoginPath, `{"secret":"`+apptest.TestAdminSecret+`","name":"Organizer"}`, map[string]string{
		"Content-Type": "application/json", "Origin": "http://localhost:8090",
	})
	if login.Code != http.StatusNoContent {
		t.Fatalf("login: %d %s", login.Code, login.Body.String())
	}
	row, err := app.FindFirstRecordByData("audit_log", "action", admin.ActionLoginOK)
	if err != nil {
		t.Fatal("login was not audited")
	}
	cookie := login.Header().Get("Set-Cookie")
	headers := map[string]string{"Content-Type": "application/json", "Cookie": strings.Split(cookie, ";")[0], "Origin": "http://localhost:8090"}
	for _, method := range []string{http.MethodPatch, http.MethodDelete} {
		rec := app.Do(method, "/api/collections/audit_log/records/"+row.Id, `{"action":"rewritten"}`, headers)
		if rec.Code < 400 {
			t.Errorf("%s audit row answered %d", method, rec.Code)
		}
	}
	create := app.Do(http.MethodPost, "/api/collections/audit_log/records", `{"action":"forged"}`, headers)
	if create.Code < 400 {
		t.Errorf("create audit row answered %d", create.Code)
	}
	logout := app.Do(http.MethodPost, admin.LogoutPath, "", headers)
	if logout.Code != http.StatusNoContent {
		t.Fatalf("logout: %d %s", logout.Code, logout.Body.String())
	}
	kept, err := app.FindRecordById("audit_log", row.Id)
	if err != nil || kept.GetString("action") != admin.ActionLoginOK || kept.GetString("admin_session") != row.GetString("admin_session") || kept.GetString("admin_session") == "" {
		t.Fatal("audit row changed")
	}
	if !kept.GetDateTime("updated").Equal(row.GetDateTime("updated")) {
		t.Fatal("audit row was rewritten")
	}
	if again := app.Do(http.MethodGet, admin.MePath, "", headers); again.Code != http.StatusUnauthorized {
		t.Fatalf("session still valid after logout: %d", again.Code)
	}
}

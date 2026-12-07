package admin

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"errors"
	"math"
	"net/http"
	"strings"
	"time"

	"crypto/rand"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"

	"github.com/Barney241/agentmark/internal/api"
	"github.com/Barney241/agentmark/internal/config"
	"github.com/Barney241/agentmark/internal/model"
	"github.com/Barney241/agentmark/internal/registry"
	"github.com/Barney241/agentmark/internal/registry/boot"
	"github.com/Barney241/agentmark/internal/registry/routes"
	"github.com/Barney241/agentmark/internal/store"
)

const (
	CookieName         = "am_admin"
	SessionTTL         = 12 * time.Hour
	FailureWindow      = 15 * time.Minute
	FreeFailures       = 5
	MaxDelay           = 60 * time.Second
	LoginPath          = "/api/am/admin/login"
	LogoutPath         = "/api/am/admin/logout"
	MePath             = "/api/am/admin/me"
	ActionLoginOK      = "login.ok"
	ActionLoginFailed  = "login.failed"
	ActionLogout       = "logout"
	ErrAdminDisabled   = "admin_disabled"
	ErrLoginRequired   = "admin_login_required"
	ErrBadSecret       = "bad_secret"
	ErrBadOrigin       = "bad_origin"
	ErrInvalidPayload  = "invalid_payload"
	ErrNotFound        = "not_found"
	maxActorNameLength = 80
)

var Sleep = registry.NewSlot(sleepContext)

func sleepContext(ctx context.Context, d time.Duration) {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
	case <-timer.C:
	}
}

func init() {
	boot.Register(boot.Hook{Name: "admin.auth", Order: 20, Run: func(app core.App) error {
		routes.DefaultGuard(routes.Admin, guard)
		return nil
	}})
	routes.Register(routes.Route{Audience: routes.Public, Method: http.MethodPost, Path: LoginPath, Handle: login})
	routes.Register(routes.Route{Audience: routes.Admin, Method: http.MethodPost, Path: LogoutPath, Handle: logout})
	routes.Register(routes.Route{Audience: routes.Admin, Method: http.MethodGet, Path: MePath, Handle: me})
}

func fail(e *core.RequestEvent, status int, code, message string) error {
	return e.JSON(status, map[string]string{"error": code, "message": message})
}

func settings(app core.App) config.Config { return config.From(app.Store()) }

func ipHash(e *core.RequestEvent) string { return api.Hash("ip|" + e.RealIP()) }

func FailureDelay(previousFailures int) time.Duration {
	if previousFailures < FreeFailures {
		return 0
	}
	exponent := previousFailures + 1 - FreeFailures
	if exponent >= 6 {
		return MaxDelay
	}
	return time.Duration(math.Pow(2, float64(exponent))) * time.Second
}

func digest(value string) []byte {
	sum := sha256.Sum256([]byte(value))
	return sum[:]
}

type loginRequest struct {
	Secret string `json:"secret"`
	Name   string `json:"name"`
}

func login(e *core.RequestEvent) error {
	cfg := settings(e.App)
	if !cfg.AdminEnabled() {
		return fail(e, http.StatusNotFound, ErrAdminDisabled, "admin view is disabled on this server")
	}
	var req loginRequest
	body := http.MaxBytesReader(e.Response, e.Request.Body, 4096)
	if err := decodeBody(body, &req); err != nil {
		return fail(e, http.StatusBadRequest, ErrInvalidPayload, "send {secret, name} as JSON")
	}
	actor := strings.TrimSpace(req.Name)
	if actor == "" {
		actor = "admin"
	}
	actor = truncate(actor, maxActorNameLength)
	key := ipHash(e)
	failures, err := api.RecentFailures(e.App, model.AuthFailureAdmin, key, FailureWindow)
	if err != nil {
		return e.InternalServerError("", err)
	}
	if delay := FailureDelay(failures); delay > 0 {
		Sleep.Get()(e.Request.Context(), delay)
	}
	if subtle.ConstantTimeCompare(digest(req.Secret), digest(cfg.AdminSecret)) != 1 {
		if err := api.RecordFailure(e.App, model.AuthFailureAdmin, key); err != nil {
			return e.InternalServerError("", err)
		}
		e.Set(routes.ActorKey, actor)
		if err := store.Audit(e.App, e, store.AuditEntry{Action: ActionLoginFailed, Target: "admin_sessions", IPHash: key}); err != nil {
			return e.InternalServerError("", err)
		}
		return fail(e, http.StatusUnauthorized, ErrBadSecret, "wrong admin secret")
	}
	token := newSessionToken()
	expires := time.Now().UTC().Add(SessionTTL)
	collection, err := e.App.FindCollectionByNameOrId("admin_sessions")
	if err != nil {
		return e.InternalServerError("", err)
	}
	row := core.NewRecord(collection)
	row.Set("token_hash", api.Hash(token))
	row.Set("actor", actor)
	row.Set("ip_hash", key)
	row.Set("ua", truncate(e.Request.UserAgent(), 300))
	row.Set("expires", expires)
	if err := e.App.Save(row); err != nil {
		return e.InternalServerError("", err)
	}
	e.Set(routes.ActorKey, actor)
	e.Set(routes.AdminSessionKey, row.Id)
	if err := store.Audit(e.App, e, store.AuditEntry{Action: ActionLoginOK, Target: "admin_sessions/" + row.Id, IPHash: key}); err != nil {
		return e.InternalServerError("", err)
	}
	e.SetCookie(&http.Cookie{
		Name: CookieName, Value: token, Path: "/", MaxAge: int(SessionTTL / time.Second),
		HttpOnly: true, Secure: cfg.SecureCookies(), SameSite: http.SameSiteStrictMode,
	})
	return e.NoContent(http.StatusNoContent)
}

func newSessionToken() string {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(buf)
}

func guard(e *core.RequestEvent) error {
	cfg := settings(e.App)
	if !cfg.AdminEnabled() {
		return fail(e, http.StatusNotFound, ErrAdminDisabled, "admin view is disabled on this server")
	}
	session, err := currentSession(e)
	if err != nil {
		return fail(e, http.StatusUnauthorized, ErrLoginRequired, "log in at /admin/login")
	}
	if mutating(e.Request.Method) && e.Request.Header.Get("Origin") != strings.TrimRight(cfg.PublicURL, "/") {
		return fail(e, http.StatusForbidden, ErrBadOrigin, "cross-site admin request refused")
	}
	e.Set(routes.ActorKey, session.GetString("actor"))
	e.Set(routes.AdminSessionKey, session.Id)
	return nil
}

func mutating(method string) bool {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return false
	}
	return true
}

var errNoSession = errors.New("no admin session")

func currentSession(e *core.RequestEvent) (*core.Record, error) {
	cookie, err := e.Request.Cookie(CookieName)
	if err != nil || cookie.Value == "" {
		return nil, errNoSession
	}
	session, err := e.App.FindFirstRecordByFilter("admin_sessions", "token_hash = {:h}", dbx.Params{"h": api.Hash(cookie.Value)})
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errNoSession
	}
	if err != nil {
		return nil, err
	}
	if session.GetBool("revoked") || !session.GetDateTime("expires").Time().After(time.Now().UTC()) {
		return nil, errNoSession
	}
	return session, nil
}

func logout(e *core.RequestEvent) error {
	sessionID, _ := e.Get(routes.AdminSessionKey).(string)
	if err := store.Audit(e.App, e, store.AuditEntry{Action: ActionLogout, Target: "admin_sessions/" + sessionID, IPHash: ipHash(e)}); err != nil {
		return e.InternalServerError("", err)
	}
	if session, err := e.App.FindRecordById("admin_sessions", sessionID); err == nil {
		session.Set("revoked", true)
		if err := e.App.Save(session); err != nil {
			return e.InternalServerError("", err)
		}
	}
	e.SetCookie(&http.Cookie{
		Name: CookieName, Value: "", Path: "/", MaxAge: -1,
		HttpOnly: true, Secure: settings(e.App).SecureCookies(), SameSite: http.SameSiteStrictMode,
	})
	return e.NoContent(http.StatusNoContent)
}

func me(e *core.RequestEvent) error {
	sessionID, _ := e.Get(routes.AdminSessionKey).(string)
	session, err := e.App.FindRecordById("admin_sessions", sessionID)
	if err != nil {
		return fail(e, http.StatusUnauthorized, ErrLoginRequired, "log in at /admin/login")
	}
	return e.JSON(http.StatusOK, map[string]any{"actor": session.GetString("actor"), "expires": session.GetDateTime("expires").Time()})
}

func truncate(value string, max int) string {
	runes := []rune(value)
	if len(runes) <= max {
		return value
	}
	return string(runes[:max])
}

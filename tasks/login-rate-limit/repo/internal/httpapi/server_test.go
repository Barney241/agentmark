package httpapi_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/acmehq/accounts/internal/clock"
	"github.com/acmehq/accounts/internal/httpapi"
	"github.com/acmehq/accounts/internal/password"
	"github.com/acmehq/accounts/internal/session"
	"github.com/acmehq/accounts/internal/users"
)

type fixture struct {
	server *httpapi.Server
	clock  *clock.Fake
	users  *users.Store
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	fake := clock.NewFake(time.Date(2026, 3, 2, 9, 0, 0, 0, time.UTC))
	store := users.NewStore(password.Hasher{Iterations: 1000})
	if _, err := store.Create("alice", "Alice Moreau", "wonderland-42", fake.Now()); err != nil {
		t.Fatal(err)
	}
	server := httpapi.New(httpapi.Config{
		Users:    store,
		Sessions: session.NewManager(fake, time.Hour),
		Clock:    fake,
	})
	return fixture{server: server, clock: fake, users: store}
}

func (f fixture) login(t *testing.T, username, secret string) *httptest.ResponseRecorder {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"username": username, "password": secret})
	req := httptest.NewRequest(http.MethodPost, "/api/login", strings.NewReader(string(body)))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	f.server.ServeHTTP(rec, req)
	return rec
}

func TestLoginIssuesSession(t *testing.T) {
	f := newFixture(t)
	rec := f.login(t, "alice", "wonderland-42")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body)
	}
	var got struct {
		Token string `json:"token"`
	}
	json.NewDecoder(rec.Body).Decode(&got)
	if got.Token == "" {
		t.Fatal("expected a token")
	}
}

func TestLoginRejectsWrongPassword(t *testing.T) {
	f := newFixture(t)
	rec := f.login(t, "alice", "nope")
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d", rec.Code)
	}
}

func TestSessionExpires(t *testing.T) {
	f := newFixture(t)
	var got struct {
		Token string `json:"token"`
	}
	json.NewDecoder(f.login(t, "alice", "wonderland-42").Body).Decode(&got)
	f.clock.Advance(2 * time.Hour)
	req := httptest.NewRequest(http.MethodGet, "/api/me", nil)
	req.Header.Set("Authorization", "Bearer "+got.Token)
	rec := httptest.NewRecorder()
	f.server.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401 after expiry", rec.Code)
	}
}

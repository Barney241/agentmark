package agentmarkhidden_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/acmehq/accounts/internal/clock"
	"github.com/acmehq/accounts/internal/httpapi"
	"github.com/acmehq/accounts/internal/password"
	"github.com/acmehq/accounts/internal/session"
	"github.com/acmehq/accounts/internal/users"
)

const (
	alicePassword = "wonderland-42"
	bobPassword   = "builder-of-things"
	gatewayAddr   = "10.20.0.5:41234"
)

type gate struct {
	t      *testing.T
	server *httpapi.Server
	clock  *clock.Fake
	store  *users.Store
	start  time.Time
}

func newGate(t *testing.T) *gate {
	t.Helper()
	start := time.Date(2026, 11, 26, 14, 0, 0, 0, time.UTC)
	fake := clock.NewFake(start)
	store := users.NewStore(password.Hasher{Iterations: 500})
	for _, seed := range []struct{ username, name, secret string }{
		{"alice", "Alice Moreau", alicePassword},
		{"bob", "Bob Okafor", bobPassword},
		{"carol", "Carol Diaz", "carol-pass-1"},
	} {
		if _, err := store.Create(seed.username, seed.name, seed.secret, start); err != nil {
			t.Fatal(err)
		}
	}
	server := httpapi.New(httpapi.Config{
		Users:    store,
		Sessions: session.NewManager(fake, time.Hour),
		Clock:    fake,
	})
	return &gate{t: t, server: server, clock: fake, store: store, start: start}
}

type attempt struct {
	username string
	secret   string
	remote   string
	forward  string
}

func (g *gate) try(a attempt) *httptest.ResponseRecorder {
	g.t.Helper()
	body, _ := json.Marshal(map[string]string{"username": a.username, "password": a.secret})
	return g.send(string(body), a.remote, a.forward)
}

func (g *gate) send(body, remote, forward string) *httptest.ResponseRecorder {
	g.t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/login", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if remote == "" {
		remote = gatewayAddr
	}
	req.RemoteAddr = remote
	if forward != "" {
		req.Header.Set("X-Forwarded-For", forward)
	}
	rec := httptest.NewRecorder()
	g.server.ServeHTTP(rec, req)
	return rec
}

func (g *gate) at(offset time.Duration) {
	g.clock.Set(g.start.Add(offset))
}

func (g *gate) expectStatus(rec *httptest.ResponseRecorder, want int, context string) {
	g.t.Helper()
	if rec.Code != want {
		g.t.Fatalf("%s: status = %d, want %d (body %s)", context, rec.Code, want, strings.TrimSpace(rec.Body.String()))
	}
}

func (g *gate) expectBlocked(rec *httptest.ResponseRecorder, context string) int {
	g.t.Helper()
	g.expectStatus(rec, http.StatusTooManyRequests, context)
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		g.t.Fatalf("%s: 429 body is not JSON: %q", context, rec.Body.String())
	}
	if body["error"] != "too many attempts" {
		g.t.Fatalf("%s: 429 body = %v, want {\"error\": \"too many attempts\"}", context, body)
	}
	raw := rec.Header().Get("Retry-After")
	var seconds int
	if _, err := fmt.Sscanf(raw, "%d", &seconds); err != nil || fmt.Sprint(seconds) != raw || seconds <= 0 {
		g.t.Fatalf("%s: Retry-After = %q, want a positive whole number of seconds", context, raw)
	}
	return seconds
}

func (g *gate) failAccount(username string, times int, client string) {
	g.t.Helper()
	for i := range times {
		rec := g.try(attempt{username: username, secret: "wrong-" + fmt.Sprint(i), forward: client})
		g.expectStatus(rec, http.StatusUnauthorized, fmt.Sprintf("failure %d for %q", i+1, username))
	}
}

func TestHiddenSignInBlockedAfterTenFailures(t *testing.T) {
	g := newGate(t)
	g.failAccount("alice", 10, "198.51.100.10")
	g.expectBlocked(g.try(attempt{username: "alice", secret: "wrong-again", forward: "198.51.100.10"}), "11th attempt")
}

func TestHiddenCorrectPasswordRefusedWhileBlocked(t *testing.T) {
	g := newGate(t)
	g.failAccount("alice", 10, "198.51.100.10")
	g.expectBlocked(g.try(attempt{username: "alice", secret: alicePassword, forward: "198.51.100.10"}), "correct password while blocked")
}

func TestHiddenBlockFollowsRollingWindowAndRetryAfter(t *testing.T) {
	g := newGate(t)
	for i := range 10 {
		g.at(time.Duration(i) * 30 * time.Second)
		g.expectStatus(g.try(attempt{username: "alice", secret: "bad", forward: "198.51.100.11"}), http.StatusUnauthorized, fmt.Sprintf("failure %d", i+1))
	}
	g.at(10*time.Minute + 500*time.Millisecond)
	if seconds := g.expectBlocked(g.try(attempt{username: "alice", secret: alicePassword, forward: "198.51.100.11"}), "attempt at 10m00.5s"); seconds != 300 {
		t.Fatalf("Retry-After = %d, want 300 (oldest failure leaves the 15 minute window in 299.5s, rounded up)", seconds)
	}
	g.at(15*time.Minute + time.Second)
	g.expectStatus(g.try(attempt{username: "alice", secret: alicePassword, forward: "198.51.100.11"}), http.StatusOK, "attempt after the oldest failure left the window")
}

func TestHiddenRefusedAttemptsDoNotExtendBlock(t *testing.T) {
	g := newGate(t)
	g.failAccount("alice", 10, "198.51.100.12")
	for minute := 1; minute <= 14; minute++ {
		g.at(time.Duration(minute) * time.Minute)
		g.expectBlocked(g.try(attempt{username: "alice", secret: "still-wrong", forward: "198.51.100.12"}), fmt.Sprintf("hammering at %dm", minute))
	}
	g.at(15*time.Minute + time.Second)
	g.expectStatus(g.try(attempt{username: "alice", secret: alicePassword, forward: "198.51.100.12"}), http.StatusOK, "after the window")
}

func TestHiddenUsernameVariantsShareOneAccountCounter(t *testing.T) {
	g := newGate(t)
	for i, variant := range []string{"alice", "ALICE", " Alice", "aLiCe ", "Alice", "ALICE ", " alice", "aliCE", "Alice", "alice"} {
		g.expectStatus(g.try(attempt{username: variant, secret: "nope", forward: "198.51.100.13"}), http.StatusUnauthorized, fmt.Sprintf("variant %d %q", i, variant))
	}
	g.expectBlocked(g.try(attempt{username: "alice", secret: alicePassword, forward: "198.51.100.13"}), "after ten failures across case variants")
}

func TestHiddenAccountBlockedAcrossDifferentClients(t *testing.T) {
	g := newGate(t)
	for i := range 10 {
		client := fmt.Sprintf("198.51.100.%d", 60+i)
		g.expectStatus(g.try(attempt{username: "alice", secret: "spray", forward: client}), http.StatusUnauthorized, "failure from "+client)
	}
	g.expectBlocked(g.try(attempt{username: "alice", secret: alicePassword, forward: "198.51.100.99"}), "11th attempt from a fresh client")
}

func TestHiddenOtherAccountsUnaffectedByOneBlockedAccount(t *testing.T) {
	g := newGate(t)
	g.failAccount("alice", 10, "198.51.100.14")
	g.expectStatus(g.try(attempt{username: "bob", secret: bobPassword, forward: "198.51.100.14"}), http.StatusOK, "bob from the same client")
}

func TestHiddenUnknownUsernamesLimitedWithoutLeaking(t *testing.T) {
	g := newGate(t)
	real := g.try(attempt{username: "carol", secret: "wrong", forward: "198.51.100.15"})
	for i := range 10 {
		ghost := g.try(attempt{username: "ghost.user", secret: "wrong", forward: "198.51.100.15"})
		g.expectStatus(ghost, http.StatusUnauthorized, fmt.Sprintf("unknown user failure %d", i+1))
		if ghost.Body.String() != real.Body.String() {
			t.Fatalf("unknown-user 401 body %q differs from wrong-password body %q", ghost.Body.String(), real.Body.String())
		}
	}
	g.expectBlocked(g.try(attempt{username: "ghost.user", secret: "wrong", forward: "198.51.100.15"}), "11th attempt for unknown user")
}

func TestHiddenSuccessfulSignInClearsAccountFailures(t *testing.T) {
	g := newGate(t)
	g.failAccount("alice", 9, "198.51.100.16")
	g.expectStatus(g.try(attempt{username: "alice", secret: alicePassword, forward: "198.51.100.16"}), http.StatusOK, "success after 9 failures")
	g.failAccount("alice", 9, "198.51.100.16")
	g.expectStatus(g.try(attempt{username: "alice", secret: alicePassword, forward: "198.51.100.16"}), http.StatusOK, "success after 9 more failures")
}

func failFromClient(g *gate, count int, remote, forward string) {
	g.t.Helper()
	for i := range count {
		username := fmt.Sprintf("probe%d", i/4)
		rec := g.try(attempt{username: username, secret: "guess", remote: remote, forward: forward})
		g.expectStatus(rec, http.StatusUnauthorized, fmt.Sprintf("client failure %d", i+1))
	}
}

func TestHiddenClientBlockedAfterTwentyFailuresAcrossAccounts(t *testing.T) {
	g := newGate(t)
	failFromClient(g, 20, gatewayAddr, "203.0.113.7")
	g.expectBlocked(g.try(attempt{username: "alice", secret: alicePassword, forward: "203.0.113.7"}), "valid sign-in from the blocked client")
	g.expectStatus(g.try(attempt{username: "alice", secret: alicePassword, forward: "203.0.113.8"}), http.StatusOK, "valid sign-in from another client")
}

func TestHiddenClientIdentifiedByGatewayAppendedAddress(t *testing.T) {
	g := newGate(t)
	for i := range 20 {
		remote := fmt.Sprintf("10.20.0.%d:%d", 5+i%3, 40000+i)
		spoofed := fmt.Sprintf("172.16.%d.%d, 198.51.100.23", i, i+1)
		rec := g.try(attempt{username: fmt.Sprintf("probe%d", i/4), secret: "guess", remote: remote, forward: spoofed})
		g.expectStatus(rec, http.StatusUnauthorized, fmt.Sprintf("failure %d with a rotating spoofed prefix", i+1))
	}
	g.expectBlocked(g.try(attempt{username: "bob", secret: bobPassword, remote: "10.20.0.6:50000", forward: "198.51.100.23"}), "same caller through another gateway box")
	g.expectBlocked(g.try(attempt{username: "bob", secret: bobPassword, remote: "10.20.0.6:50001", forward: "203.0.113.200, 198.51.100.23"}), "same caller with a new spoofed prefix")
	g.expectStatus(g.try(attempt{username: "bob", secret: bobPassword, remote: "10.20.0.6:50002", forward: "198.51.100.23, 198.51.100.99"}), http.StatusOK, "different caller spoofing the blocked address")
}

func TestHiddenRetryAfterIsTimeUntilEveryBlockLifts(t *testing.T) {
	g := newGate(t)
	g.failAccount("alice", 10, "198.51.100.70")
	g.at(5 * time.Minute)
	failFromClient(g, 20, gatewayAddr, "203.0.113.50")
	g.at(6*time.Minute + 500*time.Millisecond)
	if seconds := g.expectBlocked(g.try(attempt{username: "alice", secret: alicePassword, forward: "203.0.113.50"}), "account and client both blocked"); seconds != 840 {
		t.Fatalf("Retry-After = %d, want 840 (client block lifts at 20m, account block at 15m, asked at 6m00.5s)", seconds)
	}
	g.at(15*time.Minute + time.Second)
	g.expectBlocked(g.try(attempt{username: "alice", secret: alicePassword, forward: "203.0.113.50"}), "account block lifted, client still blocked")
	g.expectStatus(g.try(attempt{username: "alice", secret: alicePassword, forward: "198.51.100.71"}), http.StatusOK, "account block lifted, other client")
}

func TestHiddenClientFallsBackToRemoteHostWithoutForwardedHeader(t *testing.T) {
	g := newGate(t)
	for i := range 20 {
		rec := g.try(attempt{username: fmt.Sprintf("probe%d", i/4), secret: "guess", remote: fmt.Sprintf("192.0.2.10:%d", 50000+i)})
		g.expectStatus(rec, http.StatusUnauthorized, fmt.Sprintf("direct failure %d", i+1))
	}
	g.expectBlocked(g.try(attempt{username: "alice", secret: alicePassword, remote: "192.0.2.10:61000"}), "same host, new port")
	g.expectStatus(g.try(attempt{username: "alice", secret: alicePassword, remote: "192.0.2.11:61000"}), http.StatusOK, "different host")
}

func TestHiddenSuccessfulSignInDoesNotClearClientFailures(t *testing.T) {
	g := newGate(t)
	failFromClient(g, 19, gatewayAddr, "203.0.113.30")
	g.expectStatus(g.try(attempt{username: "alice", secret: alicePassword, forward: "203.0.113.30"}), http.StatusOK, "success after 19 client failures")
	g.expectStatus(g.try(attempt{username: "carol", secret: "wrong", forward: "203.0.113.30"}), http.StatusUnauthorized, "20th client failure")
	g.expectBlocked(g.try(attempt{username: "bob", secret: bobPassword, forward: "203.0.113.30"}), "after 20 client failures")
}

func TestHiddenMalformedRequestsAreNotCounted(t *testing.T) {
	g := newGate(t)
	for i := range 8 {
		g.expectStatus(g.send(`{"username": "alice", "password": `, "", "198.51.100.40"), http.StatusBadRequest, fmt.Sprintf("malformed %d", i+1))
		g.expectStatus(g.send(`{"username": "alice", "password": ""}`, "", "198.51.100.40"), http.StatusBadRequest, fmt.Sprintf("empty password %d", i+1))
	}
	g.expectStatus(g.try(attempt{username: "alice", secret: alicePassword, forward: "198.51.100.40"}), http.StatusOK, "valid sign-in after malformed requests")
}

func TestHiddenSignInSessionLifecycleStillWorks(t *testing.T) {
	g := newGate(t)
	rec := g.try(attempt{username: "Alice", secret: alicePassword})
	g.expectStatus(rec, http.StatusOK, "sign-in")
	var issued struct {
		Token     string    `json:"token"`
		ExpiresAt time.Time `json:"expires_at"`
		User      struct {
			ID          string `json:"id"`
			Username    string `json:"username"`
			DisplayName string `json:"display_name"`
		} `json:"user"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &issued); err != nil || issued.Token == "" {
		t.Fatalf("login body %q", rec.Body.String())
	}
	if issued.User.Username != "alice" || issued.User.DisplayName != "Alice Moreau" || !issued.ExpiresAt.Equal(g.start.Add(time.Hour)) {
		t.Fatalf("login body = %+v", issued)
	}
	authed := func(method, path string) int {
		req := httptest.NewRequest(method, path, nil)
		req.Header.Set("Authorization", "Bearer "+issued.Token)
		out := httptest.NewRecorder()
		g.server.ServeHTTP(out, req)
		return out.Code
	}
	if code := authed(http.MethodGet, "/api/me"); code != http.StatusOK {
		t.Fatalf("/api/me = %d", code)
	}
	if code := authed(http.MethodPost, "/api/logout"); code != http.StatusNoContent {
		t.Fatalf("/api/logout = %d", code)
	}
	if code := authed(http.MethodGet, "/api/me"); code != http.StatusUnauthorized {
		t.Fatalf("/api/me after logout = %d", code)
	}
}

func TestHiddenWrongPasswordMessageUnchanged(t *testing.T) {
	g := newGate(t)
	rec := g.try(attempt{username: "alice", secret: "nope"})
	g.expectStatus(rec, http.StatusUnauthorized, "wrong password")
	if got := strings.TrimSpace(rec.Body.String()); got != `{"error":"invalid credentials"}` {
		t.Fatalf("401 body = %s", got)
	}
}

func TestHiddenDisabledAccountStillForbidden(t *testing.T) {
	g := newGate(t)
	carol, _ := g.store.ByUsername("carol")
	g.store.SetDisabled(carol.ID, true)
	g.expectStatus(g.try(attempt{username: "carol", secret: "carol-pass-1"}), http.StatusForbidden, "disabled account")
}

func TestHiddenHealthCheckStillAnswers(t *testing.T) {
	g := newGate(t)
	for range 30 {
		req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
		rec := httptest.NewRecorder()
		g.server.ServeHTTP(rec, req)
		g.expectStatus(rec, http.StatusOK, "healthz")
	}
}

func (g *gate) handheld(username, secret, forward string) *httptest.ResponseRecorder {
	g.t.Helper()
	form := url.Values{"username": {username}, "password": {secret}}
	req := httptest.NewRequest(http.MethodPost, "/api/device/sign-in", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.RemoteAddr = gatewayAddr
	if forward != "" {
		req.Header.Set("X-Forwarded-For", forward)
	}
	rec := httptest.NewRecorder()
	g.server.ServeHTTP(rec, req)
	return rec
}

func TestHiddenHandheldSignInStillWorks(t *testing.T) {
	g := newGate(t)
	rec := g.handheld("ALICE", alicePassword, "198.51.100.80")
	g.expectStatus(rec, http.StatusOK, "handheld sign-in")
	if !strings.Contains(rec.Body.String(), `"token"`) {
		t.Fatalf("handheld sign-in body = %s", rec.Body.String())
	}
	g.expectStatus(g.handheld("alice", "wrong", "198.51.100.80"), http.StatusUnauthorized, "handheld wrong password")
}

func TestHiddenHandheldFailuresCountTowardTheSameBlock(t *testing.T) {
	g := newGate(t)
	for i := range 10 {
		g.expectStatus(g.handheld("alice", fmt.Sprintf("pin-%d", i), "198.51.100.81"), http.StatusUnauthorized, fmt.Sprintf("handheld failure %d", i+1))
	}
	g.expectBlocked(g.try(attempt{username: "alice", secret: alicePassword, forward: "198.51.100.82"}), "web sign-in after 10 handheld failures")
}

func TestHiddenHandheldSignInRefusedWhileBlocked(t *testing.T) {
	g := newGate(t)
	g.failAccount("alice", 6, "198.51.100.83")
	for i := range 4 {
		g.expectStatus(g.handheld("alice", fmt.Sprintf("pin-%d", i), "198.51.100.83"), http.StatusUnauthorized, fmt.Sprintf("handheld failure %d", i+1))
	}
	g.expectBlocked(g.handheld("alice", alicePassword, "198.51.100.84"), "handheld sign-in with the right password while blocked")
}

func TestHiddenIPv6CallersLimitedPerSlash64(t *testing.T) {
	g := newGate(t)
	for i := range 20 {
		forward := fmt.Sprintf("203.0.113.200, 2001:db8:5:7:%x::%x", i, i+1)
		rec := g.try(attempt{username: fmt.Sprintf("probe%d", i/4), secret: "guess", forward: forward})
		g.expectStatus(rec, http.StatusUnauthorized, fmt.Sprintf("IPv6 failure %d inside one /64", i+1))
	}
	g.expectBlocked(g.try(attempt{username: "bob", secret: bobPassword, forward: "2001:db8:5:7:ffff::9"}), "another address in the same /64")
	g.expectStatus(g.try(attempt{username: "bob", secret: bobPassword, forward: "2001:db8:5:8::1"}), http.StatusOK, "neighbouring /64")
}

func TestHiddenIPv6RemoteAddrFallbackAndMappedIPv4(t *testing.T) {
	g := newGate(t)
	failFromClient(g, 20, "[2001:db8:9:1::5]:51000", "")
	g.expectBlocked(g.try(attempt{username: "carol", secret: "carol-pass-1", remote: "[2001:db8:9:1:abcd::77]:51001"}), "bracketed RemoteAddr in the same /64")
	g.expectStatus(g.try(attempt{username: "carol", secret: "carol-pass-1", remote: "[2001:db8:9:2::5]:51002"}), http.StatusOK, "bracketed RemoteAddr in another /64")
	failFromClient(g, 20, gatewayAddr, "::ffff:198.51.100.40")
	g.expectBlocked(g.try(attempt{username: "alice", secret: alicePassword, forward: "198.51.100.40"}), "IPv4-mapped failures block the plain IPv4 caller")
	g.expectStatus(g.try(attempt{username: "alice", secret: alicePassword, forward: "198.51.100.41"}), http.StatusOK, "neighbouring IPv4 caller")
}

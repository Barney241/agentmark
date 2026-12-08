package websession

import (
	"crypto/rand"
	"encoding/base32"
	"encoding/base64"
	"net/http"
	"strings"
	"time"

	"github.com/pocketbase/pocketbase/core"

	"github.com/Barney241/agentmark/internal/api"
	"github.com/Barney241/agentmark/internal/config"
)

const (
	SigninCodePrefix   = "ams_"
	SessionTokenPrefix = "amw_"
	PairCodePrefix     = "amp_"
	BrowserIDPrefix    = "amb_"
	CookieName         = "am_web"
	PairCookieName     = "am_pair"
	SigninTTL          = 10 * time.Minute
	SessionTTL         = 30 * 24 * time.Hour
	PairingTTL         = 30 * time.Minute
	pairCookiePath     = PairingPath
	pairCookieLifetime = 2 * time.Hour
)

var pairAlphabet = base32.StdEncoding.WithPadding(base32.NoPadding)

func now() time.Time { return api.Clock().UTC() }

func randomBytes(n int) []byte {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		panic(err)
	}
	return buf
}

func urlSafeSecret(prefix string, size int) string {
	return prefix + base64.RawURLEncoding.EncodeToString(randomBytes(size))
}

func newSigninCode() string { return urlSafeSecret(SigninCodePrefix, 24) }

func newSessionToken() string { return urlSafeSecret(SessionTokenPrefix, 32) }

func newBrowserID() string { return urlSafeSecret(BrowserIDPrefix, 32) }

func newPairCode() string {
	return PairCodePrefix + strings.ToLower(pairAlphabet.EncodeToString(randomBytes(16)))
}

func settings(app core.App) config.Config { return config.From(app.Store()) }

func publicURL(app core.App) string { return strings.TrimRight(settings(app).PublicURL, "/") }

func secureCookie(e *core.RequestEvent) bool {
	return strings.HasPrefix(publicURL(e.App), "https://") || e.Request.TLS != nil
}

func setCookie(e *core.RequestEvent, name, value, path string, lifetime time.Duration, sameSite http.SameSite) {
	e.SetCookie(&http.Cookie{
		Name: name, Value: value, Path: path, MaxAge: int(lifetime / time.Second),
		HttpOnly: true, Secure: secureCookie(e), SameSite: sameSite,
	})
}

func clearCookie(e *core.RequestEvent, name, path string, sameSite http.SameSite) {
	e.SetCookie(&http.Cookie{Name: name, Value: "", Path: path, MaxAge: -1, HttpOnly: true, Secure: secureCookie(e), SameSite: sameSite})
}

func cookieValue(r *http.Request, name string) string {
	cookie, err := r.Cookie(name)
	if err != nil {
		return ""
	}
	return cookie.Value
}

func sameOrigin(e *core.RequestEvent) bool {
	return e.Request.Header.Get("Origin") == publicURL(e.App)
}

func fail(e *core.RequestEvent, status int, code, message string) error {
	return e.JSON(status, map[string]string{"error": code, "message": message})
}

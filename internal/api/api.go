package api

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/pocketbase/pocketbase/core"

	"github.com/Barney241/agentmark/internal/config"
)

const (
	DeviceTokenPrefix = "amd_"
	TaskTokenPrefix   = "amt_"
	MCPTokenPrefix    = "amm_"
	CanaryTokenPrefix = "ac_"
	UploadGrace       = 120 * time.Second
	maxJSONBody       = 1 << 20
)

const (
	ErrUnknownCode      = "unknown_code"
	ErrLinkRequired     = "link_required"
	ErrSessionClosed    = "session_closed"
	ErrDeleted          = "deleted"
	ErrExpired          = "expired"
	ErrRateLimited      = "rate_limited"
	ErrDeviceRevoked    = "device_revoked"
	ErrUnauthorized     = "unauthorized"
	ErrNotOpen          = "not_open"
	ErrTrackRequired    = "track_required"
	ErrNotFound         = "not_found"
	ErrAlreadySubmitted = "already_submitted"
	ErrDeadlinePassed   = "deadline_passed"
	ErrInvalidPayload   = "invalid_payload"
	ErrUnsafeDiff       = "unsafe_diff"
	ErrPayloadTooLarge  = "payload_too_large"
	ErrNotStarted       = "not_started"
	ErrBadRequest       = "bad_request"
	ErrNameTaken        = "name_taken"
)

const (
	unknownCodeMessage    = "no open session with that code and email"
	unknownSessionMessage = "no session with that code: check the code the organizer gave you"
)

var crockford = base32.NewEncoding("0123456789ABCDEFGHJKMNPQRSTVWXYZ").WithPadding(base32.NoPadding)

var Clock = func() time.Time { return time.Now().UTC() }

func now() time.Time { return Clock().UTC() }

func fail(e *core.RequestEvent, status int, code, message string) error {
	return e.JSON(status, map[string]string{"error": code, "message": message})
}

func Hash(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

func randomBytes(n int) []byte {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		panic(err)
	}
	return buf
}

func NewDeviceToken() string {
	return DeviceTokenPrefix + base64.RawURLEncoding.EncodeToString(randomBytes(32))
}

func newTaskToken() string {
	return TaskTokenPrefix + strings.ToLower(crockford.EncodeToString(randomBytes(13))[:20])
}

func newCanaryToken() string {
	return CanaryTokenPrefix + strings.ToLower(crockford.EncodeToString(randomBytes(10))[:16])
}

func randomCode(chars int) string {
	return crockford.EncodeToString(randomBytes(chars))[:chars]
}

const ParticipantHandlePrefix = "Participant "

func NewParticipantHandle() string { return ParticipantHandlePrefix + randomCode(4) }

func NewJoinCode() string { return randomCode(4) + "-" + randomCode(4) }

func normalizeCode(code string) string {
	return strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(code), " ", ""))
}

func NormalizeEmail(email string) string { return strings.ToLower(strings.TrimSpace(email)) }

func decodeJSON(e *core.RequestEvent, dst any) error {
	body := http.MaxBytesReader(e.Response, e.Request.Body, maxJSONBody)
	err := json.NewDecoder(body).Decode(dst)
	if errors.Is(err, io.EOF) {
		return nil
	}
	return err
}

func cfg(app core.App) config.Config { return config.From(app.Store()) }

func publicURL(app core.App) string { return strings.TrimRight(cfg(app).PublicURL, "/") }

func ReportURL(app core.App, reportID, taskID string) string {
	url := publicURL(app) + "/r/" + reportID
	if taskID != "" {
		url += "#" + taskID
	}
	return url
}

func ipKey(e *core.RequestEvent, scope string) string { return Hash(e.RealIP() + "|" + scope) }

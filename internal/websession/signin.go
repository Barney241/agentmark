package websession

import (
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"

	"github.com/Barney241/agentmark/internal/api"
	"github.com/Barney241/agentmark/internal/model"
	"github.com/Barney241/agentmark/internal/registry/routes"
	"github.com/Barney241/agentmark/internal/web"
)

const (
	OpenPath             = "/api/am/session"
	SigninPagePrefix     = "/signin/"
	SigninFailureLimit   = 30
	SigninFailureWindow  = SigninTTL
	RedactedSigninPath   = SigninPagePrefix + "[redacted]"
	signinCollection     = "web_signins"
	maxOpenBody          = 4096
	afterSigninPath      = "/me"
	logScrubMiddleware   = "websession.scrub_signin_path"
	logScrubMiddlewarePr = 0
)

func init() {
	routes.Register(routes.Route{Audience: routes.Participant, Method: http.MethodPost, Path: OpenPath, Handle: openWeb})
	routes.Register(routes.Route{Audience: routes.Public, Method: http.MethodGet, Path: SigninPagePrefix + "{code}", Handle: redeem})
	routes.Use(routes.Middleware{Name: logScrubMiddleware, Priority: logScrubMiddlewarePr, Handle: scrubSigninPath})
}

const SignoutAll = "all"

type openRequest struct {
	Pair    string `json:"pair"`
	Signout string `json:"signout"`
}

type OpenResponse struct {
	SigninURL     string             `json:"signin_url,omitempty"`
	Expires       *time.Time         `json:"expires,omitempty"`
	Paired        bool               `json:"paired"`
	PairedBrowser *api.PairedBrowser `json:"paired_browser,omitempty"`
	SignedOut     *int               `json:"signed_out,omitempty"`
}

func openWeb(e *core.RequestEvent) error {
	var req openRequest
	body := http.MaxBytesReader(e.Response, e.Request.Body, maxOpenBody)
	if err := json.NewDecoder(body).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
		return fail(e, http.StatusBadRequest, api.ErrInvalidPayload, `send {}, {"pair": "amp_…"} or {"signout": "all"}`)
	}
	participant, device := api.AuthedParticipant(e), api.AuthedDevice(e)
	switch req.Signout {
	case "":
	case SignoutAll:
		ended, err := EndAllSessions(e.App, participant.Id)
		if err != nil {
			return e.InternalServerError("", err)
		}
		return e.JSON(http.StatusOK, OpenResponse{SignedOut: &ended})
	default:
		return fail(e, http.StatusBadRequest, api.ErrInvalidPayload, `signout must be "all"`)
	}
	if pair := strings.TrimSpace(req.Pair); pair != "" {
		browser, err := Bind(e.App, pair, participant.Id, device.Id)
		if err != nil {
			return e.InternalServerError("", err)
		}
		return e.JSON(http.StatusOK, OpenResponse{Paired: browser != nil, PairedBrowser: browser})
	}
	code, expires, err := MintSignin(e.App, participant.Id, device.Id)
	if err != nil {
		return e.InternalServerError("", err)
	}
	return e.JSON(http.StatusOK, OpenResponse{SigninURL: publicURL(e.App) + SigninPagePrefix + code, Expires: &expires})
}

func MintSignin(app core.App, participantID, deviceID string) (string, time.Time, error) {
	collection, err := app.FindCollectionByNameOrId(signinCollection)
	if err != nil {
		return "", time.Time{}, err
	}
	code := newSigninCode()
	expires := expiresIn(SigninTTL)
	row := core.NewRecord(collection)
	row.Set("participant", participantID)
	row.Set("device", deviceID)
	row.Set("code_hash", api.Hash(code))
	row.Set("expires", expires)
	return code, expires, app.Save(row)
}

func redeem(e *core.RequestEvent) error {
	header := e.Response.Header()
	header.Set("Referrer-Policy", "no-referrer")
	header.Set("Cache-Control", "no-store")
	failureKey := api.Hash("signin|" + e.RealIP())
	failures, err := api.RecentFailures(e.App, model.AuthFailureSignin, failureKey, SigninFailureWindow)
	if err != nil {
		return e.InternalServerError("", err)
	}
	if failures >= SigninFailureLimit {
		return signinRefused(e, http.StatusTooManyRequests, "Too many sign-in attempts", "Wait a few minutes, then run `agentmark open` in your terminal again.")
	}
	identity, err := ClaimSignin(e.App, e.Request.PathValue("code"))
	if errors.Is(err, errSigninUnusable) {
		if err := api.RecordFailure(e.App, model.AuthFailureSignin, failureKey); err != nil {
			return e.InternalServerError("", err)
		}
		return signinRefused(e, http.StatusGone, "This sign-in link has expired", "Sign-in links work once, for 10 minutes. Run `agentmark open` in your terminal to get a new one.")
	}
	if err != nil {
		return e.InternalServerError("", err)
	}
	if err := startSession(e, e.App, identity); err != nil {
		return e.InternalServerError("", err)
	}
	return e.Redirect(http.StatusSeeOther, afterSigninPath)
}

var errSigninUnusable = errors.New("sign-in code expired, used or unknown")

func ClaimSignin(app core.App, code string) (Identity, error) {
	var identity Identity
	err := app.RunInTransaction(func(tx core.App) error {
		row, err := tx.FindFirstRecordByFilter(signinCollection, "code_hash = {:h}", dbx.Params{"h": api.Hash(code)})
		if errors.Is(err, sql.ErrNoRows) {
			return errSigninUnusable
		}
		if err != nil {
			return err
		}
		if row.GetBool("used") || !row.GetDateTime("expires").Time().After(now()) {
			return errSigninUnusable
		}
		row.Set("used", true)
		if err := tx.Save(row); err != nil {
			return err
		}
		identity, err = identityOf(tx, row.GetString("participant"), row.GetString("device"))
		if err != nil {
			identity = Identity{}
		}
		return nil
	})
	if err == nil && identity.Participant == nil {
		err = errSigninUnusable
	}
	return identity, err
}

func signinRefused(e *core.RequestEvent, status int, heading, message string) error {
	return web.Render(e, web.Page{
		Template: "notfound",
		Title:    heading + " · agentmark",
		Status:   status,
		Heading:  heading,
		Message:  message,
		Scripts:  []string{"/static/js/pages/plain.js"},
	})
}

func scrubSigninPath(e *core.RequestEvent) error {
	err := e.Next()
	if strings.HasPrefix(e.Request.URL.Path, SigninPagePrefix) {
		e.Request.URL.Path = RedactedSigninPath
		e.Request.URL.RawPath = ""
		e.Request.URL.RawQuery = ""
	}
	return err
}

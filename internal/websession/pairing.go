package websession

import (
	"database/sql"
	"errors"
	"net/http"
	"time"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"

	"github.com/Barney241/agentmark/internal/api"
	"github.com/Barney241/agentmark/internal/registry/routes"
)

const (
	PairingPath       = "/api/am/web/pairing"
	pairingCollection = "web_pairings"
	PairingWaiting    = "waiting"
	PairingSignedIn   = "signed_in"
	PairingExpired    = "expired"
	ErrBadOrigin      = "bad_origin"
)

func init() {
	routes.Register(routes.Route{Audience: routes.Public, Method: http.MethodPost, Path: PairingPath, Handle: createPairing})
	routes.Register(routes.Route{Audience: routes.Public, Method: http.MethodGet, Path: PairingPath, Handle: pairingStatus})
	api.BrowserPairing.Use(Bind)
}

type PairingCode struct {
	PairCode string    `json:"pair_code"`
	Expires  time.Time `json:"expires"`
}

type PairingState struct {
	Status string `json:"status"`
	Name   string `json:"name,omitempty"`
}

func createPairing(e *core.RequestEvent) error {
	if !sameOrigin(e) {
		return fail(e, http.StatusForbidden, ErrBadOrigin, "cross-site request refused")
	}
	e.Response.Header().Set("Cache-Control", "no-store")
	row, browserID, err := openPairing(e.App, cookieValue(e.Request, PairCookieName))
	if err != nil {
		return e.InternalServerError("", err)
	}
	code := newPairCode()
	expires := expiresIn(PairingTTL)
	row.Set("code_hash", api.Hash(code))
	row.Set("expires", expires)
	if err := e.App.Save(row); err != nil {
		return e.InternalServerError("", err)
	}
	if browserID != "" {
		setCookie(e, PairCookieName, browserID, pairCookiePath, pairCookieLifetime, http.SameSiteStrictMode)
	}
	return e.JSON(http.StatusOK, PairingCode{PairCode: code, Expires: expires})
}

func openPairing(app core.App, browserID string) (*core.Record, string, error) {
	if row := unboundPairing(app, browserID); row != nil {
		return row, "", nil
	}
	collection, err := app.FindCollectionByNameOrId(pairingCollection)
	if err != nil {
		return nil, "", err
	}
	browserID = newBrowserID()
	row := core.NewRecord(collection)
	row.Set("browser_hash", api.Hash(browserID))
	return row, browserID, nil
}

func unboundPairing(app core.App, browserID string) *core.Record {
	row := pairingOf(app, browserID)
	if row == nil || row.GetBool("used") || row.GetString("participant") != "" {
		return nil
	}
	return row
}

func pairingOf(app core.App, browserID string) *core.Record {
	if browserID == "" {
		return nil
	}
	row, err := app.FindFirstRecordByFilter(pairingCollection, "browser_hash = {:h}", dbx.Params{"h": api.Hash(browserID)})
	if err != nil {
		return nil
	}
	return row
}

func pairingStatus(e *core.RequestEvent) error {
	e.Response.Header().Set("Cache-Control", "no-store")
	row := pairingOf(e.App, cookieValue(e.Request, PairCookieName))
	switch {
	case row == nil || row.GetBool("used"):
		return e.JSON(http.StatusOK, PairingState{Status: PairingExpired})
	case row.GetString("participant") == "" && !row.GetDateTime("expires").Time().After(now()):
		return e.JSON(http.StatusOK, PairingState{Status: PairingExpired})
	case row.GetString("participant") == "":
		return e.JSON(http.StatusOK, PairingState{Status: PairingWaiting})
	}
	identity, err := consumePairing(e.App, row)
	if errors.Is(err, ErrIdentityEnded) {
		clearCookie(e, PairCookieName, pairCookiePath, http.SameSiteStrictMode)
		return e.JSON(http.StatusOK, PairingState{Status: PairingExpired})
	}
	if err != nil {
		return e.InternalServerError("", err)
	}
	if err := startSession(e, e.App, identity); err != nil {
		return e.InternalServerError("", err)
	}
	clearCookie(e, PairCookieName, pairCookiePath, http.SameSiteStrictMode)
	return e.JSON(http.StatusOK, PairingState{Status: PairingSignedIn, Name: identity.Participant.GetString("display_name")})
}

var errPairingTaken = errors.New("pairing already used")

func consumePairing(app core.App, row *core.Record) (Identity, error) {
	err := app.RunInTransaction(func(tx core.App) error {
		fresh, err := tx.FindRecordById(pairingCollection, row.Id)
		if err != nil {
			return err
		}
		if fresh.GetBool("used") {
			return errPairingTaken
		}
		fresh.Set("used", true)
		return tx.Save(fresh)
	})
	if errors.Is(err, errPairingTaken) {
		return Identity{}, ErrIdentityEnded
	}
	if err != nil {
		return Identity{}, err
	}
	return identityOf(app, row.GetString("participant"), row.GetString("device"))
}

func Bind(app core.App, pairCode, participantID, deviceID string) (bool, error) {
	if pairCode == "" {
		return false, nil
	}
	row, err := app.FindFirstRecordByFilter(pairingCollection, "code_hash = {:h}", dbx.Params{"h": api.Hash(pairCode)})
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if row.GetBool("used") || row.GetString("participant") != "" || !row.GetDateTime("expires").Time().After(now()) {
		return false, nil
	}
	row.Set("participant", participantID)
	row.Set("device", deviceID)
	row.Set("bound_at", now())
	return true, app.Save(row)
}

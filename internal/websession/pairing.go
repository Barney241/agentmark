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
	PairingPath         = "/api/am/web/pairing"
	PairingRedeemWindow = 5 * time.Minute
	pairingCollection   = "web_pairings"
	pairCodeCollection  = "web_pair_codes"
	PairingWaiting      = "waiting"
	PairingSignedIn     = "signed_in"
	PairingExpired      = "expired"
	ErrBadOrigin        = "bad_origin"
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
	pairing, browserID, err := openPairing(e.App, cookieValue(e.Request, PairCookieName))
	if err != nil {
		return e.InternalServerError("", err)
	}
	code, expires, err := addPairCode(e.App, pairing, browserLabel(e.Request.UserAgent()))
	if err != nil {
		return e.InternalServerError("", err)
	}
	if browserID != "" {
		setCookie(e, PairCookieName, browserID, pairCookiePath, pairCookieLifetime, http.SameSiteStrictMode)
	}
	return e.JSON(http.StatusOK, PairingCode{PairCode: code, Expires: expires})
}

func openPairing(app core.App, browserID string) (*core.Record, string, error) {
	if row := pairingOf(app, browserID); row != nil && !row.GetBool("used") && row.GetString("participant") == "" {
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

func addPairCode(app core.App, pairing *core.Record, browser string) (string, time.Time, error) {
	code := newPairCode()
	expires := expiresIn(PairingTTL)
	err := app.RunInTransaction(func(tx core.App) error {
		pairing.Set("expires", expires)
		if err := tx.Save(pairing); err != nil {
			return err
		}
		collection, err := tx.FindCollectionByNameOrId(pairCodeCollection)
		if err != nil {
			return err
		}
		row := core.NewRecord(collection)
		row.Set("pairing", pairing.Id)
		row.Set("code_hash", api.Hash(code))
		row.Set("expires", expires)
		row.Set("browser", browser)
		return tx.Save(row)
	})
	return code, expires, err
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
	case row == nil:
		return e.JSON(http.StatusOK, PairingState{Status: PairingExpired})
	case row.GetBool("used"):
		return alreadySignedIn(e, row)
	case row.GetString("participant") == "" && !row.GetDateTime("expires").Time().After(now()):
		return e.JSON(http.StatusOK, PairingState{Status: PairingExpired})
	case row.GetString("participant") == "":
		return e.JSON(http.StatusOK, PairingState{Status: PairingWaiting})
	case !row.GetDateTime("bound_at").Time().Add(PairingRedeemWindow).After(now()):
		return e.JSON(http.StatusOK, PairingState{Status: PairingExpired})
	}
	identity, err := consumePairing(e.App, row)
	if errors.Is(err, ErrIdentityEnded) {
		return e.JSON(http.StatusOK, PairingState{Status: PairingExpired})
	}
	if err != nil {
		return e.InternalServerError("", err)
	}
	if err := startSession(e, e.App, identity); err != nil {
		return e.InternalServerError("", err)
	}
	return e.JSON(http.StatusOK, PairingState{Status: PairingSignedIn, Name: identity.Participant.GetString("display_name")})
}

func alreadySignedIn(e *core.RequestEvent, row *core.Record) error {
	holder, err := Current(e.App, e.Request)
	if err != nil || holder.Participant.Id != row.GetString("participant") {
		return e.JSON(http.StatusOK, PairingState{Status: PairingExpired})
	}
	return e.JSON(http.StatusOK, PairingState{Status: PairingSignedIn, Name: holder.Participant.GetString("display_name")})
}

func consumePairing(app core.App, row *core.Record) (Identity, error) {
	result, err := app.DB().NewQuery("UPDATE web_pairings SET used = TRUE WHERE id = {:id} AND used = FALSE").
		Bind(dbx.Params{"id": row.Id}).Execute()
	if err != nil {
		return Identity{}, err
	}
	if changed, err := result.RowsAffected(); err != nil || changed != 1 {
		return Identity{}, ErrIdentityEnded
	}
	return identityOf(app, row.GetString("participant"), row.GetString("device"))
}

func Bind(app core.App, pairCode, participantID, deviceID string) (*api.PairedBrowser, error) {
	if pairCode == "" {
		return nil, nil
	}
	code, err := app.FindFirstRecordByFilter(pairCodeCollection, "code_hash = {:h}", dbx.Params{"h": api.Hash(pairCode)})
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !code.GetDateTime("expires").Time().After(now()) {
		return nil, nil
	}
	result, err := app.DB().NewQuery(`UPDATE web_pairings SET participant = {:p}, device = {:d}, bound_at = {:at}
		WHERE id = {:id} AND used = FALSE AND COALESCE(participant, '') = ''`).
		Bind(dbx.Params{"p": participantID, "d": deviceID, "at": dbTime(now()), "id": code.GetString("pairing")}).Execute()
	if err != nil {
		return nil, err
	}
	if changed, err := result.RowsAffected(); err != nil || changed != 1 {
		return nil, err
	}
	return &api.PairedBrowser{OpenedAt: code.GetDateTime("created").Time(), Browser: code.GetString("browser")}, nil
}

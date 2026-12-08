package migrations

import (
	"slices"

	"github.com/pocketbase/pocketbase/core"
	m "github.com/pocketbase/pocketbase/migrations"
)

const (
	authFailuresCollectionName = "auth_failures"
	signinFailureKind          = "signin"
)

func init() {
	m.Register(addWebSessions, removeWebSessions)
}

func webSessionSchema() []collectionSpec {
	participantAndDevice := []relation{
		{field: "participant", target: "participants", cascade: true},
		{field: "device", target: "devices", cascade: true},
	}
	return []collectionSpec{
		{
			name:      "web_signins",
			fields:    append(timestamps(), required("code_hash"), date("expires"), boolean("used")),
			relations: participantAndDevice,
			indexes:   []index{{name: "idx_web_signins_code_hash", unique: true, columns: "code_hash"}},
		},
		{
			name:      "web_pairings",
			fields:    append(timestamps(), required("browser_hash"), date("expires"), date("bound_at"), boolean("used")),
			relations: participantAndDevice,
			indexes:   []index{{name: "idx_web_pairings_browser_hash", unique: true, columns: "browser_hash"}},
		},
		{
			name:      "web_pair_codes",
			fields:    append(timestamps(), required("code_hash"), date("expires"), text("browser")),
			relations: []relation{{field: "pairing", target: "web_pairings", cascade: true}},
			indexes:   []index{{name: "idx_web_pair_codes_code_hash", unique: true, columns: "code_hash"}},
		},
		{
			name:      "web_sessions",
			fields:    append(timestamps(), required("token_hash"), text("ip_hash"), text("ua"), date("expires"), boolean("revoked")),
			relations: participantAndDevice,
			indexes:   []index{{name: "idx_web_sessions_token_hash", unique: true, columns: "token_hash"}},
		},
	}
}

func addWebSessions(app core.App) error {
	if err := setSigninFailureKind(app, true); err != nil {
		return err
	}
	return createFromSpecs(app, webSessionSchema())
}

func removeWebSessions(app core.App) error {
	if err := dropFromSpecs(app, webSessionSchema()); err != nil {
		return err
	}
	return setSigninFailureKind(app, false)
}

func setSigninFailureKind(app core.App, present bool) error {
	collection, err := app.FindCollectionByNameOrId(authFailuresCollectionName)
	if err != nil {
		return err
	}
	kind, ok := collection.Fields.GetByName("kind").(*core.SelectField)
	if !ok {
		return nil
	}
	kind.Values = slices.DeleteFunc(kind.Values, func(value string) bool { return value == signinFailureKind })
	if present {
		kind.Values = append(kind.Values, signinFailureKind)
	}
	return app.Save(collection)
}

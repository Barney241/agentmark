package apis_test

import (
	"net/http"
	"testing"

	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tests"
	"github.com/pocketbase/pocketbase/tools/types"
)

const (
	trashTestUserToken  = "eyJhbGciOiJIUzI1NiJ9.eyJpZCI6IjRxMXhsY2xtZmxva3UzMyIsInR5cGUiOiJhdXRoIiwiY29sbGVjdGlvbklkIjoiX3BiX3VzZXJzX2F1dGhfIiwiZXhwIjoyNTI0NjA0NDYxLCJyZWZyZXNoYWJsZSI6dHJ1ZX0.ZT3F0Z3iM-xbGgSG3LEKiEzHrPHr8t8IuHLZGGNuxLo"
	trashTestUserId     = "4q1xlclmfloku33"
	trashTestCollection = "tickets"
)

func setupTrashTickets(t testing.TB, app *tests.TestApp) {
	ownerRule := "owner = @request.auth.id"

	tickets := core.NewBaseCollection(trashTestCollection)
	tickets.ListRule = types.Pointer(ownerRule)
	tickets.ViewRule = types.Pointer(ownerRule)
	tickets.UpdateRule = types.Pointer(ownerRule)
	tickets.DeleteRule = types.Pointer(ownerRule)
	tickets.Fields.Add(
		&core.TextField{Name: "title"},
		&core.RelationField{Name: "owner", CollectionId: "_pb_users_auth_", MaxSelect: 1},
		&core.DateField{Name: core.FieldNameTrashed},
	)
	if err := app.Save(tickets); err != nil {
		t.Fatal(err)
	}

	for _, id := range []string{"ticketactive001", "ticketactive002", "tickettrashed01"} {
		record := core.NewRecord(tickets)
		record.Id = id
		record.Set("title", id)
		record.Set("owner", trashTestUserId)
		if id == "tickettrashed01" {
			record.Set(core.FieldNameTrashed, types.NowDateTime())
		}
		if err := app.Save(record); err != nil {
			t.Fatal(err)
		}
	}

	app.Settings().Trash.Collections = []string{trashTestCollection}
}

func TestRecordTrash(t *testing.T) {
	t.Parallel()

	scenarios := []tests.ApiScenario{
		{
			Name:           "deleting a record of a trash enabled collection moves it to the trash",
			Method:         http.MethodDelete,
			URL:            "/api/collections/tickets/records/ticketactive001",
			Headers:        map[string]string{"Authorization": trashTestUserToken},
			BeforeTestFunc: func(t testing.TB, app *tests.TestApp, e *core.ServeEvent) { setupTrashTickets(t, app) },
			ExpectedStatus: 204,
			AfterTestFunc: func(t testing.TB, app *tests.TestApp, res *http.Response) {
				record, err := app.FindRecordById(trashTestCollection, "ticketactive001")
				if err != nil {
					t.Fatalf("expected the record to be kept, got %v", err)
				}
				if !core.IsTrashed(record) {
					t.Fatal("expected the record to be marked as trashed")
				}
			},
		},
		{
			Name:           "trashed records are not listed",
			Method:         http.MethodGet,
			URL:            "/api/collections/tickets/records",
			Headers:        map[string]string{"Authorization": trashTestUserToken},
			BeforeTestFunc: func(t testing.TB, app *tests.TestApp, e *core.ServeEvent) { setupTrashTickets(t, app) },
			ExpectedStatus: 200,
			ExpectedContent: []string{
				`"id":"ticketactive001"`,
				`"id":"ticketactive002"`,
			},
			NotExpectedContent: []string{
				`"id":"tickettrashed01"`,
			},
		},
	}

	for _, scenario := range scenarios {
		scenario.Test(t)
	}
}

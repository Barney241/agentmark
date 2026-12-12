package agentmarkhidden_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tests"
	"github.com/pocketbase/pocketbase/tools/types"
)

const (
	superuserToken = "eyJhbGciOiJIUzI1NiJ9.eyJpZCI6InN5d2JoZWNuaDQ2cmhtMCIsInR5cGUiOiJhdXRoIiwiY29sbGVjdGlvbklkIjoicGJjXzMxNDI2MzU4MjMiLCJleHAiOjI1MjQ2MDQ0NjEsInJlZnJlc2hhYmxlIjp0cnVlfQ.UXgO3j-0BumcugrFjbd7j0M4MQvbrLggLlcu_YNGjoY"
	ownerToken     = "eyJhbGciOiJIUzI1NiJ9.eyJpZCI6IjRxMXhsY2xtZmxva3UzMyIsInR5cGUiOiJhdXRoIiwiY29sbGVjdGlvbklkIjoiX3BiX3VzZXJzX2F1dGhfIiwiZXhwIjoyNTI0NjA0NDYxLCJyZWZyZXNoYWJsZSI6dHJ1ZX0.ZT3F0Z3iM-xbGgSG3LEKiEzHrPHr8t8IuHLZGGNuxLo"
	strangerToken  = "eyJhbGciOiJIUzI1NiJ9.eyJpZCI6Im9hcDY0MGNvdDR5cnUycyIsInR5cGUiOiJhdXRoIiwiY29sbGVjdGlvbklkIjoiX3BiX3VzZXJzX2F1dGhfIiwiZXhwIjoyNTI0NjA0NDYxLCJyZWZyZXNoYWJsZSI6dHJ1ZX0.GfJo6EHIobgas_AXt-M-tj5IoQendPnrkMSe9ExuSEY"
	ownerId        = "4q1xlclmfloku33"
	usersId        = "_pb_users_auth_"
)

type desk struct {
	name        string
	updateRule  *string
	deleteRule  *string
	trashByName bool
	trashById   bool
	records     []deskRecord
}

type deskRecord struct {
	id      string
	title   string
	trashed time.Duration
}

var ownerRule = types.Pointer("owner = @request.auth.id")

func ticketsDesk() desk {
	return desk{
		name:        "hd_tickets",
		updateRule:  ownerRule,
		deleteRule:  ownerRule,
		trashByName: true,
		records: []deskRecord{
			{id: "hdactiveticket1", title: "printer on fire"},
			{id: "hdactiveticket2", title: "vpn drops"},
			{id: "hdtrashticket01", title: "duplicate of vpn drops", trashed: 2 * time.Hour},
		},
	}
}

func (d desk) install(t testing.TB, app *tests.TestApp) *core.Collection {
	collection := core.NewBaseCollection(d.name)
	collection.ListRule = ownerRule
	collection.ViewRule = ownerRule
	collection.UpdateRule = d.updateRule
	collection.DeleteRule = d.deleteRule
	collection.Fields.Add(
		&core.TextField{Name: "title"},
		&core.RelationField{Name: "owner", CollectionId: usersId, MaxSelect: 1},
		&core.DateField{Name: core.FieldNameTrashed},
	)
	if err := app.Save(collection); err != nil {
		t.Fatal(err)
	}

	for _, item := range d.records {
		record := core.NewRecord(collection)
		record.Id = item.id
		record.Set("title", item.title)
		record.Set("owner", ownerId)
		if item.trashed > 0 {
			trashedAt, err := types.ParseDateTime(time.Now().Add(-item.trashed))
			if err != nil {
				t.Fatal(err)
			}
			record.Set(core.FieldNameTrashed, trashedAt)
		}
		if err := app.Save(record); err != nil {
			t.Fatal(err)
		}
	}

	switch {
	case d.trashById:
		app.Settings().Trash.Collections = append(app.Settings().Trash.Collections, collection.Id)
	case d.trashByName:
		app.Settings().Trash.Collections = append(app.Settings().Trash.Collections, collection.Name)
	}
	app.Settings().Batch.Enabled = true
	app.Settings().Batch.MaxRequests = 10

	return collection
}

func installing(desks ...desk) func(testing.TB, *tests.TestApp, *core.ServeEvent) {
	return func(t testing.TB, app *tests.TestApp, e *core.ServeEvent) {
		for _, d := range desks {
			d.install(t, app)
		}
	}
}

func auth(token string) map[string]string {
	return map[string]string{"Authorization": token}
}

func requireTrashed(collection, id string) func(testing.TB, *tests.TestApp, *http.Response) {
	return func(t testing.TB, app *tests.TestApp, res *http.Response) {
		record, err := app.FindRecordById(collection, id)
		if err != nil {
			t.Fatalf("expected %s to still exist: %v", id, err)
		}
		if !core.IsTrashed(record) {
			t.Fatalf("expected %s to be in the trash", id)
		}
	}
}

func requireActive(collection, id string) func(testing.TB, *tests.TestApp, *http.Response) {
	return func(t testing.TB, app *tests.TestApp, res *http.Response) {
		record, err := app.FindRecordById(collection, id)
		if err != nil {
			t.Fatalf("expected %s to exist: %v", id, err)
		}
		if core.IsTrashed(record) {
			t.Fatalf("expected %s to be active", id)
		}
	}
}

func requireGone(collection, id string) func(testing.TB, *tests.TestApp, *http.Response) {
	return func(t testing.TB, app *tests.TestApp, res *http.Response) {
		if _, err := app.FindRecordById(collection, id); err == nil {
			t.Fatalf("expected %s to be removed permanently", id)
		}
	}
}

func TestHiddenDeleteMovesToTrash(t *testing.T) {
	scenario := tests.ApiScenario{
		Method:         http.MethodDelete,
		URL:            "/api/collections/hd_tickets/records/hdactiveticket1",
		Headers:        auth(ownerToken),
		BeforeTestFunc: installing(ticketsDesk()),
		ExpectedStatus: 204,
		AfterTestFunc:  requireTrashed("hd_tickets", "hdactiveticket1"),
	}
	scenario.Test(t)
}

func TestHiddenDeleteMovesToTrashWhenListedById(t *testing.T) {
	d := ticketsDesk()
	d.trashByName = false
	d.trashById = true
	scenario := tests.ApiScenario{
		Method:         http.MethodDelete,
		URL:            "/api/collections/hd_tickets/records/hdactiveticket2",
		Headers:        auth(ownerToken),
		BeforeTestFunc: installing(d),
		ExpectedStatus: 204,
		AfterTestFunc:  requireTrashed("hd_tickets", "hdactiveticket2"),
	}
	scenario.Test(t)
}

func TestHiddenBatchDeleteMovesToTrash(t *testing.T) {
	scenario := tests.ApiScenario{
		Method:  http.MethodPost,
		URL:     "/api/batch",
		Headers: auth(ownerToken),
		Body: strings.NewReader(`{"requests":[
			{"method":"DELETE","url":"/api/collections/hd_tickets/records/hdactiveticket1"},
			{"method":"DELETE","url":"/api/collections/hd_tickets/records/hdactiveticket2"}
		]}`),
		BeforeTestFunc:  installing(ticketsDesk()),
		ExpectedStatus:  200,
		ExpectedContent: []string{`{"body":null,"status":204},{"body":null,"status":204}`},
		AfterTestFunc: func(t testing.TB, app *tests.TestApp, res *http.Response) {
			requireTrashed("hd_tickets", "hdactiveticket1")(t, app, res)
			requireTrashed("hd_tickets", "hdactiveticket2")(t, app, res)
		},
	}
	scenario.Test(t)
}

func pagedDesk() desk {
	d := ticketsDesk()
	d.records = nil
	for i := 1; i <= 25; i++ {
		item := deskRecord{id: fmt.Sprintf("hdpagedticket%02d", i), title: fmt.Sprintf("ticket %02d", i)}
		if i%5 == 3 {
			item.trashed = time.Duration(i) * time.Hour
		}
		d.records = append(d.records, item)
	}
	return d
}

func TestHiddenListTotalsSkipTrashed(t *testing.T) {
	expected := []string{`"page":2`, `"perPage":10`, `"totalItems":20`, `"totalPages":2`}
	for _, i := range []int{14, 15, 16, 17, 19, 20, 21, 22, 24, 25} {
		expected = append(expected, fmt.Sprintf(`"id":"hdpagedticket%02d"`, i))
	}
	var unexpected []string
	for _, i := range []int{3, 8, 11, 12, 13, 18, 23} {
		unexpected = append(unexpected, fmt.Sprintf(`"id":"hdpagedticket%02d"`, i))
	}
	scenario := tests.ApiScenario{
		Method:             http.MethodGet,
		URL:                "/api/collections/hd_tickets/records?page=2&perPage=10&sort=title",
		Headers:            auth(ownerToken),
		BeforeTestFunc:     installing(pagedDesk()),
		ExpectedStatus:     200,
		ExpectedContent:    expected,
		NotExpectedContent: unexpected,
	}
	scenario.Test(t)
}

func TestHiddenListFilterCannotRevealTrashed(t *testing.T) {
	scenario := tests.ApiScenario{
		Method:             http.MethodGet,
		URL:                "/api/collections/hd_tickets/records?filter=" + strings.ReplaceAll(`trashed!=""`, `"`, "%22"),
		Headers:            auth(ownerToken),
		BeforeTestFunc:     installing(ticketsDesk()),
		ExpectedStatus:     200,
		ExpectedContent:    []string{`"totalItems":0`, `"items":[]`},
		NotExpectedContent: []string{`"id":"hdtrashticket01"`},
	}
	scenario.Test(t)
}

func TestHiddenListTrashModesForSuperusers(t *testing.T) {
	scenarios := []tests.ApiScenario{
		{
			Name:               "default",
			Method:             http.MethodGet,
			URL:                "/api/collections/hd_tickets/records",
			Headers:            auth(superuserToken),
			BeforeTestFunc:     installing(ticketsDesk()),
			ExpectedStatus:     200,
			ExpectedContent:    []string{`"totalItems":2`, `"id":"hdactiveticket1"`, `"id":"hdactiveticket2"`},
			NotExpectedContent: []string{`"id":"hdtrashticket01"`},
		},
		{
			Name:            "include",
			Method:          http.MethodGet,
			URL:             "/api/collections/hd_tickets/records?trashed=include",
			Headers:         auth(superuserToken),
			BeforeTestFunc:  installing(ticketsDesk()),
			ExpectedStatus:  200,
			ExpectedContent: []string{`"totalItems":3`, `"id":"hdactiveticket1"`, `"id":"hdactiveticket2"`, `"id":"hdtrashticket01"`},
		},
		{
			Name:               "only",
			Method:             http.MethodGet,
			URL:                "/api/collections/hd_tickets/records?trashed=only",
			Headers:            auth(superuserToken),
			BeforeTestFunc:     installing(ticketsDesk()),
			ExpectedStatus:     200,
			ExpectedContent:    []string{`"totalItems":1`, `"id":"hdtrashticket01"`},
			NotExpectedContent: []string{`"id":"hdactiveticket1"`, `"id":"hdactiveticket2"`},
		},
	}
	for _, scenario := range scenarios {
		scenario.Test(t)
	}
}

func TestHiddenListTrashModesForbiddenForUsers(t *testing.T) {
	for _, mode := range []string{"include", "only"} {
		scenario := tests.ApiScenario{
			Name:               mode,
			Method:             http.MethodGet,
			URL:                "/api/collections/hd_tickets/records?trashed=" + mode,
			Headers:            auth(ownerToken),
			BeforeTestFunc:     installing(ticketsDesk()),
			ExpectedStatus:     403,
			NotExpectedContent: []string{`"id":"hdtrashticket01"`},
		}
		scenario.Test(t)
	}
}

func TestHiddenListRejectsUnknownTrashMode(t *testing.T) {
	scenario := tests.ApiScenario{
		Method:          http.MethodGet,
		URL:             "/api/collections/hd_tickets/records?trashed=all",
		Headers:         auth(superuserToken),
		BeforeTestFunc:  installing(ticketsDesk()),
		ExpectedStatus:  400,
		ExpectedContent: []string{`"status":400`},
	}
	scenario.Test(t)
}

func TestHiddenViewHidesTrashedFromUsers(t *testing.T) {
	scenarios := []tests.ApiScenario{
		{
			Name:            "trashed",
			Method:          http.MethodGet,
			URL:             "/api/collections/hd_tickets/records/hdtrashticket01",
			Headers:         auth(ownerToken),
			BeforeTestFunc:  installing(ticketsDesk()),
			ExpectedStatus:  404,
			ExpectedContent: []string{`"status":404`},
		},
		{
			Name:            "active",
			Method:          http.MethodGet,
			URL:             "/api/collections/hd_tickets/records/hdactiveticket1",
			Headers:         auth(ownerToken),
			BeforeTestFunc:  installing(ticketsDesk()),
			ExpectedStatus:  200,
			ExpectedContent: []string{`"id":"hdactiveticket1"`},
		},
	}
	for _, scenario := range scenarios {
		scenario.Test(t)
	}
}

func TestHiddenViewTrashedAsSuperuser(t *testing.T) {
	scenario := tests.ApiScenario{
		Method:          http.MethodGet,
		URL:             "/api/collections/hd_tickets/records/hdtrashticket01",
		Headers:         auth(superuserToken),
		BeforeTestFunc:  installing(ticketsDesk()),
		ExpectedStatus:  200,
		ExpectedContent: []string{`"id":"hdtrashticket01"`},
	}
	scenario.Test(t)
}

func TestHiddenRestoreByOwner(t *testing.T) {
	scenario := tests.ApiScenario{
		Method:          http.MethodPost,
		URL:             "/api/collections/hd_tickets/records/hdtrashticket01/restore",
		Headers:         auth(ownerToken),
		BeforeTestFunc:  installing(ticketsDesk()),
		ExpectedStatus:  200,
		ExpectedContent: []string{`"id":"hdtrashticket01"`, `"trashed":""`},
		AfterTestFunc:   requireActive("hd_tickets", "hdtrashticket01"),
	}
	scenario.Test(t)
}

func TestHiddenRestoreFollowsDeleteRule(t *testing.T) {
	updateOnly := ticketsDesk()
	updateOnly.deleteRule = nil
	deleteOnly := ticketsDesk()
	deleteOnly.updateRule = nil
	scenarios := []tests.ApiScenario{
		{
			Name:            "update rule alone is not enough",
			Method:          http.MethodPost,
			URL:             "/api/collections/hd_tickets/records/hdtrashticket01/restore",
			Headers:         auth(ownerToken),
			BeforeTestFunc:  installing(updateOnly),
			ExpectedStatus:  403,
			ExpectedContent: []string{`"status":403`},
			AfterTestFunc:   requireTrashed("hd_tickets", "hdtrashticket01"),
		},
		{
			Name:            "delete rule is enough",
			Method:          http.MethodPost,
			URL:             "/api/collections/hd_tickets/records/hdtrashticket01/restore",
			Headers:         auth(ownerToken),
			BeforeTestFunc:  installing(deleteOnly),
			ExpectedStatus:  200,
			ExpectedContent: []string{`"id":"hdtrashticket01"`, `"trashed":""`},
			AfterTestFunc:   requireActive("hd_tickets", "hdtrashticket01"),
		},
	}
	for _, scenario := range scenarios {
		scenario.Test(t)
	}
}

func TestHiddenRestoreOtherUsersRecord(t *testing.T) {
	scenario := tests.ApiScenario{
		Method:          http.MethodPost,
		URL:             "/api/collections/hd_tickets/records/hdtrashticket01/restore",
		Headers:         auth(strangerToken),
		BeforeTestFunc:  installing(ticketsDesk()),
		ExpectedStatus:  404,
		ExpectedContent: []string{`"status":404`},
		AfterTestFunc:   requireTrashed("hd_tickets", "hdtrashticket01"),
	}
	scenario.Test(t)
}

func TestHiddenRestoreActiveRecord(t *testing.T) {
	scenario := tests.ApiScenario{
		Method:          http.MethodPost,
		URL:             "/api/collections/hd_tickets/records/hdactiveticket1/restore",
		Headers:         auth(ownerToken),
		BeforeTestFunc:  installing(ticketsDesk()),
		ExpectedStatus:  400,
		ExpectedContent: []string{`"status":400`},
	}
	scenario.Test(t)
}

func TestHiddenRestoreWithoutTrash(t *testing.T) {
	d := ticketsDesk()
	d.trashByName = false
	scenario := tests.ApiScenario{
		Method:          http.MethodPost,
		URL:             "/api/collections/hd_tickets/records/hdtrashticket01/restore",
		Headers:         auth(superuserToken),
		BeforeTestFunc:  installing(d),
		ExpectedStatus:  400,
		ExpectedContent: []string{`"status":400`},
	}
	scenario.Test(t)
}

func TestHiddenSuperuserDeleteOfTrashedPurges(t *testing.T) {
	scenario := tests.ApiScenario{
		Method:         http.MethodDelete,
		URL:            "/api/collections/hd_tickets/records/hdtrashticket01",
		Headers:        auth(superuserToken),
		BeforeTestFunc: installing(ticketsDesk()),
		ExpectedStatus: 204,
		AfterTestFunc:  requireGone("hd_tickets", "hdtrashticket01"),
	}
	scenario.Test(t)
}

func TestHiddenUserDeleteOfTrashedIsNotFound(t *testing.T) {
	scenario := tests.ApiScenario{
		Method:          http.MethodDelete,
		URL:             "/api/collections/hd_tickets/records/hdtrashticket01",
		Headers:         auth(ownerToken),
		BeforeTestFunc:  installing(ticketsDesk()),
		ExpectedStatus:  404,
		ExpectedContent: []string{`"status":404`},
		AfterTestFunc:   requireTrashed("hd_tickets", "hdtrashticket01"),
	}
	scenario.Test(t)
}

func TestHiddenPurgeJobHonoursRetention(t *testing.T) {
	for _, tc := range []struct {
		retention int
		kept      []string
		gone      []string
	}{
		{retention: 0, kept: []string{"hdtrashticket40", "hdtrashticket20"}},
		{retention: 30, kept: []string{"hdtrashticket20"}, gone: []string{"hdtrashticket40"}},
	} {
		t.Run(fmt.Sprint(tc.retention), func(t *testing.T) {
			app, err := tests.NewTestApp()
			if err != nil {
				t.Fatal(err)
			}
			defer app.Cleanup()

			d := ticketsDesk()
			d.records = []deskRecord{
				{id: "hdtrashticket40", title: "old", trashed: 40 * 24 * time.Hour},
				{id: "hdtrashticket20", title: "recent", trashed: 20 * 24 * time.Hour},
			}
			d.install(t, app)
			app.Settings().Trash.RetentionDays = tc.retention

			if err := app.PurgeExpiredTrash(); err != nil {
				t.Fatal(err)
			}
			for _, id := range tc.kept {
				requireTrashed("hd_tickets", id)(t, app, nil)
			}
			for _, id := range tc.gone {
				requireGone("hd_tickets", id)(t, app, nil)
			}
		})
	}
}

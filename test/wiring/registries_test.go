package wiring

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/pocketbase/pocketbase/core"

	"github.com/Barney241/agentmark/internal/apptest"
	"github.com/Barney241/agentmark/internal/model"
	"github.com/Barney241/agentmark/internal/registry/clicmd"
	"github.com/Barney241/agentmark/internal/registry/flagprov"
	"github.com/Barney241/agentmark/internal/registry/jobs"
	"github.com/Barney241/agentmark/internal/registry/packcmd"
	"github.com/Barney241/agentmark/internal/registry/routes"
)

func TestFakeRoutesAreMountedPerAudience(t *testing.T) {
	ok := func(e *core.RequestEvent) error { return e.String(http.StatusOK, "fake") }
	routes.Register(routes.Route{Audience: routes.Public, Method: http.MethodGet, Path: "/api/am/test/public", Handle: ok})
	routes.Register(routes.Route{Audience: routes.Participant, Method: http.MethodGet, Path: "/api/am/test/participant", Handle: ok})
	routes.Register(routes.Route{Audience: routes.Admin, Method: http.MethodGet, Path: "/api/am/test/admin", Handle: ok})
	t.Cleanup(func() {
		routes.Unregister(http.MethodGet, "/api/am/test/public")
		routes.Unregister(http.MethodGet, "/api/am/test/participant")
		routes.Unregister(http.MethodGet, "/api/am/test/admin")
		routes.ClearGuard(routes.Participant)
		routes.ClearGuard(routes.Admin)
	})

	app := apptest.New(t, apptest.Config(t, nil))
	if rec := app.Do(http.MethodGet, "/api/am/test/public", "", nil); rec.Code != http.StatusOK {
		t.Fatalf("public: %d", rec.Code)
	}
	routes.ClearGuard(routes.Admin)
	if rec := app.Do(http.MethodGet, "/api/am/test/admin", "", nil); rec.Code != http.StatusNotImplemented {
		t.Fatalf("admin without guard: %d", rec.Code)
	}

	routes.Guard(routes.Participant, func(e *core.RequestEvent) error {
		if e.Request.Header.Get("Authorization") != "Bearer amd_ok" {
			return e.JSON(http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		}
		return nil
	})
	app = apptest.New(t, apptest.Config(t, nil))
	if rec := app.Do(http.MethodGet, "/api/am/test/participant", "", nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("participant without token: %d", rec.Code)
	}
	if rec := app.Do(http.MethodGet, "/api/am/test/participant", "", map[string]string{"Authorization": "Bearer amd_ok"}); rec.Code != http.StatusOK {
		t.Fatalf("participant with token: %d", rec.Code)
	}
}

func TestDeviceTokenLimiterKeysByToken(t *testing.T) {
	routes.Register(routes.Route{Audience: routes.Participant, Method: http.MethodGet, Path: "/api/am/test/limited", Handle: func(e *core.RequestEvent) error {
		return e.NoContent(http.StatusNoContent)
	}})
	routes.Guard(routes.Participant, func(*core.RequestEvent) error { return nil })
	t.Cleanup(func() {
		routes.Unregister(http.MethodGet, "/api/am/test/limited")
		routes.ClearGuard(routes.Participant)
	})
	app := apptest.New(t, apptest.Config(t, nil))
	call := func(token string) int {
		return app.Do(http.MethodGet, "/api/am/test/limited", "", map[string]string{"Authorization": "Bearer " + token}).Code
	}
	for i := 0; i < 120; i++ {
		if code := call("amd_a"); code != http.StatusNoContent {
			t.Fatalf("request %d: %d", i+1, code)
		}
	}
	if code := call("amd_a"); code != http.StatusTooManyRequests {
		t.Fatalf("121st request from one token: %d", code)
	}
	if code := call("amd_b"); code != http.StatusNoContent {
		t.Fatalf("another token behind the same IP: %d", code)
	}
}

func TestFakeJobHandlerIsDispatched(t *testing.T) {
	var seen string
	previous, registered := jobs.Lookup(model.JobRules)
	jobs.Unregister(model.JobRules)
	jobs.Register(model.JobRules, func(_ context.Context, _ core.App, job *core.Record) error {
		seen = job.GetString("assignment_task")
		return nil
	})
	t.Cleanup(func() {
		jobs.Unregister(model.JobRules)
		if registered {
			jobs.Register(model.JobRules, previous)
		}
	})

	app := apptest.New(t, apptest.Config(t, nil))
	collection, err := app.FindCollectionByNameOrId("jobs")
	if err != nil {
		t.Fatal(err)
	}
	job := core.NewRecord(collection)
	job.Set("kind", string(model.JobRules))
	job.Set("assignment_task", "at1")
	if err := jobs.Dispatch(context.Background(), app, job); err != nil {
		t.Fatal(err)
	}
	if seen != "at1" {
		t.Fatalf("handler saw %q", seen)
	}
	job.Set("kind", string(model.JobJudge))
	if err := jobs.Dispatch(context.Background(), app, job); err == nil {
		t.Fatal("dispatch of an unregistered kind succeeded")
	}
}

func TestFakeCLICommandIsRegistered(t *testing.T) {
	clicmd.Register(clicmd.Command{Name: "fake", Run: func(_ context.Context, env *clicmd.Env, args []string) error {
		_, err := io.WriteString(env.Stdout, strings.Join(args, ","))
		return err
	}})
	t.Cleanup(func() { clicmd.Unregister("fake") })
	cmd, ok := clicmd.Lookup("fake")
	if !ok {
		t.Fatal("fake command not found")
	}
	var out bytes.Buffer
	if err := cmd.Run(context.Background(), &clicmd.Env{Stdout: &out}, []string{"a", "b"}); err != nil || out.String() != "a,b" {
		t.Fatalf("out=%q err=%v", out.String(), err)
	}
}

func TestFakePackCommandIsRegistered(t *testing.T) {
	packcmd.Register(packcmd.Command{Name: "fake", Run: func(context.Context, io.Writer, []string) error { return errors.New("ran") }})
	t.Cleanup(func() { packcmd.Unregister("fake") })
	cmd, ok := packcmd.Lookup("fake")
	if !ok || cmd.Run(context.Background(), io.Discard, nil).Error() != "ran" {
		t.Fatal("fake pack command not wired")
	}
	for _, name := range []string{"validate", "calibrate"} {
		if _, ok := packcmd.Lookup(name); !ok {
			t.Errorf("pack %s stub missing", name)
		}
	}
}

func TestFlagProviderExtrasAndDismissHook(t *testing.T) {
	var dismissed string
	if registered, ok := flagprov.Lookup(model.FlagCanary); ok {
		flagprov.Unregister(model.FlagCanary)
		t.Cleanup(func() { flagprov.Register(registered) })
	}
	flagprov.Register(flagprov.Provider{
		Kind: model.FlagCanary,
		Extras: func(context.Context, core.App, flagprov.Filter) (map[string]any, error) {
			return map[string]any{"canary_hits": []string{"hit-1"}}, nil
		},
		Dismissed: func(_ context.Context, _ core.App, flag *core.Record) error {
			dismissed = flag.Id
			return nil
		},
	})
	routes.Guard(routes.Admin, func(e *core.RequestEvent) error {
		e.Set(routes.ActorKey, "Ops")
		return nil
	})
	t.Cleanup(func() {
		flagprov.Unregister(model.FlagCanary)
		routes.ClearGuard(routes.Admin)
	})

	app := apptest.New(t, apptest.Config(t, nil))
	flags, err := app.FindCollectionByNameOrId("flags")
	if err != nil {
		t.Fatal(err)
	}
	flag := core.NewRecord(flags)
	flag.Set("kind", string(model.FlagCanary))
	flag.Set("status", string(model.FlagConfirmed))
	flag.Set("refs", []string{"a1#3"})
	if err := app.SaveNoValidate(flag); err != nil {
		t.Fatal(err)
	}

	rec := app.Do(http.MethodGet, "/api/am/admin/flags?kind=canary", "", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"hit-1"`) || !strings.Contains(rec.Body.String(), flag.Id) {
		t.Fatalf("list: %d %s", rec.Code, rec.Body.String())
	}
	rec = app.Do(http.MethodPost, "/api/am/admin/flags/"+flag.Id+"/dismiss", `{"reason":"false positive"}`, nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"dismissed"`) {
		t.Fatalf("dismiss: %d %s", rec.Code, rec.Body.String())
	}
	if dismissed != flag.Id {
		t.Fatalf("provider dismiss hook saw %q", dismissed)
	}
	rec = app.Do(http.MethodPost, "/api/am/admin/flags/"+flag.Id+"/dismiss", `{"reason":"second try"}`, nil)
	if rec.Code != http.StatusConflict {
		t.Fatalf("second dismiss: %d %s", rec.Code, rec.Body.String())
	}
	audit, err := app.FindFirstRecordByData("audit_log", "action", "flag.dismiss")
	if err != nil || audit.GetString("actor") != "Ops" {
		t.Fatalf("audit entry: %v %v", audit, err)
	}
}

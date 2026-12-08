package api

import (
	"errors"
	"net/http"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"

	"github.com/Barney241/agentmark/internal/model"
	"github.com/Barney241/agentmark/internal/registry/routes"
	"github.com/Barney241/agentmark/internal/toolchain"
)

const RequirementsPath = "/api/am/requirements"

func init() {
	routes.Register(routes.Route{Audience: routes.Public, Method: http.MethodGet, Path: RequirementsPath, Handle: defaultRequirements})
	routes.Register(routes.Route{Audience: routes.Public, Method: http.MethodGet, Path: RequirementsPath + "/{code}", Handle: sessionRequirementsRoute})
}

type RequirementsResponse struct {
	Requirements []toolchain.Hint `json:"requirements"`
	Agents       []string         `json:"agents"`
	NixOS        NixSetup         `json:"nixos"`
}

type NixSetup struct {
	Shell    string `json:"shell,omitempty"`
	Packages string `json:"packages,omitempty"`
}

func requirementsBody(requirements []toolchain.Requirement) RequirementsResponse {
	hints := toolchain.Hints(requirements)
	packages := toolchain.NixPackages(hints)
	return RequirementsResponse{
		Requirements: hints,
		Agents:       toolchain.AgentNames(),
		NixOS:        NixSetup{Shell: toolchain.NixShellCommand(packages), Packages: toolchain.NixPackageList(packages)},
	}
}

func defaultRequirements(e *core.RequestEvent) error {
	e.Response.Header().Set("Cache-Control", "no-store")
	return e.JSON(http.StatusOK, requirementsBody(toolchain.NotJoined()))
}

func sessionRequirementsRoute(e *core.RequestEvent) error {
	session, err := e.App.FindFirstRecordByFilter("sessions", "code = {:code}", dbx.Params{"code": normalizeCode(e.Request.PathValue("code"))})
	if err != nil {
		return fail(e, http.StatusNotFound, ErrUnknownCode, unknownSessionMessage)
	}
	if sessionEnded(session) {
		return fail(e, http.StatusGone, ErrSessionClosed, "this session is closed")
	}
	requirements, err := SessionRequirements(e.App, session)
	if err != nil {
		return e.InternalServerError("", err)
	}
	e.Response.Header().Set("Cache-Control", "no-store")
	return e.JSON(http.StatusOK, requirementsBody(requirements))
}

func SessionRequirements(app core.App, session *core.Record) ([]toolchain.Requirement, error) {
	tasks, err := assignableTasks(app, session)
	if err != nil {
		return nil, err
	}
	return requirementsOf(tasks), nil
}

func RunRequirements(app core.App, run *core.Record) ([]toolchain.Requirement, error) {
	assignments, err := app.FindRecordsByFilter("assignment_tasks", "run = {:r}", "position", 0, 0, dbx.Params{"r": run.Id})
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(assignments))
	for _, assignment := range assignments {
		ids = append(ids, assignment.GetString("task"))
	}
	tasks, err := app.FindRecordsByIds("tasks", ids)
	if err != nil {
		return nil, err
	}
	return requirementsOf(tasks), nil
}

func assignableTasks(app core.App, session *core.Record) ([]*core.Record, error) {
	selection := SelectionOf(session)
	var union []*core.Record
	seen := map[string]bool{}
	for _, track := range selectableTracks(session) {
		tasks, err := tasksFor(app, selection, track)
		if err != nil {
			return nil, err
		}
		for _, task := range tasks {
			if !seen[task.Id] {
				seen[task.Id] = true
				union = append(union, task)
			}
		}
	}
	return union, nil
}

func selectableTracks(session *core.Record) []*model.Track {
	var tracks []model.Track
	_ = session.UnmarshalJSONField("tracks", &tracks)
	if !session.GetBool("track_choice") || len(tracks) == 0 {
		return []*model.Track{nil}
	}
	choices := make([]*model.Track, 0, len(tracks))
	for i := range tracks {
		choices = append(choices, &tracks[i])
	}
	return choices
}

func tasksFor(app core.App, selection Selection, track *model.Track) ([]*core.Record, error) {
	tasks, err := SelectTasks(app, selection, track)
	var unsatisfiable *SelectionError
	if errors.As(err, &unsatisfiable) {
		return eligibleTasks(app, selection, track)
	}
	return tasks, err
}

func eligibleTasks(app core.App, selection Selection, track *model.Track) ([]*core.Record, error) {
	pool, err := candidatePool(app, selection.TaskPool)
	if err != nil {
		return nil, err
	}
	pool = filterTasks(pool, selection.TagFilter["area"], selection.TagFilter["stack"])
	if track != nil {
		pool = filterTasks(pool, track.Area, track.Stack)
	}
	return pool, nil
}

func requirementsOf(tasks []*core.Record) []toolchain.Requirement {
	declared := make([][]toolchain.Requirement, 0, len(tasks))
	for _, task := range tasks {
		declared = append(declared, taskRequirements(task))
	}
	return toolchain.ForTasks(declared)
}

func taskRequirements(task *core.Record) []toolchain.Requirement {
	var specs []string
	_ = task.UnmarshalJSONField("requires", &specs)
	requirements := make([]toolchain.Requirement, 0, len(specs))
	for _, spec := range specs {
		if requirement, err := toolchain.Parse(spec); err == nil {
			requirements = append(requirements, requirement)
		}
	}
	return requirements
}

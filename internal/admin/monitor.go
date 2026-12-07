package admin

import (
	"net/http"
	"time"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"

	"github.com/Barney241/agentmark/internal/api"
	"github.com/Barney241/agentmark/internal/model"
	"github.com/Barney241/agentmark/internal/registry/routes"
)

const MonitorPath = "/api/am/admin/sessions/{id}/monitor"

func init() {
	routes.Register(routes.Route{Audience: routes.Admin, Method: http.MethodGet, Path: MonitorPath, Handle: monitor})
}

type MonitorFlag struct {
	Kind   string `json:"kind"`
	Status string `json:"status"`
}

type MonitorTask struct {
	AssignmentTaskID string        `json:"assignment_task_id"`
	TaskID           string        `json:"task_id"`
	Status           string        `json:"status"`
	CostUSD          float64       `json:"cost_usd"`
	ActiveAgents     int           `json:"active_agents"`
	Score            *float64      `json:"score,omitempty"`
	InterruptAt      *time.Time    `json:"interrupt_at"`
	Flags            []MonitorFlag `json:"flags"`
}

type MonitorParticipant struct {
	ID          string        `json:"id"`
	DisplayName string        `json:"display_name"`
	Claimed     bool          `json:"claimed"`
	Devices     []DeviceView  `json:"devices"`
	RunStatus   string        `json:"run_status"`
	Deadline    *time.Time    `json:"deadline"`
	Tasks       []MonitorTask `json:"tasks"`
	LastEventAt *time.Time    `json:"last_event_at"`
}

func monitor(e *core.RequestEvent) error {
	session, err := e.App.FindRecordById("sessions", e.Request.PathValue("id"))
	if err != nil {
		return notFound(e)
	}
	participants, err := e.App.FindRecordsByFilter("participants", "session = {:s} && deleted = false", "display_name", 0, 0, dbx.Params{"s": session.Id})
	if err != nil {
		return e.InternalServerError("", err)
	}
	views := make([]MonitorParticipant, 0, len(participants))
	for _, participant := range participants {
		views = append(views, monitorParticipant(e.App, session.Id, participant))
	}
	return e.JSON(http.StatusOK, map[string]any{"participants": views})
}

func monitorParticipant(app core.App, sessionID string, participant *core.Record) MonitorParticipant {
	view := MonitorParticipant{
		ID: participant.Id, DisplayName: participant.GetString("display_name"),
		Claimed: !participant.GetDateTime("claimed_at").IsZero(), Devices: devicesOf(app, participant.Id), Tasks: []MonitorTask{},
	}
	for _, device := range view.Devices {
		view.LastEventAt = latest(view.LastEventAt, device.LastSeen)
	}
	run, err := api.ActiveRun(app, sessionID, participant.Id)
	if err != nil || run == nil {
		return view
	}
	view.RunStatus = run.GetString("status")
	view.Deadline = optionalTime(run, "deadline")
	assignments, err := app.FindRecordsByFilter("assignment_tasks", "run = {:r}", "position", 0, 0, dbx.Params{"r": run.Id})
	if err != nil {
		return view
	}
	for _, assignment := range assignments {
		task := monitorTask(app, assignment)
		view.Tasks = append(view.Tasks, task)
		if metrics, err := app.FindFirstRecordByFilter("live_metrics", "assignment_task = {:a}", dbx.Params{"a": assignment.Id}); err == nil {
			view.LastEventAt = latest(view.LastEventAt, optionalTime(metrics, "last_event_at"))
		}
	}
	return view
}

func monitorTask(app core.App, assignment *core.Record) MonitorTask {
	view := MonitorTask{
		AssignmentTaskID: assignment.Id, Status: assignment.GetString("status"),
		Score: api.TaskScore(app, assignment.Id), InterruptAt: optionalTime(assignment, "interrupt_at"), Flags: []MonitorFlag{},
	}
	if task, err := app.FindRecordById("tasks", assignment.GetString("task")); err == nil {
		view.TaskID = task.GetString("task_id")
	}
	if metrics, err := app.FindFirstRecordByFilter("live_metrics", "assignment_task = {:a}", dbx.Params{"a": assignment.Id}); err == nil {
		view.CostUSD = metrics.GetFloat("cost_usd")
		view.ActiveAgents = metrics.GetInt("active_agents")
	}
	flags, err := app.FindRecordsByFilter("flags", "assignment_task = {:a} && status != {:dismissed}", "created", 0, 0,
		dbx.Params{"a": assignment.Id, "dismissed": string(model.FlagDismissed)})
	if err == nil {
		for _, flag := range flags {
			view.Flags = append(view.Flags, MonitorFlag{Kind: flag.GetString("kind"), Status: flag.GetString("status")})
		}
	}
	return view
}

func latest(current, candidate *time.Time) *time.Time {
	if candidate == nil || (current != nil && !candidate.After(*current)) {
		return current
	}
	return candidate
}

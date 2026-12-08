package websession

import (
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"

	"github.com/Barney241/agentmark/internal/api"
	"github.com/Barney241/agentmark/internal/registry/routes"
	"github.com/Barney241/agentmark/internal/web"
)

const (
	MePagePath     = "/me"
	MeDataPath     = "/api/am/web/me"
	BriefPath      = "/api/am/web/tasks/{assignment_task}/brief"
	ErrNotSignedIn = "not_signed_in"
	ErrNoTask      = "task_not_found"
)

func init() {
	routes.Register(routes.Route{Audience: routes.Public, Method: http.MethodGet, Path: MePagePath, Handle: mePage})
	routes.Register(routes.Route{Audience: routes.Public, Method: http.MethodGet, Path: MeDataPath, Handle: meData})
	routes.Register(routes.Route{Audience: routes.Public, Method: http.MethodGet, Path: BriefPath, Handle: taskBrief})
}

type MeSession struct {
	Code       string `json:"code"`
	Title      string `json:"title"`
	Status     string `json:"status"`
	NTasks     int    `json:"n_tasks"`
	TimeBoxMin int    `json:"time_box_min"`
	BoardURL   string `json:"board_url"`
}

type MeRun struct {
	Status    string    `json:"status"`
	StartedAt time.Time `json:"started_at"`
	Deadline  time.Time `json:"deadline"`
	SettingUp bool      `json:"setting_up"`
	ReportURL string    `json:"report_url,omitempty"`
}

type MeLive struct {
	CostUSD      float64 `json:"cost_usd"`
	ActiveAgents int     `json:"active_agents"`
}

type MeTask struct {
	AssignmentTaskID string   `json:"assignment_task_id"`
	Position         int      `json:"position"`
	TaskID           string   `json:"task_id"`
	Folder           string   `json:"folder"`
	Title            string   `json:"title"`
	Tier             string   `json:"tier"`
	Minutes          int      `json:"minutes"`
	Status           string   `json:"status"`
	Score            *float64 `json:"score,omitempty"`
	ReportURL        string   `json:"report_url,omitempty"`
	Live             *MeLive  `json:"live,omitempty"`
	Updated          bool     `json:"updated"`
}

type MeView struct {
	Name      string    `json:"name"`
	ServerNow time.Time `json:"server_now"`
	Session   MeSession `json:"session"`
	Run       *MeRun    `json:"run"`
	Tasks     []MeTask  `json:"tasks"`
	Submitted int       `json:"submitted"`
}

type BriefView struct {
	Title     string     `json:"title"`
	Brief     string     `json:"brief"`
	Update    string     `json:"update,omitempty"`
	UpdatedAt *time.Time `json:"updated_at,omitempty"`
}

func mePage(e *core.RequestEvent) error {
	e.Response.Header().Set("Cache-Control", "no-store")
	page := web.Page{
		Template:    "me",
		Title:       "My session · agentmark",
		Description: "Your agentmark session: tasks, time left and results.",
		Section:     "me",
		Meta:        map[string]string{"public-url": publicURL(e.App)},
		Scripts:     []string{"/static/js/pages/me.js"},
	}
	if holder, err := Current(e.App, e.Request); err == nil {
		page.Meta["signed-in"] = "true"
		page.Viewer = viewerOf(holder.Identity)
	}
	return web.Render(e, page)
}

func meData(e *core.RequestEvent) error {
	e.Response.Header().Set("Cache-Control", "no-store")
	holder, err := Current(e.App, e.Request)
	if err != nil {
		return fail(e, http.StatusUnauthorized, ErrNotSignedIn, "run `agentmark open` in your terminal to sign in")
	}
	view, err := ViewOf(e.App, holder.Identity)
	if err != nil {
		return e.InternalServerError("", err)
	}
	return e.JSON(http.StatusOK, view)
}

func ViewOf(app core.App, identity Identity) (MeView, error) {
	workshop := identity.Workshop
	code := workshop.GetString("code")
	view := MeView{
		Name:      identity.Participant.GetString("display_name"),
		ServerNow: now(),
		Session: MeSession{
			Code: code, Title: workshop.GetString("title"), Status: workshop.GetString("status"),
			NTasks: workshop.GetInt("n_tasks"), TimeBoxMin: workshop.GetInt("time_box_min"),
			BoardURL: "/s/" + code,
		},
		Tasks: []MeTask{},
	}
	run, err := api.ActiveRun(app, workshop.Id, identity.Participant.Id)
	if err != nil {
		return view, nil
	}
	status, err := api.StatusOf(app, run)
	if err != nil {
		return view, err
	}
	view.Run = &MeRun{Status: status.RunStatus, StartedAt: status.StartedAt, Deadline: status.Deadline, SettingUp: status.SettingUp}
	if run.GetString("report") != "" {
		view.Run.ReportURL = api.ReportURL(app, run.GetString("report"), "")
	}
	for _, task := range status.Tasks {
		item, err := meTask(app, code, run, task)
		if err != nil {
			return view, err
		}
		if submittedOrLater(item.Status) {
			view.Submitted++
		}
		view.Tasks = append(view.Tasks, item)
	}
	return view, nil
}

func meTask(app core.App, code string, run *core.Record, task api.StatusTask) (MeTask, error) {
	assignment, err := app.FindRecordById("assignment_tasks", task.AssignmentTaskID)
	if err != nil {
		return MeTask{}, err
	}
	taskRecord, err := app.FindRecordById("tasks", assignment.GetString("task"))
	if err != nil {
		return MeTask{}, err
	}
	item := MeTask{
		AssignmentTaskID: task.AssignmentTaskID,
		Position:         task.Position,
		TaskID:           task.TaskID,
		Folder:           fmt.Sprintf("agentmark-%s/%d-%s", code, task.Position, task.TaskID),
		Title:            task.Title,
		Tier:             taskRecord.GetString("tier"),
		Minutes:          taskRecord.GetInt("minutes"),
		Status:           task.Status,
		Score:            task.Score,
		Updated:          task.Interrupt != nil,
	}
	if task.Score != nil && run.GetString("report") != "" {
		item.ReportURL = task.ReportURL
	}
	if metrics, err := app.FindFirstRecordByFilter("live_metrics", "assignment_task = {:a}", dbx.Params{"a": task.AssignmentTaskID}); err == nil {
		item.Live = &MeLive{CostUSD: metrics.GetFloat("cost_usd"), ActiveAgents: metrics.GetInt("active_agents")}
	}
	return item, nil
}

func submittedOrLater(status string) bool {
	switch status {
	case "submitted", "grading", "graded":
		return true
	}
	return false
}

func taskBrief(e *core.RequestEvent) error {
	e.Response.Header().Set("Cache-Control", "no-store")
	holder, err := Current(e.App, e.Request)
	if err != nil {
		return fail(e, http.StatusUnauthorized, ErrNotSignedIn, "run `agentmark open` in your terminal to sign in")
	}
	view, err := BriefOf(e.App, holder.Identity, e.Request.PathValue("assignment_task"))
	if errors.Is(err, errNotYours) {
		return fail(e, http.StatusNotFound, ErrNoTask, "task not found")
	}
	if err != nil {
		return e.InternalServerError("", err)
	}
	return e.JSON(http.StatusOK, view)
}

var errNotYours = errors.New("assignment task belongs to someone else")

func BriefOf(app core.App, identity Identity, assignmentID string) (BriefView, error) {
	assignment, err := app.FindRecordById("assignment_tasks", assignmentID)
	if err != nil {
		return BriefView{}, errNotYours
	}
	run, err := app.FindRecordById("runs", assignment.GetString("run"))
	if err != nil || run.GetString("participant") != identity.Participant.Id || run.GetString("status") == "reset" {
		return BriefView{}, errNotYours
	}
	taskRecord, err := app.FindRecordById("tasks", assignment.GetString("task"))
	if err != nil {
		return BriefView{}, err
	}
	view := BriefView{Title: taskRecord.GetString("title"), Brief: taskRecord.GetString("brief")}
	status, err := api.StatusOf(app, run)
	if err != nil {
		return view, err
	}
	for _, task := range status.Tasks {
		if task.AssignmentTaskID == assignmentID && task.Interrupt != nil {
			at := task.Interrupt.At
			view.Update, view.UpdatedAt = task.Interrupt.Text, &at
		}
	}
	return view, nil
}

func viewerOf(identity Identity) *web.Viewer {
	return &web.Viewer{
		ParticipantID: identity.Participant.Id,
		Name:          identity.Participant.GetString("display_name"),
		SessionCode:   identity.Workshop.GetString("code"),
	}
}

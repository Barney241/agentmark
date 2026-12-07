package web

import (
	"database/sql"
	"errors"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"

	"github.com/Barney241/agentmark/internal/model"
)

type BoardSession struct {
	ID         string `json:"id"`
	Code       string `json:"code"`
	Title      string `json:"title"`
	Status     string `json:"status"`
	OpensAt    string `json:"opens_at"`
	ClosesAt   string `json:"closes_at"`
	NTasks     int    `json:"n_tasks"`
	TimeBoxMin int    `json:"time_box_min"`
}

type BoardCounts struct {
	Joined   int `json:"joined"`
	Started  int `json:"started"`
	Finished int `json:"finished"`
}

type BoardMeta struct {
	Session       BoardSession `json:"session"`
	Counts        BoardCounts  `json:"counts"`
	MedianCostUSD float64      `json:"median_cost_usd"`
	ServerNow     string       `json:"server_now"`
}

type PrivateBoard struct {
	Private bool   `json:"private"`
	Title   string `json:"title"`
}

func findSessionByCode(app core.App, code string) (*core.Record, error) {
	record, err := app.FindFirstRecordByFilter("sessions", "code = {:code}", dbx.Params{"code": strings.ToUpper(strings.TrimSpace(code))})
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return record, err
}

func boardMetaRoute(e *core.RequestEvent) error {
	session, err := findSessionByCode(e.App, e.Request.PathValue("code"))
	if err != nil {
		return e.InternalServerError("", err)
	}
	if session == nil {
		return e.JSON(http.StatusNotFound, map[string]string{"error": "unknown_code", "message": "no session with that code"})
	}
	e.Response.Header().Set("Cache-Control", "no-store")
	if !session.GetBool("public_board") {
		return e.JSON(http.StatusOK, PrivateBoard{Private: true, Title: session.GetString("title")})
	}
	meta, err := BuildBoardMeta(e.App, session, time.Now())
	if err != nil {
		return e.InternalServerError("", err)
	}
	return e.JSON(http.StatusOK, meta)
}

func BuildBoardMeta(app core.App, session *core.Record, now time.Time) (BoardMeta, error) {
	meta := BoardMeta{
		Session: BoardSession{
			ID:         session.Id,
			Code:       session.GetString("code"),
			Title:      session.GetString("title"),
			Status:     session.GetString("status"),
			OpensAt:    formatDate(session.GetDateTime("opens_at").Time()),
			ClosesAt:   formatDate(session.GetDateTime("closes_at").Time()),
			NTasks:     session.GetInt("n_tasks"),
			TimeBoxMin: session.GetInt("time_box_min"),
		},
		ServerNow: now.UTC().Format(time.RFC3339),
	}
	counts, err := sessionCounts(app, session.Id)
	if err != nil {
		return meta, err
	}
	meta.Counts = counts
	median, err := medianBoardCost(app, session.Id)
	if err != nil {
		return meta, err
	}
	meta.MedianCostUSD = median
	return meta, nil
}

func sessionCounts(app core.App, sessionID string) (BoardCounts, error) {
	var counts BoardCounts
	joined, err := app.CountRecords("participants",
		dbx.HashExp{"session": sessionID, "deleted": false},
		dbx.Not(dbx.HashExp{"claimed_at": ""}))
	if err != nil {
		return counts, err
	}
	started, err := app.CountRecords("runs",
		dbx.HashExp{"session": sessionID},
		dbx.Not(dbx.HashExp{"status": string(model.RunReset)}))
	if err != nil {
		return counts, err
	}
	finished, err := app.CountRecords("runs",
		dbx.HashExp{"session": sessionID},
		dbx.In("status", string(model.RunFinished), string(model.RunExpired)))
	if err != nil {
		return counts, err
	}
	counts.Joined, counts.Started, counts.Finished = int(joined), int(started), int(finished)
	return counts, nil
}

func medianBoardCost(app core.App, sessionID string) (float64, error) {
	rows, err := app.FindRecordsByFilter("board_rows", "session = {:session}", "", 0, 0, dbx.Params{"session": sessionID})
	if err != nil {
		return 0, err
	}
	costs := make([]float64, 0, len(rows))
	for _, row := range rows {
		if cost := row.GetFloat("cost_usd"); cost > 0 {
			costs = append(costs, cost)
		}
	}
	return Median(costs), nil
}

func Median(values []float64) float64 {
	if len(values) == 0 {
		return 0
	}
	sorted := append([]float64(nil), values...)
	sort.Float64s(sorted)
	middle := len(sorted) / 2
	if len(sorted)%2 == 1 {
		return sorted[middle]
	}
	return (sorted[middle-1] + sorted[middle]) / 2
}

func formatDate(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

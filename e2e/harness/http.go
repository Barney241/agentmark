package harness

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"time"
)

const httpTimeout = 30 * time.Second

type API struct {
	Base   string
	client *http.Client
}

func NewAPI(base string) *API {
	jar, _ := cookiejar.New(nil)
	return &API{Base: base, client: &http.Client{Jar: jar, Timeout: httpTimeout}}
}

type HTTPError struct {
	Method, Path string
	Status       int
	Body         string
}

func (e *HTTPError) Error() string {
	return fmt.Sprintf("%s %s: %d %s", e.Method, e.Path, e.Status, strings.TrimSpace(e.Body))
}

func (a *API) Do(ctx context.Context, method, path string, body, out any) error {
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(raw)
	}
	request, err := http.NewRequestWithContext(ctx, method, a.Base+path, reader)
	if err != nil {
		return err
	}
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	request.Header.Set("Origin", a.Base)
	response, err := a.client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(response.Body)
	if err != nil {
		return err
	}
	if response.StatusCode >= 300 {
		return &HTTPError{Method: method, Path: path, Status: response.StatusCode, Body: string(raw)}
	}
	if out == nil || len(raw) == 0 {
		return nil
	}
	return json.Unmarshal(raw, out)
}

func (a *API) Status(ctx context.Context, path string) (int, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, a.Base+path, nil)
	if err != nil {
		return 0, err
	}
	response, err := a.client.Do(request)
	if err != nil {
		return 0, err
	}
	response.Body.Close()
	return response.StatusCode, nil
}

type Admin struct{ *API }

type SessionView struct {
	ID     string `json:"id"`
	Code   string `json:"code"`
	Status string `json:"status"`
}

func LoginAdmin(ctx context.Context, base string) (*Admin, error) {
	admin := &Admin{API: NewAPI(base)}
	return admin, admin.Do(ctx, http.MethodPost, "/api/am/admin/login", map[string]string{"secret": AdminSecret, "name": "e2e"}, nil)
}

func (a *Admin) CreateSession(ctx context.Context, fields map[string]any) (SessionView, error) {
	var session SessionView
	return session, a.Do(ctx, http.MethodPost, "/api/am/admin/sessions", fields, &session)
}

func (a *Admin) Act(ctx context.Context, sessionID, action string) error {
	return a.Do(ctx, http.MethodPost, "/api/am/admin/sessions/"+sessionID+"/"+action, nil, nil)
}

func (a *Admin) Roster(ctx context.Context, sessionID, email, name string) error {
	return a.Do(ctx, http.MethodPost, "/api/am/admin/sessions/"+sessionID+"/roster", map[string]string{"paste": email + "," + name}, nil)
}

type BoardRow struct {
	ID          string         `json:"id"`
	DisplayName string         `json:"display_name"`
	ReportID    string         `json:"report_id"`
	Total       float64        `json:"total"`
	CostUSD     float64        `json:"cost_usd"`
	Rank        int            `json:"rank"`
	Tasks       []BoardRowTask `json:"tasks"`
}

type BoardRowTask struct {
	TaskID string   `json:"task_id"`
	Status string   `json:"status"`
	Score  *float64 `json:"score"`
}

func (a *API) BoardRows(ctx context.Context, sessionID string) ([]BoardRow, error) {
	var page struct {
		Items []BoardRow `json:"items"`
	}
	query := url.Values{"filter": {fmt.Sprintf("session = %q", sessionID)}, "sort": {"rank"}}
	return page.Items, a.Do(ctx, http.MethodGet, "/api/collections/board_rows/records?"+query.Encode(), nil, &page)
}

type Report struct {
	ID     string    `json:"id"`
	Status string    `json:"status"`
	Doc    ReportDoc `json:"doc"`
}

type ReportDoc struct {
	Participant string       `json:"participant"`
	Status      string       `json:"status"`
	Total       *float64     `json:"total"`
	Rank        int          `json:"rank"`
	Of          int          `json:"of"`
	Tasks       []ReportTask `json:"tasks"`
}

type ReportTask struct {
	TaskID      string            `json:"task_id"`
	Status      string            `json:"status"`
	Total       *float64          `json:"total"`
	Provisional bool              `json:"provisional"`
	Stage       map[string]string `json:"stage"`
	Scores      map[string]any    `json:"scores"`
	Tests       *ReportTests      `json:"tests"`
	CostUSD     float64           `json:"cost_usd"`
	ActiveMin   float64           `json:"active_min"`
	Findings    []map[string]any  `json:"findings"`
}

type ReportTests struct {
	Passed int `json:"passed"`
	Total  int `json:"total"`
}

func (a *API) Report(ctx context.Context, slug string) (Report, error) {
	var report Report
	return report, a.Do(ctx, http.MethodGet, "/api/collections/reports/records/"+url.PathEscape(slug), nil, &report)
}

func ReportSlug(reportURL string) string {
	trimmed, _, _ := strings.Cut(reportURL, "#")
	trimmed = strings.TrimRight(trimmed, "/")
	return trimmed[strings.LastIndex(trimmed, "/")+1:]
}

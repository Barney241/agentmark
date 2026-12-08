package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/Barney241/agentmark/internal/model"
	"github.com/Barney241/agentmark/internal/toolchain"
)

const (
	CodeLinkRequired     = "link_required"
	CodeNameTaken        = "name_taken"
	CodeTrackRequired    = "track_required"
	CodeNotOpen          = "not_open"
	CodeNotStarted       = "not_started"
	CodeAlreadySubmitted = "already_submitted"
	CodeDeviceRevoked    = "device_revoked"
	CodeUnauthorized     = "unauthorized"
	requestTimeout       = 60 * time.Second
	uploadTimeout        = 10 * time.Minute
	maxErrorBody         = 64 << 10
)

var ErrNotJoined = errors.New("not joined yet: run the command from the join page the organizer showed you, or `agentmark join --server URL CODE`")

type APIError struct {
	Status  int
	Code    string `json:"error"`
	Message string `json:"message"`
}

func (e *APIError) Error() string {
	if e.Message != "" {
		return fmt.Sprintf("%s (%d %s)", e.Message, e.Status, e.Code)
	}
	return fmt.Sprintf("server answered %d %s", e.Status, e.Code)
}

func IsCode(err error, code string) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) && apiErr.Code == code
}

func Revoked(err error) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) && apiErr.Status == http.StatusUnauthorized
}

type Client struct {
	Server  string
	Token   string
	Version string
	HTTP    *http.Client
}

func New(server, token, version string) *Client {
	return &Client{Server: strings.TrimRight(server, "/"), Token: token, Version: version, HTTP: &http.Client{}}
}

type Track struct {
	Key   string   `json:"key"`
	Area  []string `json:"area"`
	Stack []string `json:"stack,omitempty"`
}

type Session struct {
	ID          string  `json:"id"`
	Title       string  `json:"title"`
	Code        string  `json:"code"`
	Status      string  `json:"status"`
	NTasks      int     `json:"n_tasks"`
	TimeBoxMin  int     `json:"time_box_min"`
	TrackChoice bool    `json:"track_choice"`
	Tracks      []Track `json:"tracks"`
}

type Participant struct {
	DisplayName string `json:"display_name"`
	Track       string `json:"track,omitempty"`
}

type JoinResult struct {
	DeviceToken   string                  `json:"device_token"`
	Participant   Participant             `json:"participant"`
	Session       Session                 `json:"session"`
	Requirements  []toolchain.Requirement `json:"requirements"`
	LinkRequired  bool                    `json:"-"`
	Message       string                  `json:"message"`
	Paired        bool                    `json:"paired"`
	PairedBrowser *PairedBrowser          `json:"paired_browser"`
}

type PairedBrowser struct {
	OpenedAt time.Time `json:"opened_at"`
	Browser  string    `json:"browser"`
}

type WebSignin struct {
	SigninURL string    `json:"signin_url"`
	Expires   time.Time `json:"expires"`
}

type WebPairing struct {
	Paired        bool           `json:"paired"`
	PairedBrowser *PairedBrowser `json:"paired_browser"`
}

type WebSignout struct {
	SignedOut int `json:"signed_out"`
}

type RunSummary struct {
	ID        string    `json:"id"`
	Status    string    `json:"status"`
	StartedAt time.Time `json:"started_at"`
	Deadline  time.Time `json:"deadline"`
}

type SessionState struct {
	Session      Session                 `json:"session"`
	Participant  Participant             `json:"participant"`
	ServerNow    time.Time               `json:"server_now"`
	Run          *RunSummary             `json:"run"`
	Requirements []toolchain.Requirement `json:"requirements"`
}

type MCPInfo struct {
	URL   string   `json:"url"`
	Token string   `json:"token"`
	Tools []string `json:"tools"`
}

type StartTask struct {
	AssignmentTaskID string   `json:"assignment_task_id"`
	TaskID           string   `json:"task_id"`
	Title            string   `json:"title"`
	Tier             string   `json:"tier"`
	Minutes          int      `json:"minutes"`
	Area             string   `json:"area"`
	Stack            []string `json:"stack"`
	Position         int      `json:"position"`
	RootCommit       string   `json:"root_commit"`
	BundleURL        string   `json:"bundle_url"`
	TaskMD           string   `json:"task_md"`
	MCP              MCPInfo  `json:"mcp"`
	Status           string   `json:"status"`
	ProtectedPaths   []string `json:"protected_paths"`
	Setup            string   `json:"setup"`
	SetupMinutes     int      `json:"setup_minutes"`
}

type Run struct {
	ID           string    `json:"id"`
	StartedAt    time.Time `json:"started_at"`
	Deadline     time.Time `json:"deadline"`
	ReportURL    string    `json:"report_url"`
	SetupMinutes int       `json:"setup_minutes"`
	Status       string    `json:"status"`
}

type StartResult struct {
	Run          Run                     `json:"run"`
	ServerNow    time.Time               `json:"server_now"`
	Session      Session                 `json:"session"`
	Tasks        []StartTask             `json:"tasks"`
	Requirements []toolchain.Requirement `json:"requirements"`
}

func (r StartResult) SettingUp() bool { return r.Run.StartedAt.After(r.ServerNow) }

type Interrupt struct {
	At   time.Time `json:"at"`
	Text string    `json:"text"`
}

type StatusTask struct {
	AssignmentTaskID string     `json:"assignment_task_id"`
	TaskID           string     `json:"task_id"`
	Title            string     `json:"title"`
	Position         int        `json:"position"`
	RootCommit       string     `json:"root_commit"`
	Status           string     `json:"status"`
	Score            *float64   `json:"score"`
	Interrupt        *Interrupt `json:"interrupt"`
	ProtectedPaths   []string   `json:"protected_paths"`
	ReportURL        string     `json:"report_url"`
}

func (t StatusTask) Submitted() bool {
	switch t.Status {
	case "submitted", "grading", "graded":
		return true
	}
	return false
}

type Status struct {
	ServerNow time.Time    `json:"server_now"`
	StartedAt time.Time    `json:"started_at"`
	Deadline  time.Time    `json:"deadline"`
	SettingUp bool         `json:"setting_up"`
	RunStatus string       `json:"run_status"`
	ReportURL string       `json:"report_url"`
	Tasks     []StatusTask `json:"tasks"`
}

func (s Status) Remaining() time.Duration {
	if left := s.Deadline.Sub(s.ServerNow); left > 0 {
		return left
	}
	return 0
}

func (s Status) Open() []StatusTask {
	var open []StatusTask
	for _, task := range s.Tasks {
		if !task.Submitted() && task.Status != "expired" {
			open = append(open, task)
		}
	}
	return open
}

func (s Status) Task(assignmentID string) (StatusTask, bool) {
	for _, task := range s.Tasks {
		if task.AssignmentTaskID == assignmentID {
			return task, true
		}
	}
	return StatusTask{}, false
}

type LinkCode struct {
	Code    string    `json:"link_code"`
	Expires time.Time `json:"expires"`
}

type SubmissionMeta struct {
	AssignmentTaskID string          `json:"assignment_task_id"`
	IdempotencyKey   string          `json:"idempotency_key"`
	ClientVersion    string          `json:"client_version"`
	ParserVersion    string          `json:"parser_version"`
	Answers          []model.Answer  `json:"answers"`
	DiffStats        model.DiffStats `json:"diff_stats"`
	Redactions       map[string]int  `json:"redactions"`
}

type SubmissionResult struct {
	SubmissionID string `json:"submission_id"`
	ReportURL    string `json:"report_url"`
	Repeated     bool   `json:"-"`
}

type JoinRequest struct {
	Code       string `json:"code"`
	Name       string `json:"name,omitempty"`
	Email      string `json:"email,omitempty"`
	DeviceName string `json:"device_name"`
	Pair       string `json:"pair,omitempty"`
}

func (c *Client) Join(ctx context.Context, req JoinRequest) (JoinResult, error) {
	var out JoinResult
	status, err := c.call(ctx, http.MethodPost, "/api/am/join", req, &out, http.StatusOK, http.StatusAccepted)
	out.LinkRequired = status == http.StatusAccepted
	return out, err
}

func (c *Client) Link(ctx context.Context) (LinkCode, error) {
	var out LinkCode
	_, err := c.call(ctx, http.MethodPost, "/api/am/link", struct{}{}, &out, http.StatusOK)
	return out, err
}

func (c *Client) ClaimLink(ctx context.Context, code, deviceName string) (string, error) {
	var out struct {
		DeviceToken string `json:"device_token"`
	}
	_, err := c.call(ctx, http.MethodPost, "/api/am/link/claim", map[string]string{"code": code, "device_name": deviceName}, &out, http.StatusOK)
	return out.DeviceToken, err
}

func (c *Client) Session(ctx context.Context) (SessionState, error) {
	var out SessionState
	_, err := c.call(ctx, http.MethodGet, "/api/am/session", nil, &out, http.StatusOK)
	return out, err
}

func (c *Client) OpenWeb(ctx context.Context) (WebSignin, error) {
	var out WebSignin
	_, err := c.call(ctx, http.MethodPost, "/api/am/session", map[string]string{}, &out, http.StatusOK)
	return out, err
}

func (c *Client) PairBrowser(ctx context.Context, pair string) (WebPairing, error) {
	var out WebPairing
	_, err := c.call(ctx, http.MethodPost, "/api/am/session", map[string]string{"pair": pair}, &out, http.StatusOK)
	return out, err
}

func (c *Client) SignOutEverywhere(ctx context.Context) (WebSignout, error) {
	var out WebSignout
	_, err := c.call(ctx, http.MethodPost, "/api/am/session", map[string]string{"signout": "all"}, &out, http.StatusOK)
	return out, err
}

func (c *Client) Start(ctx context.Context, track string) (StartResult, error) {
	var out StartResult
	_, err := c.call(ctx, http.MethodPost, "/api/am/start", map[string]string{"track": track}, &out, http.StatusOK, http.StatusCreated)
	return out, err
}

func (c *Client) Ready(ctx context.Context) (Status, error) {
	var out Status
	_, err := c.call(ctx, http.MethodPost, "/api/am/start/ready", struct{}{}, &out, http.StatusOK)
	return out, err
}

func (c *Client) Status(ctx context.Context) (Status, error) {
	var out Status
	_, err := c.call(ctx, http.MethodGet, "/api/am/status", nil, &out, http.StatusOK)
	return out, err
}

func (c *Client) DeleteMe(ctx context.Context) error {
	_, err := c.call(ctx, http.MethodDelete, "/api/am/me", map[string]string{"confirm": "DELETE"}, nil, http.StatusAccepted)
	return err
}

func (c *Client) Bundle(ctx context.Context, bundleURL string, w io.Writer) error {
	ctx, cancel := context.WithTimeout(ctx, uploadTimeout)
	defer cancel()
	req, err := c.request(ctx, http.MethodGet, c.absolute(bundleURL), nil, "")
	if err != nil {
		return err
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return decodeError(resp)
	}
	_, err = io.Copy(w, resp.Body)
	return err
}

func (c *Client) Submit(ctx context.Context, meta SubmissionMeta, diff, trajectory []byte) (SubmissionResult, error) {
	body, contentType, err := MultipartBody(meta, diff, trajectory)
	if err != nil {
		return SubmissionResult{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, uploadTimeout)
	defer cancel()
	req, err := c.request(ctx, http.MethodPost, c.Server+"/api/am/submissions", bytes.NewReader(body), contentType)
	if err != nil {
		return SubmissionResult{}, err
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return SubmissionResult{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusOK {
		return SubmissionResult{}, decodeError(resp)
	}
	var out SubmissionResult
	out.Repeated = resp.StatusCode == http.StatusOK
	return out, json.NewDecoder(resp.Body).Decode(&out)
}

func MultipartBody(meta SubmissionMeta, diff, trajectory []byte) ([]byte, string, error) {
	var buffer bytes.Buffer
	writer := multipart.NewWriter(&buffer)
	encoded, err := json.Marshal(meta)
	if err != nil {
		return nil, "", err
	}
	if err := writer.WriteField("meta", string(encoded)); err != nil {
		return nil, "", err
	}
	parts := []struct {
		name, file string
		data       []byte
	}{{"diff", "diff.patch", diff}, {"trajectory", "trajectory.json.gz", trajectory}}
	for _, part := range parts {
		w, err := writer.CreateFormFile(part.name, part.file)
		if err != nil {
			return nil, "", err
		}
		if _, err := w.Write(part.data); err != nil {
			return nil, "", err
		}
	}
	if err := writer.Close(); err != nil {
		return nil, "", err
	}
	return buffer.Bytes(), writer.FormDataContentType(), nil
}

func (c *Client) absolute(link string) string {
	if parsed, err := url.Parse(link); err == nil && parsed.IsAbs() {
		return c.Server + parsed.EscapedPath()
	}
	return c.Server + link
}

func (c *Client) request(ctx context.Context, method, url string, body io.Reader, contentType string) (*http.Request, error) {
	if c.Server == "" {
		return nil, errors.New("no server configured: pass --server URL")
	}
	req, err := http.NewRequestWithContext(ctx, method, url, body)
	if err != nil {
		return nil, err
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	req.Header.Set("User-Agent", "agentmark-cli/"+c.Version)
	return req, nil
}

func (c *Client) call(ctx context.Context, method, path string, in, out any, accepted ...int) (int, error) {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	var body io.Reader
	contentType := ""
	if in != nil {
		encoded, err := json.Marshal(in)
		if err != nil {
			return 0, err
		}
		body, contentType = bytes.NewReader(encoded), "application/json"
	}
	req, err := c.request(ctx, method, c.Server+path, body, contentType)
	if err != nil {
		return 0, err
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	for _, status := range accepted {
		if resp.StatusCode == status {
			if out == nil {
				return status, nil
			}
			return status, json.NewDecoder(resp.Body).Decode(out)
		}
	}
	return resp.StatusCode, decodeError(resp)
}

func decodeError(resp *http.Response) error {
	apiErr := &APIError{Status: resp.StatusCode}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBody))
	if json.Unmarshal(raw, apiErr) != nil || apiErr.Code == "" {
		apiErr.Code = http.StatusText(resp.StatusCode)
	}
	return apiErr
}

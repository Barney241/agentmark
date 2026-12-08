package acceptance

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"

	"github.com/Barney241/agentmark/internal/admin"
	"github.com/Barney241/agentmark/internal/api"
	"github.com/Barney241/agentmark/internal/cliconfig"
	"github.com/Barney241/agentmark/internal/packtest"
	"github.com/Barney241/agentmark/internal/registry/jobs"
)

const (
	loopPublicURL   = "https://am.example.com"
	loopSessionCode = "BRNO-7K2Q"
	defaultIP       = "198.51.100.10"
	cliBuildWait    = 3 * time.Minute
	cliRunWait      = 2 * time.Minute
)

var (
	cliOnce   sync.Once
	cliPath   string
	cliDir    string
	cliErr    error
	linkCodeR = regexp.MustCompile(`Link code: ([A-Z0-9]{4}-[A-Z0-9]{4})`)
)

func agentmarkCLI() (string, error) {
	cliOnce.Do(func() {
		cliDir, cliErr = os.MkdirTemp("", "agentmark-cli-")
		if cliErr != nil {
			return
		}
		cliPath = filepath.Join(cliDir, "agentmark")
		ctx, cancel := context.WithTimeout(context.Background(), cliBuildWait)
		defer cancel()
		cmd := exec.CommandContext(ctx, "go", "build", "-o", cliPath, "./cmd/agentmark")
		cmd.Dir = packtest.RepoRoot()
		if out, err := cmd.CombinedOutput(); err != nil {
			cliErr = fmt.Errorf("build agentmark CLI: %w: %s", err, out)
		}
	})
	return cliPath, cliErr
}

func removeCLI() {
	if cliDir != "" {
		_ = os.RemoveAll(cliDir)
	}
}

type device struct {
	name string
	home string
}

func (d *device) configPath() string {
	return filepath.Join(d.home, ".config", "agentmark", "config.json")
}

func (d *device) token() string {
	cfg, err := cliconfig.Load(d.configPath())
	if err != nil {
		return ""
	}
	return cfg.DeviceToken
}

type person struct {
	first   string
	email   string
	display string
	devices map[string]*device
	current *device
	work    string
}

type cliResult struct {
	code   int
	stdout string
	stderr string
}

func (r cliResult) output() string { return r.stdout + r.stderr }

type apiResult struct {
	status int
	body   string
}

func (r apiResult) field(name string) string {
	var decoded map[string]any
	if json.Unmarshal([]byte(r.body), &decoded) != nil {
		return ""
	}
	value, _ := decoded[name].(string)
	return value
}

type loopWorld struct {
	url          string
	server       *http.Server
	session      *core.Record
	people       map[string]*person
	last         *person
	result       cliResult
	response     apiResult
	previous     apiResult
	adminCookie  string
	adminSecret  string
	clock        *time.Time
	tasksCreated bool
	notes        map[string]string
	admin        *adminWorld
	extraEnv     []string
	listener     net.Listener
	requestsMu   sync.Mutex
	requests     map[string]int
}

func (l *loopWorld) count(next http.Handler) http.Handler {
	return http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		l.requestsMu.Lock()
		l.requests[r.Method+" "+r.URL.Path]++
		l.requestsMu.Unlock()
		next.ServeHTTP(rw, r)
	})
}

func (l *loopWorld) requestCount(key string) int {
	l.requestsMu.Lock()
	defer l.requestsMu.Unlock()
	return l.requests[key]
}

func (w *world) loop() *loopWorld {
	if w.loopState == nil {
		w.loopState = &loopWorld{people: map[string]*person{}, notes: map[string]string{}, requests: map[string]int{}, adminSecret: w.env["AGENTMARK_ADMIN_SECRET"]}
		w.env["AGENTMARK_PUBLIC_URL"] = loopPublicURL
		w.env["AGENTMARK_TRUSTED_PROXY_HEADERS"] = "X-Forwarded-For"
	}
	return w.loopState
}

func (w *world) serve() error {
	l := w.loop()
	if l.server != nil {
		return nil
	}
	if err := w.ensureLoopTasks(defaultLoopTasks); err != nil {
		return err
	}
	if err := w.sync(); err != nil {
		return err
	}
	listener := l.listener
	if listener == nil {
		var err error
		if listener, err = net.Listen("tcp", "127.0.0.1:0"); err != nil {
			return err
		}
	}
	l.url = "http://" + listener.Addr().String()
	l.server = &http.Server{Handler: l.count(w.app.Handler), ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = l.server.Serve(listener) }()
	previousClock := api.Clock
	previousSleep := admin.Sleep.Get()
	w.cleanups = append(w.cleanups, func() {
		api.Clock = previousClock
		admin.Sleep.Use(previousSleep)
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = l.server.Shutdown(ctx)
	})
	admin.Sleep.Use(func(context.Context, time.Duration) {})
	return nil
}

func (w *world) setClock(t time.Time) {
	l := w.loop()
	at := t.UTC()
	l.clock = &at
	api.Clock = func() time.Time { return *l.clock }
}

func (w *world) advance(d time.Duration) {
	l := w.loop()
	if l.clock == nil {
		w.setClock(time.Now())
	}
	next := l.clock.Add(d)
	l.clock = &next
}

type loopTask struct {
	id, area, tier string
}

var defaultLoopTasks = []loopTask{
	{"login-rate-limit", "backend", "medium"},
	{"table-a11y", "frontend", "medium"},
	{"slow-reports", "fullstack", "hard"},
}

func (w *world) ensureLoopTasks(tasks []loopTask) error {
	l := w.loop()
	if l.tasksCreated {
		return nil
	}
	l.tasksCreated = true
	entries, _ := os.ReadDir(w.examplesDir)
	for _, entry := range entries {
		setWritable(filepath.Join(w.examplesDir, entry.Name()), true)
		if err := os.RemoveAll(filepath.Join(w.examplesDir, entry.Name())); err != nil {
			return err
		}
	}
	return w.withT(func(t *testingT) {
		for _, task := range tasks {
			dir := packtest.CopyExample(t, w.packDir, task.id)
			packtest.Replace(t, dir, "task.toml", `tier = "easy"`, fmt.Sprintf("tier = %q", task.tier))
			packtest.Replace(t, dir, "task.toml", `tags = ["backend", "go"]`, fmt.Sprintf("tags = [%q, \"go\"]", task.area))
			packtest.Replace(t, dir, "task.toml", `title = "Greeting endpoint for the hello service"`, fmt.Sprintf("title = %q", "Task "+task.id))
		}
	})
}

func (w *world) taskDir(taskID string) string { return filepath.Join(w.packDir, taskID) }

func (w *world) adminDo(method, path string, body any) (apiResult, error) {
	l := w.loop()
	if err := w.serve(); err != nil {
		return apiResult{}, err
	}
	if l.adminCookie == "" {
		if err := w.adminLogin(l.adminSecret, "Organizer", defaultIP); err != nil {
			return apiResult{}, err
		}
		if l.adminCookie == "" {
			return apiResult{}, fmt.Errorf("admin login failed: %d %s", l.response.status, l.response.body)
		}
	}
	encoded := ""
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return apiResult{}, err
		}
		encoded = string(raw)
	}
	rec := w.app.Do(method, path, encoded, map[string]string{
		"Content-Type": "application/json", "Origin": w.env["AGENTMARK_PUBLIC_URL"], "Cookie": admin.CookieName + "=" + l.adminCookie, "X-Forwarded-For": defaultIP,
	})
	return apiResult{status: rec.Code, body: rec.Body.String()}, nil
}

func (w *world) adminOK(method, path string, body any, out any) error {
	res, err := w.adminDo(method, path, body)
	if err != nil {
		return err
	}
	if res.status >= 300 {
		return fmt.Errorf("%s %s: %d %s", method, path, res.status, res.body)
	}
	if out != nil {
		return json.Unmarshal([]byte(res.body), out)
	}
	return nil
}

func (w *world) adminLogin(secret, name, ip string) error {
	l := w.loop()
	raw, _ := json.Marshal(map[string]string{"secret": secret, "name": name})
	rec := w.app.Do(http.MethodPost, admin.LoginPath, string(raw), map[string]string{"Content-Type": "application/json", "Origin": w.env["AGENTMARK_PUBLIC_URL"], "X-Forwarded-For": ip})
	l.previous, l.response = l.response, apiResult{status: rec.Code, body: rec.Body.String()}
	for _, cookie := range rec.Result().Cookies() {
		if cookie.Name == admin.CookieName && cookie.Value != "" {
			l.adminCookie = cookie.Value
			l.notes["set-cookie"] = rec.Header().Get("Set-Cookie")
		}
	}
	return nil
}

func (w *world) createLoopSession(code string, fields map[string]any) error {
	l := w.loop()
	body := map[string]any{"code": code, "title": "Workshop " + code, "n_tasks": 3, "time_box_min": 75, "seed": "ws-2026-12"}
	for key, value := range fields {
		body[key] = value
	}
	var created struct {
		ID string `json:"id"`
	}
	if err := w.adminOK(http.MethodPost, "/api/am/admin/sessions", body, &created); err != nil {
		return err
	}
	session, err := w.app.FindRecordById("sessions", created.ID)
	l.session = session
	return err
}

func (w *world) openSession() error {
	return w.adminOK(http.MethodPost, "/api/am/admin/sessions/"+w.loop().session.Id+"/open", nil, nil)
}

func (w *world) refreshSession() (*core.Record, error) {
	l := w.loop()
	session, err := w.app.FindRecordById("sessions", l.session.Id)
	if err == nil {
		l.session = session
	}
	return session, err
}

func (w *world) openLoopSession(code string) error {
	if err := w.createLoopSession(code, nil); err != nil {
		return err
	}
	return w.openSession()
}

func (w *world) importRoster(rows ...[2]string) error {
	var lines []string
	for _, row := range rows {
		lines = append(lines, row[0]+","+row[1])
	}
	for _, row := range rows {
		w.personFor(row[0], row[1])
	}
	return w.adminOK(http.MethodPost, "/api/am/admin/sessions/"+w.loop().session.Id+"/roster", map[string]string{"paste": strings.Join(lines, "\n")}, nil)
}

func (w *world) personFor(email, display string) *person {
	l := w.loop()
	first := strings.Fields(display)[0]
	if p, ok := l.people[first]; ok {
		if p.email == "" {
			p.email = email
		}
		return p
	}
	p := &person{first: first, email: email, display: display, devices: map[string]*device{}}
	l.people[first] = p
	return p
}

func (w *world) person(first string) *person {
	l := w.loop()
	if p, ok := l.people[first]; ok {
		return p
	}
	return w.personFor(strings.ToLower(first)+"@example.com", first)
}

func (w *world) deviceOf(p *person, name string) (*device, error) {
	if d, ok := p.devices[name]; ok {
		p.current = d
		return d, nil
	}
	home := filepath.Join(w.root, "homes", p.first, strings.ReplaceAll(name, " ", "-"))
	if err := os.MkdirAll(filepath.Join(home, ".config"), 0o700); err != nil {
		return nil, err
	}
	d := &device{name: name, home: home}
	p.devices[name] = d
	p.current = d
	return d, nil
}

func (w *world) currentDevice(p *person) (*device, error) {
	if p.current != nil {
		return p.current, nil
	}
	return w.deviceOf(p, "laptop")
}

func (w *world) workDir(p *person) (string, error) {
	if p.work == "" {
		p.work = filepath.Join(w.root, "work", p.first)
	}
	return p.work, os.MkdirAll(p.work, 0o755)
}

func (w *world) runCLI(p *person, dir, stdin string, args ...string) (cliResult, error) {
	l := w.loop()
	if err := w.serve(); err != nil {
		return cliResult{}, err
	}
	binary, err := agentmarkCLI()
	if err != nil {
		return cliResult{}, err
	}
	d, err := w.currentDevice(p)
	if err != nil {
		return cliResult{}, err
	}
	if dir == "" {
		if dir, err = w.workDir(p); err != nil {
			return cliResult{}, err
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), cliRunWait)
	defer cancel()
	cmd := exec.CommandContext(ctx, binary, args...)
	cmd.Dir = dir
	cmd.Env = []string{
		"HOME=" + d.home, "XDG_CONFIG_HOME=" + filepath.Join(d.home, ".config"), "PATH=" + os.Getenv("PATH"),
		"CLAUDE_CONFIG_DIR=" + filepath.Join(d.home, ".claude"), "CODEX_HOME=" + filepath.Join(d.home, ".codex"),
		"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull, "GIT_AUTHOR_NAME=p", "GIT_AUTHOR_EMAIL=p@example.com",
		"GIT_COMMITTER_NAME=p", "GIT_COMMITTER_EMAIL=p@example.com", "PAGER=", "TMPDIR=" + os.TempDir(),
	}
	cmd.Env = append(cmd.Env, l.extraEnv...)
	cmd.Stdin = strings.NewReader(stdin)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	runErr := cmd.Run()
	result := cliResult{stdout: stdout.String(), stderr: stderr.String()}
	var exitErr *exec.ExitError
	switch {
	case errors.As(runErr, &exitErr):
		result.code = exitErr.ExitCode()
	case runErr != nil:
		return result, runErr
	}
	l.result = result
	l.last = p
	return result, nil
}

func (w *world) cliJoin(p *person, deviceName, email string) (cliResult, error) {
	if _, err := w.deviceOf(p, deviceName); err != nil {
		return cliResult{}, err
	}
	return w.runCLI(p, "", "", "join", "--server", w.loop().url, "--email", email, w.loop().session.GetString("code"))
}

func (w *world) joined(p *person) error {
	if d, err := w.currentDevice(p); err == nil && d.token() != "" {
		return nil
	}
	result, err := w.cliJoin(p, "laptop", p.email)
	if err != nil {
		return err
	}
	if result.code != 0 || !strings.Contains(result.stdout, "Joined") {
		return fmt.Errorf("join %s: %d %s", p.email, result.code, result.output())
	}
	return nil
}

func (w *world) started(p *person) error {
	if err := w.joined(p); err != nil {
		return err
	}
	result, err := w.runCLI(p, "", "", "start")
	if err != nil {
		return err
	}
	if result.code != 0 {
		return fmt.Errorf("start %s: %d %s", p.first, result.code, result.output())
	}
	return nil
}

func (w *world) apiCall(method, path, token, ip string, body any) apiResult {
	encoded := ""
	if body != nil {
		raw, _ := json.Marshal(body)
		encoded = string(raw)
	}
	headers := map[string]string{"Content-Type": "application/json", "X-Forwarded-For": ip}
	if token != "" {
		headers["Authorization"] = "Bearer " + token
	}
	rec := w.app.Do(method, path, encoded, headers)
	l := w.loop()
	l.previous, l.response = l.response, apiResult{status: rec.Code, body: rec.Body.String()}
	return l.response
}

func (w *world) deviceAPI(p *person, method, path string, body any) (apiResult, error) {
	d, err := w.currentDevice(p)
	if err != nil {
		return apiResult{}, err
	}
	return w.apiCall(method, path, d.token(), defaultIP, body), nil
}

func (w *world) participantRecord(p *person) (*core.Record, error) {
	return w.app.FindFirstRecordByFilter("participants", "session = {:s} && email = {:e}", dbx.Params{"s": w.loop().session.Id, "e": p.email})
}

func (w *world) runsOf(p *person) ([]*core.Record, error) {
	participant, err := w.participantRecord(p)
	if err != nil {
		return nil, err
	}
	return w.app.FindRecordsByFilter("runs", "participant = {:p}", "created", 0, 0, dbx.Params{"p": participant.Id})
}

func (w *world) activeRun(p *person) (*core.Record, error) {
	participant, err := w.participantRecord(p)
	if err != nil {
		return nil, err
	}
	return api.ActiveRun(w.app, w.loop().session.Id, participant.Id)
}

func (w *world) assignmentsOf(run *core.Record) ([]*core.Record, error) {
	return w.app.FindRecordsByFilter("assignment_tasks", "run = {:r}", "position", 0, 0, dbx.Params{"r": run.Id})
}

func (w *world) assignmentFor(p *person, taskID string) (*core.Record, error) {
	run, err := w.activeRun(p)
	if err != nil {
		return nil, fmt.Errorf("%s has no run: %w", p.first, err)
	}
	task, err := w.app.FindFirstRecordByData("tasks", "task_id", taskID)
	if err != nil {
		return nil, err
	}
	return w.app.FindFirstRecordByFilter("assignment_tasks", "run = {:r} && task = {:t}", dbx.Params{"r": run.Id, "t": task.Id})
}

func (w *world) taskDirOf(p *person, taskID string) (string, error) {
	assignment, err := w.assignmentFor(p, taskID)
	if err != nil {
		return "", err
	}
	work, err := w.workDir(p)
	if err != nil {
		return "", err
	}
	return filepath.Join(work, "agentmark-"+w.loop().session.GetString("code"), fmt.Sprintf("%d-%s", assignment.GetInt("position"), taskID)), nil
}

func (w *world) feedHas(message string) error {
	if _, err := w.app.FindFirstRecordByFilter("feed_events", "message = {:m}", dbx.Params{"m": message}); err != nil {
		return fmt.Errorf("feed has no %q", message)
	}
	return nil
}

func (w *world) auditHas(action string) (*core.Record, error) {
	record, err := w.app.FindFirstRecordByFilter("audit_log", "action = {:a}", dbx.Params{"a": action})
	if err != nil {
		return nil, fmt.Errorf("audit log has no %q", action)
	}
	return record, nil
}

func (w *world) dispatchDue(kind string) error {
	jobs, err := w.app.FindRecordsByFilter("jobs", "kind = {:k} && status = 'queued'", "run_after", 0, 0, dbx.Params{"k": kind})
	if err != nil {
		return err
	}
	now := api.Clock()
	for _, job := range jobs {
		if job.GetDateTime("run_after").Time().After(now) {
			continue
		}
		if err := dispatchJob(w.app, job); err != nil {
			return err
		}
	}
	return nil
}

func responseOf(rec *httptest.ResponseRecorder) apiResult {
	return apiResult{status: rec.Code, body: rec.Body.String()}
}

func dispatchJob(app core.App, job *core.Record) error {
	if err := jobs.Dispatch(context.Background(), app, job); err != nil {
		return err
	}
	job.Set("status", "done")
	return app.Save(job)
}

func jsonUnmarshal(body string, out any) error { return json.Unmarshal([]byte(body), out) }

func saveRecord(app core.App, collection string, data map[string]any) error {
	c, err := app.FindCollectionByNameOrId(collection)
	if err != nil {
		return err
	}
	record := core.NewRecord(c)
	for key, value := range data {
		record.Set(key, value)
	}
	return app.Save(record)
}

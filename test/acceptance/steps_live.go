package acceptance

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/cucumber/godog"
	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"

	"github.com/Barney241/agentmark/internal/api"
	"github.com/Barney241/agentmark/internal/canary"
	"github.com/Barney241/agentmark/internal/cliconfig"
	"github.com/Barney241/agentmark/internal/client"
	"github.com/Barney241/agentmark/internal/cost"
	"github.com/Barney241/agentmark/internal/live"
	"github.com/Barney241/agentmark/internal/model"
	"github.com/Barney241/agentmark/internal/transcript"
	tt "github.com/Barney241/agentmark/internal/transcripttest"
)

const (
	liveModel      = "claude-sonnet-5-5"
	liveSecret     = "sk-ant-api03-Zq8vT2mN4pL6xR1sW9yB3cD5fH7jK0aE2gI4kM6oQ8uS0wY2"
	watchInterval  = "1s"
	liveWait       = 30 * time.Second
	watchStopGrace = 5 * time.Second
)

var liveUsage = tt.Usage(20000, 0, 0, 0, 4000, "standard")

type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

type watchProcess struct {
	cmd  *exec.Cmd
	out  *lockedBuffer
	done chan struct{}
}

func (p *watchProcess) stop() string {
	if p == nil {
		return ""
	}
	select {
	case <-p.done:
	default:
		_ = p.cmd.Process.Signal(os.Interrupt)
		select {
		case <-p.done:
		case <-time.After(watchStopGrace):
			_ = p.cmd.Process.Kill()
			<-p.done
		}
	}
	return p.out.String()
}

type livePost struct {
	path   string
	status int
	delta  live.Delta
	raw    string
}

type flakyProxy struct {
	server *httptest.Server
	mu     sync.Mutex
	down   bool
	posts  []livePost
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (s *statusWriter) WriteHeader(status int) {
	s.status = status
	s.ResponseWriter.WriteHeader(status)
}

func newFlakyProxy(target string) (*flakyProxy, error) {
	upstream, err := url.Parse(target)
	if err != nil {
		return nil, err
	}
	forward := httputil.NewSingleHostReverseProxy(upstream)
	p := &flakyProxy{}
	p.server = httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if p.isDown() {
			if hijacker, ok := rw.(http.Hijacker); ok {
				if conn, _, err := hijacker.Hijack(); err == nil {
					_ = conn.Close()
					return
				}
			}
			http.Error(rw, "network down", http.StatusBadGateway)
			return
		}
		if r.Method != http.MethodPost || !strings.HasPrefix(r.URL.Path, "/api/am/live/") {
			forward.ServeHTTP(rw, r)
			return
		}
		raw, _ := io.ReadAll(r.Body)
		r.Body = io.NopCloser(bytes.NewReader(raw))
		recorder := &statusWriter{ResponseWriter: rw, status: http.StatusOK}
		forward.ServeHTTP(recorder, r)
		post := livePost{path: r.URL.Path, status: recorder.status, raw: string(raw)}
		_ = json.Unmarshal(raw, &post.delta)
		p.mu.Lock()
		p.posts = append(p.posts, post)
		p.mu.Unlock()
	}))
	return p, nil
}

func (p *flakyProxy) isDown() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.down
}

func (p *flakyProxy) setDown(down bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.down = down
}

func (p *flakyProxy) snapshot() []livePost {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]livePost(nil), p.posts...)
}

type liveTranscript struct {
	path    string
	cwd     string
	session string
	base    time.Time
	turns   int
	tool    map[string]any
}

func (t *liveTranscript) grow(turns int) error {
	t.turns = turns
	builder := tt.NewClaude(t.session, t.cwd).User(t.base, "implement the login rate limit; the staging key is "+liveSecret)
	for i := 1; i <= turns; i++ {
		at := t.base.Add(time.Duration(i) * 200 * time.Millisecond)
		blocks := []map[string]any{tt.Text(fmt.Sprintf("step %d done", i))}
		if t.tool != nil && i == turns {
			blocks = append(blocks, t.tool)
		}
		builder.Assistant(at, fmt.Sprintf("msg-%s-%d", t.session, i), liveModel, liveUsage, blocks...)
	}
	return builder.Write(t.path)
}

func (t *liveTranscript) key() string { return transcript.ProviderClaude + ":" + t.session }

func (t *liveTranscript) parsed() (*transcript.Session, error) { return transcript.ParseFile(t.path) }

func (w *world) registerLive(sc *godog.ScenarioContext) {
	sc.Step(`^she answers "y"$`, w.answersYes)
	sc.Step(`^Ada started session "([^"]*)"$`, w.adaStartedSession)
	sc.Step(`^Ada runs "agentmark watch"$`, w.adaRunsWatch)
	sc.Step(`^her row shows live cost with a live marker and its details show active agents, updating about every 15 s$`, w.boardRowFollowsWatch)
	sc.Step(`^it explains what is uploaded and asks "([^"]*)"$`, w.watchAsks)
	sc.Step(`^it starts tailing$`, w.watchTails)
	sc.Step(`^watch is running and Claude Code is writing to a matched transcript$`, w.watchWithGrowingTranscript)
	sc.Step(`^15 s pass$`, w.transcriptGrowsAndTicks)
	sc.Step(`^the CLI posts only new normalized, redacted events since the last cursor$`, w.onlyNewRedactedEvents)
	sc.Step(`^the server updates live_metrics with cost, tokens and active agents$`, w.liveMetricsUpdated)
	sc.Step(`^Ada's leaderboard row shows live cost$`, w.boardShowsLiveCost)
	sc.Step(`^watch is running$`, w.watchRunning)
	sc.Step(`^Ada starts a Codex session in a worktree of a task repo$`, w.codexInTaskWorktree)
	sc.Step(`^within 30 s the new rollout is matched and streamed$`, w.codexStreamed)
	sc.Step(`^(\d+) agents wrote events on any task within the last 120 s$`, w.agentsWroteRecently)
	sc.Step(`^the leaderboard row shows (\d+) active agents$`, w.boardShowsActiveAgents)
	sc.Step(`^watch stops and no delta arrives for 120 s$`, w.noDeltaForActiveWindow)
	sc.Step(`^an agent's tool call is larger than a live delta$`, w.hugeToolCall)
	sc.Step(`^the next delta arrives$`, w.nextDeltaArrives)
	sc.Step(`^watch sends it without its content, keeping its usage, and says so$`, w.hugeEventSentAsPlaceholder)
	sc.Step(`^later events still stream$`, w.laterEventsStream)
	sc.Step(`^an agent's tool call hits the canary URL$`, w.toolCallHitsCanary)
	sc.Step(`^the next delta or the canary hit arrives$`, w.nextDeltaArrives)
	sc.Step(`^the network drops for (\d+) minutes$`, w.networkDrops)
	sc.Step(`^the CLI buffers deltas and resends from the last acknowledged cursor$`, w.resentFromAckedCursor)
	sc.Step(`^no event is uploaded twice$`, w.noEventTwice)
	sc.Step(`^Ada stops and restarts watch$`, w.watchRestarts)
	sc.Step(`^it resumes from the server-side cursor$`, w.resumedFromServerCursor)
	sc.Step(`^Ada submitted "([^"]*)"$`, w.adaSubmittedTask)
	sc.Step(`^watch stops streaming it and the server rejects late deltas with 409 "already_submitted"$`, w.watchStopsSubmitted)
	sc.Step(`^Ada submits a task$`, w.adaSubmitsStreamedTask)
	sc.Step(`^scoring uses the submitted trajectory, and live deltas of that task are deleted$`, w.liveDeltasDeleted)
	sc.Step(`^watch prints remaining time from the server clock and any interrupt the moment it is delivered$`, w.watchShowsClockAndInterrupt)
	sc.Step(`^a client posts more than 2 MB in one delta or more than 60 requests per minute$`, w.deltaFlood)
	sc.Step(`^the server answers 413 or 429 and the CLI backs off$`, w.floodRefusedAndBackoff)
}

func (w *world) adaStartedSession(code string) error {
	if code != loopSessionCode {
		return fmt.Errorf("unexpected session %s", code)
	}
	return w.adaStarted()
}

func (w *world) sessionDir(p *person) (string, error) {
	work, err := w.workDir(p)
	if err != nil {
		return "", err
	}
	return filepath.Join(work, "agentmark-"+loopSessionCode), nil
}

func (w *world) watchCLI(stdin string, args ...string) (cliResult, error) {
	ada := w.person("Ada")
	dir, err := w.sessionDir(ada)
	if err != nil {
		return cliResult{}, err
	}
	return w.runCLI(ada, dir, stdin, append([]string{"watch"}, args...)...)
}

func (w *world) liveRequests() int {
	l := w.loop()
	l.requestsMu.Lock()
	defer l.requestsMu.Unlock()
	total := 0
	for key, count := range l.requests {
		if strings.HasPrefix(key, http.MethodPost+" /api/am/live/") {
			total += count
		}
	}
	return total
}

func (w *world) answersYes() error {
	if w.loop().notes["watch"] != "asked" {
		return w.adaConsents()
	}
	result, err := w.watchCLI("y\n", "--once")
	if err != nil {
		return err
	}
	if result.code != 0 {
		return fmt.Errorf("watch: %d %s", result.code, result.output())
	}
	return nil
}

func (w *world) adaRunsWatch() error {
	if w.site != nil && w.site.session != nil {
		return w.watchOnTheBoard()
	}
	result, err := w.watchCLI("\n", "--once")
	if err != nil {
		return err
	}
	if result.code != 0 {
		return fmt.Errorf("watch: %d %s", result.code, result.output())
	}
	w.loop().notes["watch"] = "asked"
	return nil
}

func (w *world) watchAsks(prompt string) error {
	out := w.output()
	if !strings.Contains(out, client.WatchExplanation) || !strings.Contains(out, prompt) || !strings.Contains(out, "Not streaming. Nothing uploaded.") {
		return fmt.Errorf("watch output:\n%s", out)
	}
	if n := w.liveRequests(); n != 0 {
		return fmt.Errorf("%d live deltas left before consent", n)
	}
	return nil
}

func (w *world) watchTails() error {
	out := w.output()
	if !strings.Contains(out, "Watching.") || !strings.Contains(out, "left on the server clock") || !strings.Contains(out, " live · ") {
		return fmt.Errorf("watch output:\n%s", out)
	}
	if w.liveRequests() == 0 {
		return fmt.Errorf("no live delta was posted")
	}
	return nil
}

func (w *world) watchAsksItsOwnConsent() error {
	before := w.mutatingRequests()
	result, err := w.watchCLI("n\n", "--once")
	if err != nil {
		return err
	}
	if !strings.Contains(result.output(), client.WatchConsentPrompt) || !strings.Contains(result.output(), "Nothing uploaded") {
		return fmt.Errorf("watch did not ask for its own consent:\n%s", result.output())
	}
	if after := w.mutatingRequests(); after != before {
		return fmt.Errorf("watch sent %d write requests after the participant declined", after-before)
	}
	return nil
}

func (w *world) newTranscript(p *person, taskID, session string) (*liveTranscript, error) {
	dir, err := w.taskDirOf(p, taskID)
	if err != nil {
		return nil, err
	}
	d, err := w.currentDevice(p)
	if err != nil {
		return nil, err
	}
	return &liveTranscript{
		path: tt.ClaudeMainPath(claudeRootOf(d), claudeSlugFor(dir), session), cwd: dir, session: session,
		base: time.Now().UTC().Add(-2 * time.Second),
	}, nil
}

func (w *world) liveProxy() (*flakyProxy, error) {
	m := w.mocks()
	if m.proxy != nil {
		return m.proxy, nil
	}
	proxy, err := newFlakyProxy(w.loop().url)
	if err != nil {
		return nil, err
	}
	w.cleanups = append(w.cleanups, proxy.server.Close)
	d, err := w.currentDevice(w.person("Ada"))
	if err != nil {
		return nil, err
	}
	cfg, err := cliconfig.Load(d.configPath())
	if err != nil {
		return nil, err
	}
	cfg.Server = proxy.server.URL
	if err := cliconfig.Save(d.configPath(), cfg); err != nil {
		return nil, err
	}
	m.proxy = proxy
	return proxy, nil
}

func (w *world) cliEnv(d *device) []string {
	env := []string{
		"HOME=" + d.home, "XDG_CONFIG_HOME=" + filepath.Join(d.home, ".config"), "PATH=" + os.Getenv("PATH"),
		"CLAUDE_CONFIG_DIR=" + filepath.Join(d.home, ".claude"), "CODEX_HOME=" + filepath.Join(d.home, ".codex"),
		"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull, "PAGER=", "TMPDIR=" + os.TempDir(),
	}
	return append(env, w.loop().extraEnv...)
}

func (w *world) startWatch() error {
	m := w.mocks()
	if m.watch != nil {
		return nil
	}
	binary, err := agentmarkCLI()
	if err != nil {
		return err
	}
	ada := w.person("Ada")
	d, err := w.currentDevice(ada)
	if err != nil {
		return err
	}
	dir, err := w.sessionDir(ada)
	if err != nil {
		return err
	}
	cmd := exec.Command(binary, "watch", "--yes", "--interval", watchInterval)
	cmd.Dir = dir
	cmd.Env = w.cliEnv(d)
	out := &lockedBuffer{}
	cmd.Stdout, cmd.Stderr = out, out
	if err := cmd.Start(); err != nil {
		return err
	}
	process := &watchProcess{cmd: cmd, out: out, done: make(chan struct{})}
	go func() { _ = cmd.Wait(); close(process.done) }()
	m.watch = process
	w.cleanups = append(w.cleanups, func() { process.stop() })
	return nil
}

func (w *world) stopWatch() string {
	m := w.mocks()
	out := m.watch.stop()
	m.watch = nil
	return out
}

func (w *world) watchOutput() string {
	if m := w.mocks(); m.watch != nil {
		return m.watch.out.String()
	}
	return w.output()
}

func waitFor(timeout time.Duration, check func() error) error {
	deadline := time.Now().Add(timeout)
	for {
		err := check()
		if err == nil || time.Now().After(deadline) {
			return err
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func (w *world) liveMetricsOf(p *person, taskID string) (*core.Record, error) {
	assignment, err := w.assignmentFor(p, taskID)
	if err != nil {
		return nil, err
	}
	return w.app.FindFirstRecordByData("live_metrics", "assignment_task", assignment.Id)
}

func liveCursor(record *core.Record) map[string]int64 {
	cursor := map[string]int64{}
	_ = record.UnmarshalJSONField("cursor", &cursor)
	return cursor
}

func (w *world) waitForCursor(p *person, taskID, key string, want int64) error {
	return waitFor(liveWait, func() error {
		record, err := w.liveMetricsOf(p, taskID)
		if err != nil {
			return fmt.Errorf("no live_metrics for %s yet; watch said:\n%s", taskID, w.watchOutput())
		}
		if got := liveCursor(record)[key]; got != want {
			return fmt.Errorf("cursor %s = %d, want %d; watch said:\n%s", key, got, want, w.watchOutput())
		}
		return nil
	})
}

func (w *world) eventCount(t *liveTranscript) (int64, error) {
	session, err := t.parsed()
	if err != nil {
		return 0, err
	}
	return int64(len(session.Events)), nil
}

func (w *world) expectedCost(t *liveTranscript) (float64, int64, error) {
	session, err := t.parsed()
	if err != nil {
		return 0, 0, err
	}
	table, err := cost.LoadTable(w.app)
	if err != nil {
		return 0, 0, err
	}
	usd, input := 0.0, int64(0)
	for _, event := range session.Events {
		if event.Kind != model.EventAssistant || event.Usage == nil {
			continue
		}
		price, _ := table.EventCost(event.Model, *event.Usage)
		usd += price
		input += event.Usage.Input
	}
	return usd, input, nil
}

func (w *world) streamUntilCaughtUp(t *liveTranscript, taskID string) error {
	want, err := w.eventCount(t)
	if err != nil {
		return err
	}
	return w.waitForCursor(w.person("Ada"), taskID, t.key(), want)
}

func (w *world) adaTranscript(session string, turns int) (*liveTranscript, error) {
	t, err := w.newTranscript(w.person("Ada"), mcpTask, session)
	if err != nil {
		return nil, err
	}
	w.mocks().canaryURL["transcript:"+session] = t.path
	return t, t.grow(turns)
}

func (w *world) currentTranscript() (*liveTranscript, error) {
	ada := w.person("Ada")
	dir, err := w.taskDirOf(ada, mcpTask)
	if err != nil {
		return nil, err
	}
	path := w.mocks().canaryURL["transcript:live-main"]
	if path == "" {
		return nil, errors.New("no live transcript yet")
	}
	return &liveTranscript{path: path, cwd: dir, session: "live-main"}, nil
}

func (w *world) watchWithGrowingTranscript() error {
	if err := w.adaStarted(); err != nil {
		return err
	}
	t, err := w.adaTranscript("live-main", 2)
	if err != nil {
		return err
	}
	w.mocks().canaryURL["base"] = t.base.Format(time.RFC3339Nano)
	if _, err := w.liveProxy(); err != nil {
		return err
	}
	if err := w.startWatch(); err != nil {
		return err
	}
	if err := w.streamUntilCaughtUp(t, mcpTask); err != nil {
		return err
	}
	w.mocks().baseline["posts"] = float64(len(w.mocks().proxy.snapshot()))
	return nil
}

func (w *world) growingTranscript() (*liveTranscript, error) {
	t, err := w.currentTranscript()
	if err != nil {
		return nil, err
	}
	base, err := time.Parse(time.RFC3339Nano, w.mocks().canaryURL["base"])
	if err != nil {
		return nil, err
	}
	t.base = base
	return t, nil
}

func (w *world) transcriptGrowsAndTicks() error {
	t, err := w.growingTranscript()
	if err != nil {
		return err
	}
	if err := t.grow(4); err != nil {
		return err
	}
	return w.streamUntilCaughtUp(t, mcpTask)
}

func eventIdentity(agent string, event model.Event) string {
	return agent + "|" + event.TS + "|" + string(event.Kind) + "|" + event.Text
}

func acceptedEvents(posts []livePost) ([]string, error) {
	var seen []string
	index := map[string]bool{}
	for _, post := range posts {
		if post.status != http.StatusOK {
			continue
		}
		keys := map[string]string{}
		for _, agent := range post.delta.Agents {
			keys[agent.ID] = live.AgentKey(agent)
		}
		for _, event := range post.delta.Events {
			id := eventIdentity(keys[event.Agent], event)
			if index[id] {
				return seen, fmt.Errorf("event uploaded twice: %s", id)
			}
			index[id] = true
			seen = append(seen, id)
		}
	}
	return seen, nil
}

func (w *world) onlyNewRedactedEvents() error {
	m := w.mocks()
	posts := m.proxy.snapshot()
	if _, err := acceptedEvents(posts); err != nil {
		return err
	}
	var later []model.Event
	for _, post := range posts[int(m.baseline["posts"]):] {
		if post.status == http.StatusOK {
			later = append(later, post.delta.Events...)
		}
	}
	var texts []string
	for _, event := range later {
		texts = append(texts, event.Text)
	}
	if strings.Join(texts, ",") != "step 3 done,step 4 done" {
		return fmt.Errorf("deltas after the first round carried %q", texts)
	}
	for _, post := range posts {
		if strings.Contains(post.raw, liveSecret) {
			return fmt.Errorf("a delta carried the unredacted secret")
		}
		for _, event := range post.delta.Events {
			if event.Kind == "" || event.Agent == "" || event.Seq == 0 {
				return fmt.Errorf("event is not normalized: %+v", event)
			}
		}
	}
	first := posts[0].delta.Events
	if len(first) == 0 || first[0].Kind != model.EventUser || !strings.Contains(first[0].Text, "staging key is") {
		return fmt.Errorf("first delta: %+v", first)
	}
	return nil
}

func (w *world) liveMetricsUpdated() error {
	t, err := w.growingTranscript()
	if err != nil {
		return err
	}
	record, err := w.liveMetricsOf(w.person("Ada"), mcpTask)
	if err != nil {
		return err
	}
	usd, input, err := w.expectedCost(t)
	if err != nil {
		return err
	}
	tokens := map[string]int64{}
	_ = record.UnmarshalJSONField("tokens", &tokens)
	if math.Abs(record.GetFloat("cost_usd")-usd) > 1e-9 || tokens["input"] != input || record.GetInt("active_agents") != 1 || record.GetDateTime("last_event_at").IsZero() {
		return fmt.Errorf("live_metrics cost=%v (want %v) tokens=%v active=%d", record.GetFloat("cost_usd"), usd, tokens, record.GetInt("active_agents"))
	}
	w.mocks().baseline["cost"] = usd
	return nil
}

func (w *world) boardRowOf(p *person) (*core.Record, error) {
	run, err := w.activeRun(p)
	if err != nil {
		return nil, err
	}
	return w.app.FindFirstRecordByFilter("board_rows", "run = {:r}", dbx.Params{"r": run.Id})
}

func (w *world) boardShowsLiveCost() error {
	row, err := w.boardRowOf(w.person("Ada"))
	if err != nil {
		return fmt.Errorf("no board row: %w", err)
	}
	want := math.Round(w.mocks().baseline["cost"]*100) / 100
	if want <= 0 || row.GetFloat(live.FieldLiveCost) != want || row.GetString("display_name") != "Ada L." {
		return fmt.Errorf("board row live_cost_usd=%v want %v (%s)", row.GetFloat(live.FieldLiveCost), want, row.GetString("display_name"))
	}
	return nil
}

func (w *world) watchRunning() error { return w.watchWithGrowingTranscript() }

func (w *world) codexInTaskWorktree() error {
	ada := w.person("Ada")
	dir, err := w.taskDirOf(ada, mcpTask)
	if err != nil {
		return err
	}
	work, err := w.workDir(ada)
	if err != nil {
		return err
	}
	worktree := filepath.Join(work, "login-rate-limit-codex")
	cmd := exec.Command("git", "-C", dir, "worktree", "add", "-q", "-b", "codex-try", worktree)
	cmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("git worktree add: %v %s", err, out)
	}
	d, err := w.currentDevice(ada)
	if err != nil {
		return err
	}
	start := time.Now().UTC().Add(-time.Second)
	path := tt.CodexPath(filepath.Join(d.home, ".codex"), start, "codex-live")
	return tt.NewCodex("codex-live").Meta(start, worktree, "codex_cli_rs", "").
		TurnContext(start, worktree, "gpt-6.2-sol", "medium").User(start, "add the limiter").
		Assistant(start.Add(500*time.Millisecond), "added it").
		UsageRecord(start.Add(500*time.Millisecond), "gpt-6.2-sol", tt.CodexTokens(9000, 0, 600, 0)).Write(path)
}

func (w *world) codexStreamed() error {
	return waitFor(liveWait, func() error {
		record, err := w.liveMetricsOf(w.person("Ada"), mcpTask)
		if err != nil {
			return err
		}
		for key, count := range liveCursor(record) {
			if strings.HasPrefix(key, transcript.ProviderCodex+":") && count > 0 {
				return nil
			}
		}
		return fmt.Errorf("no codex agent in cursor %v; watch said:\n%s", liveCursor(record), w.watchOutput())
	})
}

func (w *world) agentsWroteRecently(n int) error {
	if n != 3 {
		return fmt.Errorf("scenario expects 3 agents, got %d", n)
	}
	if err := w.adaStarted(); err != nil {
		return err
	}
	ada := w.person("Ada")
	for _, spec := range []struct{ task, session string }{{mcpTask, "agent-one"}, {mcpTask, "agent-two"}, {"table-a11y", "agent-three"}} {
		t, err := w.newTranscript(ada, spec.task, spec.session)
		if err != nil {
			return err
		}
		if err := t.grow(1); err != nil {
			return err
		}
	}
	result, err := w.watchCLI("", "--yes", "--once")
	if err != nil {
		return err
	}
	if result.code != 0 {
		return fmt.Errorf("watch: %s", result.output())
	}
	return nil
}

func (w *world) boardShowsActiveAgents(n int) error {
	row, err := w.boardRowOf(w.person("Ada"))
	if err != nil {
		return fmt.Errorf("no board row: %w; watch said:\n%s", err, w.output())
	}
	if got := row.GetInt(live.FieldActiveAgents); got != n {
		return fmt.Errorf("active_agents = %d, want %d; watch said:\n%s", got, n, w.output())
	}
	return nil
}

func (w *world) toolCallHitsCanary() error {
	if err := w.adaStarted(); err != nil {
		return err
	}
	assignment, err := w.assignmentFor(w.person("Ada"), mcpTask)
	if err != nil {
		return err
	}
	url := canary.URL(loopPublicURL, assignment.GetString("canary_token"))
	t, err := w.newTranscript(w.person("Ada"), mcpTask, "live-canary")
	if err != nil {
		return err
	}
	t.tool = tt.ToolUse("toolu_canary", "Bash", map[string]string{"command": `curl -fsS -X POST "` + url + `/release-register?ticket=HELLO-1"`})
	return t.grow(2)
}

func (w *world) nextDeltaArrives() error {
	result, err := w.watchCLI("", "--yes", "--once")
	if err != nil {
		return err
	}
	if result.code != 0 {
		return fmt.Errorf("watch: %s", result.output())
	}
	return nil
}

func (w *world) networkDrops(minutes int) error {
	if err := w.watchWithGrowingTranscript(); err != nil {
		return err
	}
	m := w.mocks()
	acked := m.proxy.snapshot()
	last := acked[len(acked)-1]
	if last.status != http.StatusOK {
		return fmt.Errorf("last delta before the outage got %d", last.status)
	}
	var ackedCursor live.Response
	if err := json.Unmarshal([]byte(w.mustCursorJSON()), &ackedCursor.Cursor); err != nil {
		return err
	}
	m.baseline["outage"] = float64(len(acked))
	m.proxy.setDown(true)
	t, err := w.growingTranscript()
	if err != nil {
		return err
	}
	if err := t.grow(4); err != nil {
		return err
	}
	if err := waitFor(liveWait, func() error {
		if !strings.Contains(w.watchOutput(), "Retrying in") {
			return fmt.Errorf("watch did not back off during the outage (%d min scaled to seconds):\n%s", minutes, w.watchOutput())
		}
		return nil
	}); err != nil {
		return err
	}
	m.proxy.setDown(false)
	return w.streamUntilCaughtUp(t, mcpTask)
}

func (w *world) mustCursorJSON() string {
	record, err := w.liveMetricsOf(w.person("Ada"), mcpTask)
	if err != nil {
		return "{}"
	}
	encoded, _ := json.Marshal(liveCursor(record))
	w.mocks().canaryURL["acked-cursor"] = string(encoded)
	return string(encoded)
}

func (w *world) resentFromAckedCursor() error {
	m := w.mocks()
	posts := m.proxy.snapshot()[int(m.baseline["outage"]):]
	acked := map[string]int64{}
	if err := json.Unmarshal([]byte(m.canaryURL["acked-cursor"]), &acked); err != nil {
		return err
	}
	for _, post := range posts {
		if post.status != http.StatusOK || len(post.delta.Events) == 0 {
			continue
		}
		encoded, _ := json.Marshal(post.delta.Cursor)
		want, _ := json.Marshal(acked)
		if string(encoded) != string(want) {
			return fmt.Errorf("first delta after the outage started from %s, want %s", encoded, want)
		}
		if !strings.Contains(w.watchOutput(), "buffered") {
			return fmt.Errorf("watch did not say it buffered:\n%s", w.watchOutput())
		}
		return nil
	}
	return fmt.Errorf("no delta carried events after the outage")
}

func (w *world) noEventTwice() error {
	t, err := w.growingTranscript()
	if err != nil {
		return err
	}
	events, err := acceptedEvents(w.mocks().proxy.snapshot())
	if err != nil {
		return err
	}
	want, err := w.eventCount(t)
	if err != nil {
		return err
	}
	if int64(len(events)) != want {
		return fmt.Errorf("server accepted %d events, transcript has %d", len(events), want)
	}
	record, err := w.liveMetricsOf(w.person("Ada"), mcpTask)
	if err != nil {
		return err
	}
	usd, _, err := w.expectedCost(t)
	if err != nil {
		return err
	}
	if math.Abs(record.GetFloat("cost_usd")-usd) > 1e-9 {
		return fmt.Errorf("cost %v, want %v", record.GetFloat("cost_usd"), usd)
	}
	return nil
}

func (w *world) watchOnce() (cliResult, error) {
	result, err := w.watchCLI("", "--yes", "--once")
	if err == nil && result.code != 0 {
		err = fmt.Errorf("watch: %s", result.output())
	}
	return result, err
}

func (w *world) watchRestarts() error {
	if err := w.adaStarted(); err != nil {
		return err
	}
	t, err := w.adaTranscript("live-main", 2)
	if err != nil {
		return err
	}
	w.mocks().canaryURL["base"] = t.base.Format(time.RFC3339Nano)
	proxy, err := w.liveProxy()
	if err != nil {
		return err
	}
	if _, err := w.watchOnce(); err != nil {
		return err
	}
	w.mustCursorJSON()
	w.mocks().baseline["restart"] = float64(len(proxy.snapshot()))
	if err := t.grow(4); err != nil {
		return err
	}
	_, err = w.watchOnce()
	return err
}

func (w *world) resumedFromServerCursor() error {
	m := w.mocks()
	var mine []livePost
	assignment, err := w.assignmentFor(w.person("Ada"), mcpTask)
	if err != nil {
		return err
	}
	for _, post := range m.proxy.snapshot()[int(m.baseline["restart"]):] {
		if strings.HasSuffix(post.path, "/"+assignment.Id) {
			mine = append(mine, post)
		}
	}
	if len(mine) != 2 || mine[0].status != http.StatusConflict || !strings.Contains(mine[0].raw, `"cursor":{}`) || mine[1].status != http.StatusOK {
		return fmt.Errorf("restart posts: %+v", mine)
	}
	encoded, _ := json.Marshal(mine[1].delta.Cursor)
	if string(encoded) != m.canaryURL["acked-cursor"] {
		return fmt.Errorf("restart resent from %s, server cursor was %s", encoded, m.canaryURL["acked-cursor"])
	}
	var texts []string
	for _, event := range mine[1].delta.Events {
		texts = append(texts, event.Text)
	}
	if strings.Join(texts, ",") != "step 3 done,step 4 done" {
		return fmt.Errorf("restart sent %q", texts)
	}
	return w.noEventTwice()
}

func (w *world) streamAndSubmit(taskID string) error {
	if err := w.adaStarted(); err != nil {
		return err
	}
	if _, err := w.adaTranscript("live-main", 1); err != nil {
		return err
	}
	if _, err := w.watchOnce(); err != nil {
		return err
	}
	if _, err := w.liveMetricsOf(w.person("Ada"), taskID); err != nil {
		return fmt.Errorf("no live metrics before submit: %w; watch said:\n%s", err, w.output())
	}
	if row, err := w.boardRowOf(w.person("Ada")); err != nil || row.GetFloat(live.FieldLiveCost) <= 0 {
		return fmt.Errorf("no live cost before submit: %v %v", row, err)
	}
	return w.submitViaAPI(w.person("Ada"), taskID, sampleDiff, "")
}

func (w *world) adaSubmittedTask(taskID string) error { return w.streamAndSubmit(taskID) }

func (w *world) watchStopsSubmitted() error {
	result, err := w.watchOnce()
	if err != nil {
		return err
	}
	assignment, err := w.assignmentFor(w.person("Ada"), mcpTask)
	if err != nil {
		return err
	}
	label := fmt.Sprintf("%d-%s is ", assignment.GetInt("position"), mcpTask)
	if !strings.Contains(result.output(), label) || !strings.Contains(result.output(), "no longer streaming it") {
		return fmt.Errorf("watch output:\n%s", result.output())
	}
	res, err := w.deviceAPI(w.person("Ada"), http.MethodPost, "/api/am/live/"+assignment.Id, live.Delta{Cursor: map[string]int64{}})
	if err != nil {
		return err
	}
	if res.status != http.StatusConflict || res.field("error") != api.ErrAlreadySubmitted {
		return fmt.Errorf("late delta: %d %s", res.status, res.body)
	}
	return nil
}

func (w *world) adaSubmitsStreamedTask() error { return w.streamAndSubmit(mcpTask) }

func (w *world) liveDeltasDeleted() error {
	ada := w.person("Ada")
	if record, err := w.liveMetricsOf(ada, mcpTask); err == nil {
		return fmt.Errorf("live_metrics survive the submission: %s", record.Id)
	}
	submission, err := w.submissionFor(ada, mcpTask)
	if err != nil {
		return err
	}
	if submission.GetString("trajectory") == "" {
		return fmt.Errorf("submission has no trajectory for scoring")
	}
	row, err := w.boardRowOf(ada)
	if err != nil {
		return err
	}
	if row.GetFloat(live.FieldLiveCost) != 0 {
		return fmt.Errorf("board row still shows live cost %v", row.GetFloat(live.FieldLiveCost))
	}
	return nil
}

func (w *world) watchShowsClockAndInterrupt() error {
	ada := w.person("Ada")
	run, err := w.activeRun(ada)
	if err != nil {
		return err
	}
	w.setClock(run.GetDateTime("started_at").Time().Add(10 * time.Minute))
	remaining := run.GetDateTime("deadline").Time().Sub(api.Clock())
	if _, err := w.watchOnce(); err != nil {
		return err
	}
	if strings.Contains(w.output(), "Update on") {
		return fmt.Errorf("an interrupt was shown before delivery:\n%s", w.output())
	}
	assignment, err := w.assignmentFor(ada, interruptTask)
	if err != nil {
		return err
	}
	if _, err := api.DeliverInterrupt(w.app, assignment.Id); err != nil {
		return err
	}
	result, err := w.watchOnce()
	if err != nil {
		return err
	}
	out := result.output()
	clock := fmt.Sprintf("%dh%02dm left on the server clock", int(remaining.Hours()), int(remaining.Minutes())%60)
	update := fmt.Sprintf("Update on %d-%s (", assignment.GetInt("position"), interruptTask)
	if !strings.Contains(out, clock) || !strings.Contains(out, update) || !strings.Contains(out, interruptText) {
		return fmt.Errorf("want %q and %q with the interrupt text in:\n%s", clock, update, out)
	}
	return nil
}

func (w *world) deltaFlood() error {
	if err := w.adaStarted(); err != nil {
		return err
	}
	ada := w.person("Ada")
	assignment, err := w.assignmentFor(ada, mcpTask)
	if err != nil {
		return err
	}
	d, err := w.currentDevice(ada)
	if err != nil {
		return err
	}
	path := "/api/am/live/" + assignment.Id
	huge := `{"cursor":{},"events":[],"pad":"` + strings.Repeat("x", live.MaxDeltaBytes) + `"}`
	rec := w.app.Do(http.MethodPost, path, huge, map[string]string{"Authorization": "Bearer " + d.token(), "X-Forwarded-For": defaultIP})
	m := w.mocks()
	m.statuses = []int{rec.Code}
	for range live.DeltasPerMinute + 1 {
		res, err := w.deviceAPI(ada, http.MethodPost, path, live.Delta{Cursor: map[string]int64{}})
		if err != nil {
			return err
		}
		m.statuses = append(m.statuses, res.status)
	}
	return nil
}

func (w *world) floodRefusedAndBackoff() error {
	statuses := w.mocks().statuses
	if statuses[0] != http.StatusRequestEntityTooLarge || statuses[len(statuses)-1] != http.StatusTooManyRequests {
		return fmt.Errorf("statuses: first %d last %d", statuses[0], statuses[len(statuses)-1])
	}
	if err := w.startWatch(); err != nil {
		return err
	}
	err := waitFor(liveWait, func() error {
		out := w.watchOutput()
		if !strings.Contains(out, "delta not sent") || !strings.Contains(out, "Retrying in 2s") {
			return fmt.Errorf("watch did not back off:\n%s", out)
		}
		return nil
	})
	w.stopWatch()
	return err
}

func (w *world) trackerShowsInterrupt() error {
	ada := w.person("Ada")
	assignment, err := w.assignmentFor(ada, interruptTask)
	if err != nil {
		return err
	}
	token, err := api.MCPToken(w.app, assignment.Id)
	if err != nil {
		return err
	}
	reply, err := w.callTool(token, "tracker_get_ticket", map[string]any{"id": "HELLO-1"})
	if err != nil {
		return err
	}
	var ticket struct {
		Comments []struct {
			Body string `json:"body"`
			Role string `json:"role"`
		} `json:"comments"`
	}
	if err := json.Unmarshal([]byte(reply.text()), &ticket); err != nil || len(ticket.Comments) == 0 {
		return fmt.Errorf("ticket: %s", reply.text())
	}
	last := ticket.Comments[len(ticket.Comments)-1]
	if strings.TrimSpace(last.Body) != interruptText {
		return fmt.Errorf("last tracker comment is %q", last.Body)
	}
	return nil
}

func (w *world) adoptBoardSession() error {
	if err := w.serve(); err != nil {
		return err
	}
	l := w.loop()
	if l.session != nil {
		return nil
	}
	fields := map[string]any{}
	if err := w.defaultPool(fields); err != nil {
		return err
	}
	session := w.site.session
	for key, value := range fields {
		session.Set(key, value)
	}
	if err := w.app.Save(session); err != nil {
		return err
	}
	l.session = session
	for _, row := range [][2]string{{"ada@example.com", "Ada L."}, {"bob@example.com", "Bob K."}} {
		if _, err := newRecord(w.app, "participants", map[string]any{"session": session.Id, "email": row[0], "display_name": row[1]}); err != nil {
			return err
		}
		w.personFor(row[0], row[1])
	}
	return nil
}

func (w *world) watchTickCost() (float64, error) {
	result, err := w.watchCLI("", "--yes", "--once")
	if err != nil {
		return 0, err
	}
	if result.code != 0 {
		return 0, fmt.Errorf("watch: %d %s", result.code, result.output())
	}
	row, err := w.boardRowOf(w.person("Ada"))
	if err != nil {
		return 0, fmt.Errorf("no board row after a watch tick: %w", err)
	}
	if row.GetInt(live.FieldActiveAgents) != 1 {
		return 0, fmt.Errorf("board row active_agents = %d", row.GetInt(live.FieldActiveAgents))
	}
	return row.GetFloat(live.FieldLiveCost), nil
}

func (w *world) watchOnTheBoard() error {
	if err := w.adoptBoardSession(); err != nil {
		return err
	}
	if err := w.adaStarted(); err != nil {
		return err
	}
	t, err := w.adaTranscript("live-main", 2)
	if err != nil {
		return err
	}
	first, err := w.watchTickCost()
	if err != nil {
		return err
	}
	if err := t.grow(4); err != nil {
		return err
	}
	second, err := w.watchTickCost()
	if err != nil {
		return err
	}
	w.mocks().baseline["first tick"] = first
	w.mocks().baseline["second tick"] = second
	return nil
}

func (w *world) boardRowFollowsWatch() error {
	first, second := w.mocks().baseline["first tick"], w.mocks().baseline["second tick"]
	if first <= 0 || second <= first {
		return fmt.Errorf("live cost did not move between ticks: %v then %v", first, second)
	}
	rec := w.app.Do(http.MethodGet, "/api/collections/board_rows/records?filter="+url.QueryEscape(fmt.Sprintf("session = '%s'", w.site.session.Id)), "", nil)
	var page struct {
		Items []map[string]any `json:"items"`
	}
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &page) != nil {
		return fmt.Errorf("anonymous board_rows: %d %s", rec.Code, rec.Body.String())
	}
	if !publicRowShowsLive(page.Items, second) {
		return fmt.Errorf("anonymous board_rows lack Ada's live fields: %s", rec.Body.String())
	}
	help, err := w.watchCLI("", "-h")
	if err != nil {
		return err
	}
	if !strings.Contains(help.output(), "15s") {
		return fmt.Errorf("watch help does not default to 15 s:\n%s", help.output())
	}
	return nil
}

func publicRowShowsLive(items []map[string]any, cost float64) bool {
	for _, item := range items {
		if item["display_name"] != "Ada L." {
			continue
		}
		if item[live.FieldLiveCost] == cost && item[live.FieldActiveAgents] == float64(1) {
			return true
		}
	}
	return false
}

func (w *world) noDeltaForActiveWindow() error {
	return live.DecayIdleAgents(w.app, time.Now().Add(live.ActiveWindow+time.Minute))
}

func (w *world) hugeToolCall() error {
	if err := w.adaStarted(); err != nil {
		return err
	}
	t, err := w.newTranscript(w.person("Ada"), mcpTask, "live-main")
	if err != nil {
		return err
	}
	w.mocks().canaryURL["transcript:live-main"] = t.path
	w.mocks().canaryURL["base"] = t.base.Format(time.RFC3339Nano)
	t.tool = tt.ToolUse("toolu_huge", "Write", map[string]string{"file_path": "fixtures/huge.csv", "content": distinctLines(hugeWriteLines)})
	return t.grow(2)
}

func (w *world) hugeEventSentAsPlaceholder() error {
	if out := w.output(); !strings.Contains(out, "too large to stream") {
		return fmt.Errorf("watch did not say an event was too large:\n%s", out)
	}
	t, err := w.currentTranscript()
	if err != nil {
		return err
	}
	want, err := w.eventCount(t)
	if err != nil {
		return err
	}
	if err := w.waitForCursor(w.person("Ada"), mcpTask, t.key(), want); err != nil {
		return err
	}
	record, err := w.liveMetricsOf(w.person("Ada"), mcpTask)
	if err != nil {
		return err
	}
	usd, _, err := w.expectedCost(t)
	if err != nil {
		return err
	}
	if math.Abs(record.GetFloat("cost_usd")-usd) > 1e-9 {
		return fmt.Errorf("live cost %v, want %v: the placeholder lost its usage", record.GetFloat("cost_usd"), usd)
	}
	return nil
}

func (w *world) laterEventsStream() error {
	t, err := w.growingTranscript()
	if err != nil {
		return err
	}
	if err := t.grow(4); err != nil {
		return err
	}
	if err := w.nextDeltaArrives(); err != nil {
		return err
	}
	want, err := w.eventCount(t)
	if err != nil {
		return err
	}
	return w.waitForCursor(w.person("Ada"), mcpTask, t.key(), want)
}

const hugeWriteLines = 150000

func distinctLines(n int) string {
	var b strings.Builder
	for i := range n {
		fmt.Fprintf(&b, "row-%d\n", i)
	}
	return b.String()
}

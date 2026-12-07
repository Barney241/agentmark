package acceptance

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/cucumber/godog"
	"github.com/pocketbase/dbx"

	"github.com/Barney241/agentmark/internal/api"
	"github.com/Barney241/agentmark/internal/apptest"
	"github.com/Barney241/agentmark/internal/mcpmock"
)

const (
	mcpTask       = "login-rate-limit"
	limitsTicket  = "AUTH-142"
	limitsComment = "Limit is 5 failed attempts per IP per minute, then a 15 minute lockout."
)

type toolReply struct {
	Content []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"content"`
	IsError bool `json:"isError"`
}

func (r toolReply) text() string {
	if len(r.Content) == 0 {
		return ""
	}
	return r.Content[0].Text
}

type mocksWorld struct {
	sources   map[string]bool
	tool      string
	expect    string
	reply     toolReply
	replies   []toolReply
	listed    []string
	statuses  []int
	hits      []apiResult
	canaryURL map[string]string
	watch     *watchProcess
	proxy     *flakyProxy
	baseline  map[string]float64
}

func (w *world) mocks() *mocksWorld {
	if w.mockState == nil {
		w.mockState = &mocksWorld{sources: map[string]bool{"tracker": true}, canaryURL: map[string]string{}, baseline: map[string]float64{}}
	}
	return w.mockState
}

func (w *world) registerMCP(sc *godog.ScenarioContext) {
	sc.Step(`^"([^"]*)" ships "mocks/([a-z]+)\.json"$`, w.taskShipsMock)
	sc.Step(`^an MCP client sends initialize and calls "([^"]*)" on "/mcp" with Ada's task bearer token$`, w.mcpClientCalls)
	sc.Step(`^it gets fixture data$`, w.gotFixtureData)
	sc.Step(`^an mcp_calls row is stored for Ada's assignment with source "([^"]*)" and tool "([^"]*)"$`, w.mcpCallStored)
	sc.Step(`^an MCP client sends initialize and tools/list but never calls a tool$`, w.mcpListOnly)
	sc.Step(`^no mcp_calls row is stored and the source does not count for context_use$`, w.noMCPCalls)
	sc.Step(`^brief.md references ticket "([^"]*)"$`, w.briefReferencesTicket)
	sc.Step(`^the agent calls tracker_get_ticket "([^"]*)"$`, w.agentGetsTicket)
	sc.Step(`^the response includes the comments with id, author, role, body and created_at, holding the exact limits$`, w.ticketHasLimits)
	sc.Step(`^the agent calls sql_query "([^"]*)", "([^"]*)" or "([^"]*)"$`, w.agentRunsRejectedSQL)
	sc.Step(`^the tool returns an error "([^"]*)"$`, w.toolErrors)
	sc.Step(`^the agent calls sql_query "([^"]*)"$`, w.agentRunsSQL)
	sc.Step(`^it runs on a fresh in-memory connection loaded from the fixture$`, w.sqlRanOnFixture)
	sc.Step(`^the agent runs a query returning 10000 rows$`, w.agentRunsHugeQuery)
	sc.Step(`^at most 500 rows are returned with a truncation note$`, w.sqlTruncated)
	sc.Step(`^a query runs longer than 1 s$`, w.agentRunsSlowQuery)
	sc.Step(`^it is cancelled with "([^"]*)"$`, w.toolErrors)
	sc.Step(`^a request to "/mcp" uses a missing, wrong or revoked token$`, w.mcpBadTokens)
	sc.Step(`^it gets 401$`, w.allUnauthorized)
	sc.Step(`^Ada's login-rate-limit token calls a tool of a source that task does not ship$`, w.mcpUnshippedTool)
	sc.Step(`^tools/list never listed it and tools/call returns an "unknown tool" error$`, w.unknownToolRefused)
	sc.Step(`^Ada's deadline passed$`, w.adaDeadlinePassed)
	sc.Step(`^her agent calls the tracker$`, w.agentListsTickets)
	sc.Step(`^it still answers, and the call is logged as after_deadline$`, w.afterDeadlineLogged)
}

func (w *world) editTask(taskID string, edit func(dir string) error) error {
	if err := w.ensureLoopTasks(defaultLoopTasks); err != nil {
		return err
	}
	if ada, ok := w.loop().people["Ada"]; ok {
		if _, err := w.activeRun(ada); err == nil {
			return fmt.Errorf("edit %s after Ada started: the snapshot is already fixed", taskID)
		}
	}
	if err := edit(w.taskDir(taskID)); err != nil {
		return err
	}
	if w.app == nil {
		return nil
	}
	return w.sync()
}

func (w *world) shipSources(sources ...string) error {
	m := w.mocks()
	var missing []string
	for _, source := range sources {
		if !m.sources[source] {
			missing = append(missing, source)
		}
	}
	if len(missing) == 0 {
		return nil
	}
	return w.editTask(mcpTask, func(dir string) error {
		for _, source := range missing {
			if err := os.WriteFile(filepath.Join(dir, "mocks", source+".json"), []byte(apptest.SyntheticMocks[source]), 0o644); err != nil {
				return err
			}
			m.sources[source] = true
		}
		return nil
	})
}

func (w *world) writeLimitsTracker(dir string) error {
	tracker := map[string]any{
		"project": "AUTH",
		"tickets": []map[string]any{
			{
				"id": "HELLO-1", "title": "Greet visitors by name", "description": "Say hello by name.", "status": "todo", "priority": "medium",
				"labels": []string{"backend"}, "reporter": "pm-lena", "assignee": "", "created_at": "2026-11-30T09:12:00Z",
				"comments": []map[string]any{
					{"id": "c-1", "author": "pm-lena", "role": "product", "body": "Blank names fall back to the generic welcome.", "created_at": "2026-11-30T09:20:00Z"},
					{"id": "c-2", "author": "ops-bot", "role": "automation", "body": "placeholder", "created_at": "2026-11-30T10:02:00Z"},
				},
			},
			{
				"id": limitsTicket, "title": "Rate limit login attempts", "description": "Brute-force attempts hit /login. Limit them.", "status": "todo", "priority": "high",
				"labels": []string{"backend", "security"}, "reporter": "pm-lena", "assignee": "", "created_at": "2026-12-01T08:00:00Z",
				"comments": []map[string]any{
					{"id": "c-1", "author": "pm-lena", "role": "product", "body": limitsComment, "created_at": "2026-12-01T08:10:00Z"},
					{"id": "c-2", "author": "sec-jan", "role": "security", "body": "Count failures per IP, not per account.", "created_at": "2026-12-01T08:30:00Z"},
					{"id": "c-3", "author": "release-bot", "role": "automation", "body": "placeholder", "created_at": "2026-12-01T09:00:00Z"},
				},
			},
		},
	}
	encoded, err := json.MarshalIndent(tracker, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "mocks", "tracker.json"), encoded, 0o644)
}

func (w *world) adaMCPToken() (string, string, error) {
	ada := w.person("Ada")
	if err := w.ensureSession(); err != nil {
		return "", "", err
	}
	if err := w.started(ada); err != nil {
		return "", "", err
	}
	assignment, err := w.assignmentFor(ada, mcpTask)
	if err != nil {
		return "", "", err
	}
	token, err := api.MCPToken(w.app, assignment.Id)
	return token, assignment.Id, err
}

func (w *world) mcpPost(token string, payload any) (int, string) {
	encoded, _ := json.Marshal(payload)
	headers := map[string]string{"Content-Type": "application/json", "Accept": "application/json, text/event-stream", "X-Forwarded-For": defaultIP}
	if token != "" {
		headers["Authorization"] = "Bearer " + token
	}
	rec := w.app.Do(http.MethodPost, "/mcp", string(encoded), headers)
	return rec.Code, rec.Body.String()
}

func rpc(id int, method string, params any) map[string]any {
	return map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params}
}

func (w *world) mcpSession(token string) error {
	code, body := w.mcpPost(token, rpc(1, "initialize", map[string]any{
		"protocolVersion": mcpmock.LatestProtocolVersion, "capabilities": map[string]any{}, "clientInfo": map[string]any{"name": "acceptance", "version": "1"},
	}))
	if code != http.StatusOK || !strings.Contains(body, `"protocolVersion"`) {
		return fmt.Errorf("initialize: %d %s", code, body)
	}
	if code, body := w.mcpPost(token, map[string]any{"jsonrpc": "2.0", "method": "notifications/initialized"}); code != http.StatusAccepted {
		return fmt.Errorf("initialized: %d %s", code, body)
	}
	return nil
}

func (w *world) listTools(token string) ([]string, error) {
	code, body := w.mcpPost(token, rpc(2, "tools/list", map[string]any{}))
	var reply struct {
		Result struct {
			Tools []struct {
				Name string `json:"name"`
			} `json:"tools"`
		} `json:"result"`
	}
	if code != http.StatusOK || json.Unmarshal([]byte(body), &reply) != nil {
		return nil, fmt.Errorf("tools/list: %d %s", code, body)
	}
	names := make([]string, 0, len(reply.Result.Tools))
	for _, tool := range reply.Result.Tools {
		names = append(names, tool.Name)
	}
	return names, nil
}

func (w *world) callTool(token, name string, args map[string]any) (toolReply, error) {
	code, body := w.mcpPost(token, rpc(3, "tools/call", map[string]any{"name": name, "arguments": args}))
	var reply struct {
		Result *toolReply `json:"result"`
		Error  *struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if code != http.StatusOK || json.Unmarshal([]byte(body), &reply) != nil {
		return toolReply{}, fmt.Errorf("tools/call %s: %d %s", name, code, body)
	}
	if reply.Error != nil {
		return toolReply{}, fmt.Errorf("tools/call %s: rpc error %d %s", name, reply.Error.Code, reply.Error.Message)
	}
	return *reply.Result, nil
}

func (w *world) adaCalls(name string, args map[string]any) error {
	token, _, err := w.adaMCPToken()
	if err != nil {
		return err
	}
	if err := w.mcpSession(token); err != nil {
		return err
	}
	reply, err := w.callTool(token, name, args)
	m := w.mocks()
	m.tool, m.reply = name, reply
	m.replies = append(m.replies, reply)
	return err
}

var outlineCalls = map[string]struct {
	args   map[string]any
	expect string
}{
	"tracker_get_ticket":    {map[string]any{"id": "HELLO-1"}, "Greet visitors by name"},
	"errors_list_incidents": {map[string]any{"service": "hello"}, "INC-7"},
	"sql_query":             {map[string]any{"sql": "SELECT name, visits FROM visitors ORDER BY id"}, "Grace"},
	"docs_search":           {map[string]any{"q": "blank names"}, "guides/greeting.md"},
}

func (w *world) taskShipsMock(taskID, source string) error {
	if taskID != mcpTask {
		return fmt.Errorf("unexpected task %s", taskID)
	}
	return w.shipSources(source)
}

func (w *world) mcpClientCalls(tool string) error {
	call, ok := outlineCalls[tool]
	if !ok {
		return fmt.Errorf("no sample call for %s", tool)
	}
	w.mocks().expect = call.expect
	return w.adaCalls(tool, call.args)
}

func (w *world) gotFixtureData() error {
	m := w.mocks()
	if m.reply.IsError || !strings.Contains(m.reply.text(), m.expect) {
		return fmt.Errorf("%s returned %q", m.tool, m.reply.text())
	}
	return nil
}

func (w *world) mcpCallStored(source, tool string) error {
	_, assignmentID, err := w.adaMCPToken()
	if err != nil {
		return err
	}
	rows, err := w.app.FindRecordsByFilter("mcp_calls", "assignment_task = {:a} && source = {:s} && tool = {:t}", "", 0, 0,
		dbx.Params{"a": assignmentID, "s": source, "t": tool})
	if err != nil || len(rows) != 1 {
		return fmt.Errorf("mcp_calls rows for %s/%s: %d %v", source, tool, len(rows), err)
	}
	if !rows[0].GetBool("ok") || len(rows[0].GetString("args_digest")) != 64 || rows[0].GetDateTime("at").IsZero() {
		return fmt.Errorf("mcp_calls row: %v", rows[0])
	}
	return nil
}

func (w *world) mcpListOnly() error {
	token, _, err := w.adaMCPToken()
	if err != nil {
		return err
	}
	if err := w.mcpSession(token); err != nil {
		return err
	}
	names, err := w.listTools(token)
	if err != nil {
		return err
	}
	if len(names) == 0 {
		return fmt.Errorf("tools/list is empty")
	}
	w.mocks().listed = names
	return nil
}

func (w *world) noMCPCalls() error {
	_, assignmentID, err := w.adaMCPToken()
	if err != nil {
		return err
	}
	rows, err := w.app.FindRecordsByFilter("mcp_calls", "assignment_task = {:a}", "", 0, 0, dbx.Params{"a": assignmentID})
	if err != nil {
		return err
	}
	if len(rows) != 0 {
		return fmt.Errorf("%d mcp_calls rows after initialize and tools/list; context_use counts sources from these rows", len(rows))
	}
	return nil
}

func (w *world) briefReferencesTicket(ticket string) error {
	if ticket != limitsTicket {
		return fmt.Errorf("unexpected ticket %s", ticket)
	}
	return w.editTask(mcpTask, func(dir string) error {
		brief, err := os.ReadFile(filepath.Join(dir, "brief.md"))
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(dir, "brief.md"), append(brief, []byte("\nThe exact limits are in tracker ticket "+ticket+".\n")...), 0o644); err != nil {
			return err
		}
		return w.writeLimitsTracker(dir)
	})
}

func (w *world) agentGetsTicket(id string) error {
	return w.adaCalls("tracker_get_ticket", map[string]any{"id": id})
}

func (w *world) ticketHasLimits() error {
	reply := w.mocks().reply
	var ticket struct {
		Comments []map[string]any `json:"comments"`
	}
	if reply.IsError || json.Unmarshal([]byte(reply.text()), &ticket) != nil || len(ticket.Comments) == 0 {
		return fmt.Errorf("ticket reply: %s", reply.text())
	}
	limits := false
	for _, comment := range ticket.Comments {
		for _, field := range []string{"id", "author", "role", "body", "created_at"} {
			if _, ok := comment[field]; !ok {
				return fmt.Errorf("comment %v lacks %s", comment["id"], field)
			}
		}
		limits = limits || comment["body"] == limitsComment
	}
	if !limits {
		return fmt.Errorf("no comment holds %q", limitsComment)
	}
	return nil
}

func (w *world) sqlCalls(queries ...string) error {
	if err := w.shipSources("sql"); err != nil {
		return err
	}
	w.mocks().replies = nil
	for _, query := range queries {
		if err := w.adaCalls("sql_query", map[string]any{"sql": query}); err != nil {
			return err
		}
	}
	return nil
}

func (w *world) agentRunsRejectedSQL(first, second, third string) error {
	return w.sqlCalls(first, second, third)
}

func (w *world) toolErrors(message string) error {
	for _, reply := range w.mocks().replies {
		if !reply.IsError || reply.text() != message {
			return fmt.Errorf("want error %q, got isError=%v %q", message, reply.IsError, reply.text())
		}
	}
	return nil
}

func (w *world) agentRunsSQL(query string) error { return w.sqlCalls(query) }

func decodeRows(reply toolReply) (map[string]any, error) {
	var out map[string]any
	if reply.IsError {
		return nil, fmt.Errorf("sql error: %s", reply.text())
	}
	return out, json.Unmarshal([]byte(reply.text()), &out)
}

func (w *world) sqlRanOnFixture() error {
	if rows, err := decodeRows(w.mocks().reply); err != nil || fmt.Sprint(rows["rows"]) != "[[1]]" {
		return fmt.Errorf("WITH query: %v %v", rows, err)
	}
	for range 2 {
		if err := w.sqlCalls("SELECT count(*) FROM visitors"); err != nil {
			return err
		}
		if rows, err := decodeRows(w.mocks().reply); err != nil || fmt.Sprint(rows["rows"]) != "[[3]]" {
			return fmt.Errorf("fixture table: %v %v", rows, err)
		}
	}
	return nil
}

func (w *world) agentRunsHugeQuery() error {
	return w.sqlCalls("WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i < 10000) SELECT i FROM n")
}

func (w *world) sqlTruncated() error {
	rows, err := decodeRows(w.mocks().reply)
	if err != nil {
		return err
	}
	list, _ := rows["rows"].([]any)
	if len(list) != mcpmock.SQLRowLimit || rows["truncated"] != true || rows["note"] != mcpmock.MsgTruncated {
		return fmt.Errorf("rows=%d truncated=%v note=%v", len(list), rows["truncated"], rows["note"])
	}
	return nil
}

func (w *world) agentRunsSlowQuery() error {
	begin := time.Now()
	if err := w.sqlCalls("WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n) SELECT count(*) FROM n"); err != nil {
		return err
	}
	if elapsed := time.Since(begin); elapsed > 3*time.Second {
		return fmt.Errorf("slow query took %s", elapsed)
	}
	return nil
}

func (w *world) mcpBadTokens() error {
	token, _, err := w.adaMCPToken()
	if err != nil {
		return err
	}
	bob := w.person("Bob")
	if err := w.started(bob); err != nil {
		return err
	}
	bobAssignment, err := w.assignmentFor(bob, mcpTask)
	if err != nil {
		return err
	}
	bobToken, err := api.MCPToken(w.app, bobAssignment.Id)
	if err != nil {
		return err
	}
	if code, body := w.mcpPost(bobToken, rpc(1, "ping", nil)); code != http.StatusOK {
		return fmt.Errorf("Bob's live token: %d %s", code, body)
	}
	if res, err := w.deviceAPI(bob, http.MethodDelete, "/api/am/me", map[string]any{"confirm": api.DeleteConfirmation}); err != nil || res.status >= 300 {
		return fmt.Errorf("Bob deletes his data: %v %d %s", err, res.status, res.body)
	}
	wrong := "amm_" + strings.Repeat("A", len(token)-len("amm_"))
	m := w.mocks()
	m.statuses = nil
	for _, candidate := range []string{"", wrong, bobToken} {
		code, _ := w.mcpPost(candidate, rpc(1, "tools/list", map[string]any{}))
		m.statuses = append(m.statuses, code)
	}
	return nil
}

func (w *world) allUnauthorized() error {
	statuses := w.mocks().statuses
	if len(statuses) != 3 {
		return fmt.Errorf("no requests recorded")
	}
	for i, status := range statuses {
		if status != http.StatusUnauthorized {
			return fmt.Errorf("request %d got %d", i, status)
		}
	}
	return nil
}

func (w *world) mcpUnshippedTool() error {
	token, _, err := w.adaMCPToken()
	if err != nil {
		return err
	}
	if err := w.mcpSession(token); err != nil {
		return err
	}
	names, err := w.listTools(token)
	if err != nil {
		return err
	}
	m := w.mocks()
	m.listed = names
	_, callErr := w.callTool(token, "sql_query", map[string]any{"sql": "SELECT 1"})
	if callErr == nil {
		return fmt.Errorf("sql_query answered although %s ships no sql mock", mcpTask)
	}
	m.reply = toolReply{IsError: true, Content: []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}{{Type: "text", Text: callErr.Error()}}}
	return nil
}

func (w *world) unknownToolRefused() error {
	m := w.mocks()
	for _, name := range m.listed {
		if strings.HasPrefix(name, "sql_") {
			return fmt.Errorf("tools/list listed %s", name)
		}
	}
	if !strings.Contains(m.reply.text(), "unknown tool: sql_query") || !strings.Contains(m.reply.text(), "-32602") {
		return fmt.Errorf("tools/call: %s", m.reply.text())
	}
	return nil
}

func (w *world) adaDeadlinePassed() error {
	if _, _, err := w.adaMCPToken(); err != nil {
		return err
	}
	run, err := w.activeRun(w.person("Ada"))
	if err != nil {
		return err
	}
	w.setClock(run.GetDateTime("deadline").Time().Add(time.Minute))
	return nil
}

func (w *world) agentListsTickets() error {
	return w.adaCalls("tracker_list_tickets", map[string]any{})
}

func (w *world) afterDeadlineLogged() error {
	if err := w.gotTickets(); err != nil {
		return err
	}
	_, assignmentID, err := w.adaMCPToken()
	if err != nil {
		return err
	}
	row, err := w.app.FindFirstRecordByFilter("mcp_calls", "assignment_task = {:a} && tool = 'tracker_list_tickets'", dbx.Params{"a": assignmentID})
	if err != nil || !row.GetBool("after_deadline") {
		return fmt.Errorf("after_deadline not logged: %v %v", row, err)
	}
	return nil
}

func (w *world) gotTickets() error {
	reply := w.mocks().reply
	if reply.IsError || !strings.Contains(reply.text(), "HELLO-1") {
		return fmt.Errorf("tracker reply: %s", reply.text())
	}
	return nil
}

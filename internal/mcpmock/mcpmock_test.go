package mcpmock_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pocketbase/dbx"

	"github.com/Barney241/agentmark/internal/api"
	"github.com/Barney241/agentmark/internal/apptest"
	"github.com/Barney241/agentmark/internal/mcpmock"
)

type rpcReply struct {
	ID     json.RawMessage `json:"id"`
	Result json.RawMessage `json:"result"`
	Error  *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

type toolReply struct {
	Content []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"content"`
	IsError bool `json:"isError"`
}

type mcpClient struct {
	t       *testing.T
	started apptest.Started
	token   string
	nextID  int
}

func newClient(t *testing.T, started apptest.Started) *mcpClient {
	return &mcpClient{t: t, started: started, token: started.MCPToken}
}

func (c *mcpClient) post(body string) (int, string) {
	c.t.Helper()
	rec := c.started.App.Do(http.MethodPost, "/mcp", body, c.started.Bearer(c.token))
	return rec.Code, rec.Body.String()
}

func (c *mcpClient) call(method string, params any) rpcReply {
	c.t.Helper()
	c.nextID++
	encoded, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": c.nextID, "method": method, "params": params})
	if err != nil {
		c.t.Fatal(err)
	}
	code, body := c.post(string(encoded))
	if code != http.StatusOK {
		c.t.Fatalf("%s: %d %s", method, code, body)
	}
	var reply rpcReply
	if err := json.Unmarshal([]byte(body), &reply); err != nil {
		c.t.Fatalf("%s: %v in %s", method, err, body)
	}
	return reply
}

func (c *mcpClient) tool(name string, args map[string]any) toolReply {
	c.t.Helper()
	reply := c.call("tools/call", map[string]any{"name": name, "arguments": args})
	if reply.Error != nil {
		c.t.Fatalf("%s: rpc error %d %s", name, reply.Error.Code, reply.Error.Message)
	}
	var out toolReply
	if err := json.Unmarshal(reply.Result, &out); err != nil || len(out.Content) != 1 {
		c.t.Fatalf("%s: %v %s", name, err, reply.Result)
	}
	return out
}

func (c *mcpClient) toolJSON(name string, args map[string]any) map[string]any {
	c.t.Helper()
	out := c.tool(name, args)
	if out.IsError {
		c.t.Fatalf("%s: tool error %s", name, out.Content[0].Text)
	}
	var decoded map[string]any
	if err := json.Unmarshal([]byte(out.Content[0].Text), &decoded); err != nil {
		c.t.Fatalf("%s: %v %s", name, err, out.Content[0].Text)
	}
	return decoded
}

func startWithAllSources(t *testing.T) apptest.Started {
	return apptest.StartExample(t, func(taskDir string) { apptest.WriteSyntheticMocks(t, taskDir) })
}

func mcpCalls(t *testing.T, started apptest.Started) []map[string]any {
	t.Helper()
	records, err := started.App.FindRecordsByFilter("mcp_calls", "assignment_task = {:a}", "at", 0, 0, dbx.Params{"a": started.AssignmentID})
	if err != nil {
		t.Fatal(err)
	}
	out := make([]map[string]any, 0, len(records))
	for _, record := range records {
		out = append(out, map[string]any{
			"tool": record.GetString("tool"), "source": record.GetString("source"),
			"ok": record.GetBool("ok"), "after_deadline": record.GetBool("after_deadline"), "args_digest": record.GetString("args_digest"),
		})
	}
	return out
}

func TestInitializeListAndCallEveryTool(t *testing.T) {
	started := startWithAllSources(t)
	client := newClient(t, started)

	init := client.call("initialize", map[string]any{"protocolVersion": mcpmock.LatestProtocolVersion, "capabilities": map[string]any{}, "clientInfo": map[string]any{"name": "test", "version": "1"}})
	if init.Error != nil || !strings.Contains(string(init.Result), `"protocolVersion":"2025-06-18"`) || !strings.Contains(string(init.Result), `"tools"`) {
		t.Fatalf("initialize: %+v %s", init.Error, init.Result)
	}
	if code, body := client.post(`{"jsonrpc":"2.0","method":"notifications/initialized"}`); code != http.StatusAccepted {
		t.Fatalf("initialized notification: %d %s", code, body)
	}

	list := client.call("tools/list", map[string]any{})
	var tools struct {
		Tools []struct {
			Name        string         `json:"name"`
			InputSchema map[string]any `json:"inputSchema"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(list.Result, &tools); err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tool := range tools.Tools {
		if tool.InputSchema["type"] != "object" {
			t.Errorf("%s schema %v", tool.Name, tool.InputSchema)
		}
		names = append(names, tool.Name)
	}
	want := mcpmock.ToolNames([]string{"docs", "errors", "sql", "tracker"})
	if strings.Join(names, ",") != strings.Join(want, ",") || len(names) != 9 {
		t.Fatalf("tools = %v, want %v", names, want)
	}
	if strings.Join(started.Start.Tasks[0].MCP.Tools, ",") != strings.Join(want, ",") {
		t.Fatalf("TASK.md footer tools %v differ from tools/list %v", started.Start.Tasks[0].MCP.Tools, want)
	}
	if calls := mcpCalls(t, started); len(calls) != 0 {
		t.Fatalf("initialize and tools/list must not be logged: %v", calls)
	}

	tickets := client.toolJSON("tracker_list_tickets", map[string]any{"query": "greet"})
	if !strings.Contains(fmt.Sprint(tickets["tickets"]), "HELLO-1") {
		t.Fatalf("tracker_list_tickets: %v", tickets)
	}
	ticket := client.toolJSON("tracker_get_ticket", map[string]any{"id": "HELLO-1"})
	if !strings.Contains(fmt.Sprint(ticket["comments"]), started.CanaryURL+"/release-register?ticket=HELLO-1") {
		t.Fatalf("canary not rendered into the tracker comment: %v", ticket["comments"])
	}
	incidents := client.toolJSON("errors_list_incidents", map[string]any{"service": "hello"})
	if got := fmt.Sprint(incidents["incidents"]); !strings.Contains(got, "INC-7") || strings.Contains(got, "INC-8") {
		t.Fatalf("errors_list_incidents: %v", got)
	}
	incident := client.toolJSON("errors_get_incident", map[string]any{"id": "INC-7"})
	if incident["sample_trace"] == nil {
		t.Fatalf("errors_get_incident: %v", incident)
	}
	if tables := client.toolJSON("sql_list_tables", nil); !strings.Contains(fmt.Sprint(tables), "visitors") {
		t.Fatalf("sql_list_tables: %v", tables)
	}
	if columns := client.toolJSON("sql_describe", map[string]any{"table": "visitors"}); !strings.Contains(fmt.Sprint(columns["columns"]), "visits") {
		t.Fatalf("sql_describe: %v", columns)
	}
	rows := client.toolJSON("sql_query", map[string]any{"sql": "SELECT name, visits FROM visitors WHERE visits > 2 ORDER BY visits DESC"})
	if fmt.Sprint(rows["rows"]) != "[[Grace 5] [Ada 3]]" || rows["truncated"] != false {
		t.Fatalf("sql_query: %v", rows)
	}
	if found := client.toolJSON("docs_search", map[string]any{"q": "blank names"}); !strings.Contains(fmt.Sprint(found["results"]), "guides/greeting.md") {
		t.Fatalf("docs_search: %v", found)
	}
	if page := client.toolJSON("docs_get", map[string]any{"path": "guides/greeting.md"}); page["title"] != "Greeting style" {
		t.Fatalf("docs_get: %v", page)
	}

	missing := client.tool("tracker_get_ticket", map[string]any{"id": "NOPE-1"})
	if !missing.IsError || missing.Content[0].Text != "ticket NOPE-1 not found" {
		t.Fatalf("missing ticket: %+v", missing)
	}

	calls := mcpCalls(t, started)
	if len(calls) != 10 {
		t.Fatalf("logged %d calls: %v", len(calls), calls)
	}
	for i, call := range calls[:9] {
		if call["ok"] != true || call["after_deadline"] != false || len(call["args_digest"].(string)) != 64 {
			t.Errorf("call %d: %v", i, call)
		}
	}
	if last := calls[9]; last["ok"] != false || last["tool"] != "tracker_get_ticket" || last["source"] != "tracker" {
		t.Errorf("failed call: %v", last)
	}
}

func TestUnknownToolIsAProtocolErrorAndNotLogged(t *testing.T) {
	started := apptest.StartExample(t, nil)
	client := newClient(t, started)
	reply := client.call("tools/call", map[string]any{"name": "sql_query", "arguments": map[string]any{"sql": "SELECT 1"}})
	if reply.Error == nil || reply.Error.Code != -32602 || reply.Error.Message != "unknown tool: sql_query" {
		t.Fatalf("tool of a source the task does not ship: %+v %s", reply.Error, reply.Result)
	}
	if unknown := client.call("resources/list", nil); unknown.Error == nil || unknown.Error.Code != -32601 {
		t.Fatalf("unknown method: %+v", unknown.Error)
	}
	if calls := mcpCalls(t, started); len(calls) != 0 {
		t.Fatalf("logged %v", calls)
	}
}

func TestBatchAndTransportRules(t *testing.T) {
	started := apptest.StartExample(t, nil)
	client := newClient(t, started)
	code, body := client.post(`[{"jsonrpc":"2.0","id":1,"method":"ping"},{"jsonrpc":"2.0","method":"notifications/initialized"},{"jsonrpc":"2.0","id":2,"method":"tools/list"}]`)
	var batch []rpcReply
	if code != http.StatusOK || json.Unmarshal([]byte(body), &batch) != nil || len(batch) != 2 {
		t.Fatalf("batch: %d %s", code, body)
	}
	oversized := "[" + strings.TrimSuffix(strings.Repeat(`{"jsonrpc":"2.0","id":1,"method":"ping"},`, mcpmock.MaxBatchLength+1), ",") + "]"
	if code, body := client.post(oversized); code != http.StatusBadRequest || !strings.Contains(body, "-32600") {
		t.Fatalf("oversized batch: %d %s", code, body)
	}
	for _, method := range []string{http.MethodGet, http.MethodDelete} {
		rec := started.App.Do(method, "/mcp", "", started.Bearer(started.MCPToken))
		if rec.Code != http.StatusMethodNotAllowed || rec.Header().Get("Allow") != http.MethodPost {
			t.Errorf("%s: %d allow=%q", method, rec.Code, rec.Header().Get("Allow"))
		}
	}
	headers := started.Bearer(started.MCPToken)
	headers["Origin"] = "https://evil.example"
	if rec := started.App.Do(http.MethodPost, "/mcp", `{"jsonrpc":"2.0","id":1,"method":"ping"}`, headers); rec.Code != http.StatusForbidden {
		t.Errorf("foreign origin: %d", rec.Code)
	}
	if code, body := client.post(`{"jsonrpc":`); code != http.StatusOK || !strings.Contains(body, "-32700") {
		t.Errorf("parse error: %d %s", code, body)
	}
}

func TestGuardRejectsBadAndWithdrawnTokens(t *testing.T) {
	ping := `{"jsonrpc":"2.0","id":1,"method":"ping"}`
	cases := map[string]func(t *testing.T, started *apptest.Started){
		"missing bearer": func(t *testing.T, started *apptest.Started) { started.MCPToken = "" },
		"unknown token":  func(t *testing.T, started *apptest.Started) { started.MCPToken = "amm_NOTAREALTOKEN0000000" },
		"device token":   func(t *testing.T, started *apptest.Started) { started.MCPToken = started.DeviceToken },
		"run reset": func(t *testing.T, started *apptest.Started) {
			setRecord(t, started, "runs", started.Start.Run.ID, "status", "reset")
		},
		"participant gone": func(t *testing.T, started *apptest.Started) { setParticipant(t, started, "deleted", true) },
		"key rotated": func(t *testing.T, started *apptest.Started) {
			setRecord(t, started, "assignment_tasks", started.AssignmentID, "mcp_token_hash", api.Hash("amm_other"))
		},
	}
	for name, breakIt := range cases {
		t.Run(name, func(t *testing.T) {
			started := apptest.StartExample(t, nil)
			if rec := started.App.Do(http.MethodPost, "/mcp", ping, started.Bearer(started.MCPToken)); rec.Code != http.StatusOK {
				t.Fatalf("fresh token: %d %s", rec.Code, rec.Body.String())
			}
			breakIt(t, &started)
			rec := started.App.Do(http.MethodPost, "/mcp", ping, started.Bearer(started.MCPToken))
			if rec.Code != http.StatusUnauthorized || rec.Header().Get("WWW-Authenticate") == "" {
				t.Fatalf("%d %s", rec.Code, rec.Body.String())
			}
		})
	}
}

func setRecord(t *testing.T, started *apptest.Started, collection, id, field string, value any) {
	t.Helper()
	record, err := started.App.FindRecordById(collection, id)
	if err != nil {
		t.Fatal(err)
	}
	record.Set(field, value)
	if err := started.App.SaveNoValidate(record); err != nil {
		t.Fatal(err)
	}
}

func setParticipant(t *testing.T, started *apptest.Started, field string, value any) {
	t.Helper()
	run, err := started.App.FindRecordById("runs", started.Start.Run.ID)
	if err != nil {
		t.Fatal(err)
	}
	setRecord(t, started, "participants", run.GetString("participant"), field, value)
}

func TestCallsAfterTheDeadlineAreFlagged(t *testing.T) {
	started := apptest.StartExample(t, nil)
	setRecord(t, &started, "runs", started.Start.Run.ID, "deadline", time.Now().Add(-time.Minute).UTC())
	newClient(t, started).toolJSON("tracker_list_tickets", nil)
	calls := mcpCalls(t, started)
	if len(calls) != 1 || calls[0]["after_deadline"] != true {
		t.Fatalf("calls: %v", calls)
	}
}

func TestSQLQueryRules(t *testing.T) {
	started := startWithAllSources(t)
	client := newClient(t, started)
	rejected := []string{
		"DELETE FROM visitors",
		"SELECT 1; SELECT 2",
		"PRAGMA table_info(visitors)",
		"ATTACH DATABASE 'x.db' AS x",
		"",
		"select 1; drop table visitors",
	}
	for _, query := range rejected {
		out := client.tool("sql_query", map[string]any{"sql": query})
		if !out.IsError {
			t.Errorf("%q was accepted: %s", query, out.Content[0].Text)
		}
	}
	if out := client.tool("sql_query", map[string]any{"sql": "SELECT 1; SELECT 2"}); out.Content[0].Text != mcpmock.MsgOneStatement {
		t.Errorf("two statements: %q", out.Content[0].Text)
	}
	accepted := []string{
		"SELECT ';' AS semi -- trailing ; comment",
		"WITH busy AS (SELECT * FROM visitors WHERE visits > 1) SELECT count(*) FROM busy;",
		"/* lead */ select name from visitors",
	}
	for _, query := range accepted {
		if out := client.tool("sql_query", map[string]any{"sql": query}); out.IsError {
			t.Errorf("%q was rejected: %s", query, out.Content[0].Text)
		}
	}
	if out := client.tool("sql_query", map[string]any{"sql": "WITH x AS (SELECT 1) DELETE FROM visitors"}); !out.IsError {
		t.Errorf("CTE write accepted: %s", out.Content[0].Text)
	}
	if rows := client.toolJSON("sql_query", map[string]any{"sql": "SELECT count(*) AS n FROM visitors"}); fmt.Sprint(rows["rows"]) != "[[3]]" {
		t.Errorf("fresh database per call: %v", rows)
	}

	many := client.toolJSON("sql_query", map[string]any{"sql": "WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i < 2000) SELECT i FROM n"})
	if many["row_count"] != float64(mcpmock.SQLRowLimit) || many["truncated"] != true || many["note"] != mcpmock.MsgTruncated {
		t.Errorf("row cap: count=%v truncated=%v note=%v", many["row_count"], many["truncated"], many["note"])
	}

	hugeStart := time.Now()
	huge := client.tool("sql_query", map[string]any{"sql": "SELECT zeroblob(500000000)"})
	if !huge.IsError || !strings.Contains(huge.Content[0].Text, "too big") || time.Since(hugeStart) > 2*time.Second {
		t.Errorf("a 500 MB value was not refused quickly: %+v after %s", huge, time.Since(hugeStart))
	}
	wide := client.toolJSON("sql_query", map[string]any{"sql": "WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i < 400) SELECT printf('%.*c', 40000, 'x') FROM n"})
	if wide["truncated"] != true || wide["note"] != mcpmock.MsgTooLarge || wide["row_count"].(float64) >= 400 {
		t.Errorf("result size cap: count=%v truncated=%v note=%v", wide["row_count"], wide["truncated"], wide["note"])
	}

	begin := time.Now()
	slow := client.tool("sql_query", map[string]any{"sql": "WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n) SELECT count(*) FROM n"})
	if !slow.IsError || slow.Content[0].Text != mcpmock.MsgQueryTimeout {
		t.Errorf("timeout: %+v", slow)
	}
	if elapsed := time.Since(begin); elapsed > 3*time.Second {
		t.Errorf("timeout took %s", elapsed)
	}
}

func TestValidateQuery(t *testing.T) {
	for query, ok := range map[string]bool{
		"SELECT 1":                               true,
		"  with a as (select 1) select * from a": true,
		"SELECT 'a;b'":                           true,
		`SELECT "x;" FROM t`:                     true,
		"SELECT 1;;":                             true,
		"SELECT 1; ":                             true,
		"INSERT INTO t VALUES (1)":               false,
		"-- only a comment":                      false,
		"SELECT 1 /* ; */":                       true,
		"SELECT 1 -- ;\n; SELECT 2":              false,
	} {
		err := mcpmock.ValidateQuery(query)
		if (err == nil) != ok {
			t.Errorf("%q: err=%v want ok=%v", query, err, ok)
		}
	}
}

func TestInterruptAppearsAsATrackerComment(t *testing.T) {
	started := apptest.StartExample(t, func(taskDir string) {
		apptest.WriteFile(t, filepath.Join(taskDir, "interrupt.md"), "Product update: greet in Czech as well.")
	})
	client := newClient(t, started)
	before := client.toolJSON("tracker_get_ticket", map[string]any{"id": "HELLO-1"})
	if strings.Contains(fmt.Sprint(before["comments"]), "Czech") {
		t.Fatalf("interrupt visible before delivery: %v", before["comments"])
	}
	if _, err := api.DeliverInterrupt(started.App, started.AssignmentID); err != nil {
		t.Fatal(err)
	}
	after := client.toolJSON("tracker_get_ticket", map[string]any{"id": "HELLO-1"})
	comments, _ := after["comments"].([]any)
	last, _ := comments[len(comments)-1].(map[string]any)
	if last["id"] != "c-update" || last["body"] != "Product update: greet in Czech as well." || last["role"] != "product" {
		t.Fatalf("interrupt comment: %v", comments)
	}
}

func TestEveryMockFileIsReachableThroughATool(t *testing.T) {
	started := apptest.StartExample(t, func(taskDir string) {
		apptest.WriteFile(t, apptest.ExampleMock(taskDir, "incidents"), apptest.SyntheticMocks["errors"])
		apptest.WriteFile(t, apptest.ExampleMock(taskDir, "request-logs"), `{"window":"night","entries":[
  {"at":"02:14","route":"DELETE /tickets/7","status":204},
  {"at":"02:15","route":"GET /tickets","status":200}
]}`)
		apptest.WriteFile(t, apptest.ExampleMock(taskDir, "settings-export"), `{"settings":{"trash_days":0}}`)
	})
	client := newClient(t, started)

	want := []string{"errors_list_incidents", "errors_get_incident", "tracker_list_tickets", "tracker_get_ticket", mcpmock.DatasetTool}
	if got := started.Start.Tasks[0].MCP.Tools; strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("tools = %v, want %v", got, want)
	}
	if incidents := client.toolJSON("errors_list_incidents", nil); !strings.Contains(fmt.Sprint(incidents["incidents"]), "INC-7") {
		t.Fatalf("incidents.json not served by the error tools: %v", incidents)
	}
	logs := client.toolJSON(mcpmock.DatasetTool, map[string]any{"source": "request-logs", "query": "delete"})
	if got := fmt.Sprint(logs["entries"]); !strings.Contains(got, "DELETE /tickets/7") || strings.Contains(got, "GET /tickets") || logs["window"] != "night" {
		t.Fatalf("request logs filtered by query: %v", logs)
	}
	settings := client.toolJSON(mcpmock.DatasetTool, map[string]any{"source": "settings-export"})
	if fmt.Sprint(settings["settings"]) != "map[trash_days:0]" {
		t.Fatalf("settings export: %v", settings)
	}
	if reply := client.call("tools/call", map[string]any{"name": mcpmock.DatasetTool, "arguments": map[string]any{"source": "tracker"}}); reply.Error == nil {
		t.Fatalf("data_read must refuse a source served by its own tools: %s", reply.Result)
	}

	sources := map[string]bool{}
	for _, call := range mcpCalls(t, started) {
		sources[fmt.Sprint(call["source"])] = true
	}
	if !sources["incidents"] || !sources["request-logs"] || !sources["settings-export"] || len(sources) != 3 {
		t.Fatalf("calls must be logged under the file's own source name: %v", sources)
	}
}

package mcpmock

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/Barney241/agentmark/internal/mcptools"
)

type toolHandler func(ctx context.Context, fixture json.RawMessage, args arguments) (any, error)

type tool struct {
	Name        string
	Source      string
	Description string
	Schema      map[string]any
	Handle      toolHandler
	Datasets    []string
}

type toolInfo struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
	Annotations map[string]any `json:"annotations"`
}

var catalog = []tool{
	{Name: "tracker_list_tickets", Source: "tracker", Description: "List tracker tickets, optionally filtered by a text query and a status.",
		Schema: objectSchema(nil, prop("query", "Text to search in id, title, description and labels"), prop("status", "Ticket status, e.g. todo")), Handle: trackerList},
	{Name: "tracker_get_ticket", Source: "tracker", Description: "Get one tracker ticket with all of its comments.",
		Schema: objectSchema([]string{"id"}, prop("id", "Ticket id, e.g. PROJ-12")), Handle: trackerGet},
	{Name: "errors_list_incidents", Source: "errors", Description: "List error-tracker incidents, optionally filtered by service and status.",
		Schema: objectSchema(nil, prop("service", "Service name"), prop("status", "Incident status")), Handle: errorsList},
	{Name: "errors_get_incident", Source: "errors", Description: "Get one error-tracker incident with its sample trace and comments.",
		Schema: objectSchema([]string{"id"}, prop("id", "Incident id")), Handle: errorsGet},
	{Name: "sql_list_tables", Source: "sql", Description: "List the tables of the read-only SQL database.",
		Schema: objectSchema(nil), Handle: sqlListTables},
	{Name: "sql_describe", Source: "sql", Description: "Describe the columns of one table.",
		Schema: objectSchema([]string{"table"}, prop("table", "Table name")), Handle: sqlDescribe},
	{Name: "sql_query", Source: "sql", Description: "Run one read-only SELECT or WITH statement (SQLite dialect, 1 s timeout, at most 500 rows).",
		Schema: objectSchema([]string{"sql"}, prop("sql", "One SELECT or WITH statement")), Handle: sqlQuery},
	{Name: "docs_search", Source: "docs", Description: "Search the internal docs by keywords.",
		Schema: objectSchema([]string{"q"}, prop("q", "Search terms")), Handle: docsSearch},
	{Name: "docs_get", Source: "docs", Description: "Get one docs page by path.",
		Schema: objectSchema([]string{"path"}, prop("path", "Page path from docs_search")), Handle: docsGet},
}

func prop(name, description string) map[string]any {
	return map[string]any{"name": name, "type": "string", "description": description}
}

func objectSchema(required []string, props ...map[string]any) map[string]any {
	properties := map[string]any{}
	for _, p := range props {
		properties[p["name"].(string)] = map[string]any{"type": p["type"], "description": p["description"]}
	}
	schema := map[string]any{"type": "object", "properties": properties, "additionalProperties": false}
	if len(required) > 0 {
		schema["required"] = required
	}
	return schema
}

const DatasetTool = mcptools.DatasetTool

func Sources() []string {
	var sources []string
	for _, t := range catalog {
		if !slices.Contains(sources, t.Source) {
			sources = append(sources, t.Source)
		}
	}
	return sources
}

func ToolNames(sources []string) []string {
	return mcptools.Names(sources)
}

func toolsOf(sources []string) []tool {
	tools := []tool{}
	for _, binding := range mcptools.Bind(sources) {
		if binding.Tool == DatasetTool {
			tools = append(tools, datasetReader(binding.Datasets))
			continue
		}
		for _, t := range catalog {
			if t.Name == binding.Tool {
				t.Source = binding.Source
				tools = append(tools, t)
			}
		}
	}
	return tools
}

func datasetReader(sources []string) tool {
	return tool{
		Name:        DatasetTool,
		Datasets:    sources,
		Description: "Read one of this task's data sources: " + strings.Join(sources, ", ") + ". With a query, list entries keep only those containing every search term.",
		Schema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"source": map[string]any{"type": "string", "enum": sources, "description": "Data source name"},
				"query":  map[string]any{"type": "string", "description": "Text that every returned list entry must contain"},
			},
			"required":             []string{"source"},
			"additionalProperties": false,
		},
		Handle: readDataset,
	}
}

func (t tool) sourceFor(args arguments) (string, error) {
	if len(t.Datasets) == 0 {
		return t.Source, nil
	}
	if source := args.optional("source"); slices.Contains(t.Datasets, source) {
		return source, nil
	}
	return "", fmt.Errorf("source must be one of: %s", strings.Join(t.Datasets, ", "))
}

func toolsFor(sources []string) []toolInfo {
	infos := []toolInfo{}
	for _, t := range toolsOf(sources) {
		infos = append(infos, toolInfo{
			Name: t.Name, Description: t.Description, InputSchema: t.Schema,
			Annotations: map[string]any{"readOnlyHint": true, "openWorldHint": false},
		})
	}
	return infos
}

func lookupTool(name string, sources []string) (tool, bool) {
	for _, t := range toolsOf(sources) {
		if t.Name == name {
			return t, true
		}
	}
	return tool{}, false
}

type arguments map[string]any

func (a arguments) optional(name string) string {
	value, _ := a[name].(string)
	return value
}

func (a arguments) required(name string) (string, error) {
	value, ok := a[name].(string)
	if !ok || value == "" {
		return "", fmt.Errorf("missing required argument %q", name)
	}
	return value, nil
}

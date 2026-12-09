package mcpmock

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

type object = map[string]any

func decodeList(fixture json.RawMessage, field string) (object, []object, error) {
	var doc object
	if err := json.Unmarshal(fixture, &doc); err != nil {
		return nil, nil, fmt.Errorf("the data source is unavailable")
	}
	raw, _ := doc[field].([]any)
	items := make([]object, 0, len(raw))
	for _, item := range raw {
		if typed, ok := item.(object); ok {
			items = append(items, typed)
		}
	}
	return doc, items, nil
}

func pick(item object, fields ...string) object {
	out := object{}
	for _, field := range fields {
		if value, ok := item[field]; ok {
			out[field] = value
		}
	}
	return out
}

func findByField(items []object, field, want string) (object, bool) {
	for _, item := range items {
		if strings.EqualFold(fmt.Sprint(item[field]), want) {
			return item, true
		}
	}
	return nil, false
}

func textOf(values ...any) string {
	var b strings.Builder
	for _, value := range values {
		switch typed := value.(type) {
		case string:
			b.WriteString(typed)
		case nil:
		default:
			encoded, _ := json.Marshal(typed)
			b.Write(encoded)
		}
		b.WriteByte('\n')
	}
	return strings.ToLower(b.String())
}

func matchesAll(haystack, query string) bool {
	for _, term := range strings.Fields(strings.ToLower(query)) {
		if !strings.Contains(haystack, term) {
			return false
		}
	}
	return true
}

func sameStatus(item object, status string) bool {
	return status == "" || strings.EqualFold(fmt.Sprint(item["status"]), status)
}

func trackerList(_ context.Context, fixture json.RawMessage, args arguments) (any, error) {
	doc, tickets, err := decodeList(fixture, "tickets")
	if err != nil {
		return nil, err
	}
	query, status := args.optional("query"), args.optional("status")
	list := []object{}
	for _, ticket := range tickets {
		if !sameStatus(ticket, status) || !matchesAll(textOf(ticket["id"], ticket["title"], ticket["description"], ticket["labels"]), query) {
			continue
		}
		summary := pick(ticket, "id", "title", "status", "priority", "labels", "assignee", "created_at")
		comments, _ := ticket["comments"].([]any)
		summary["comment_count"] = len(comments)
		list = append(list, summary)
	}
	return object{"project": doc["project"], "tickets": list}, nil
}

func trackerGet(_ context.Context, fixture json.RawMessage, args arguments) (any, error) {
	id, err := args.required("id")
	if err != nil {
		return nil, err
	}
	_, tickets, err := decodeList(fixture, "tickets")
	if err != nil {
		return nil, err
	}
	ticket, ok := findByField(tickets, "id", id)
	if !ok {
		return nil, fmt.Errorf("ticket %s not found", id)
	}
	return ticket, nil
}

func errorsList(_ context.Context, fixture json.RawMessage, args arguments) (any, error) {
	doc, incidents, err := decodeList(fixture, "incidents")
	if err != nil {
		return nil, err
	}
	service, status := args.optional("service"), args.optional("status")
	list := []object{}
	for _, incident := range incidents {
		if !sameStatus(incident, status) || !servesService(doc, incident, service) {
			continue
		}
		list = append(list, pick(incident, "id", "title", "level", "status", "first_seen", "last_seen", "first_release", "events", "users_affected"))
	}
	return object{"project": doc["project"], "source": doc["source"], "incidents": list}, nil
}

func servesService(doc, incident object, service string) bool {
	if service == "" {
		return true
	}
	if tags, ok := incident["tags"].(object); ok {
		if value, ok := tags["service"]; ok {
			return strings.EqualFold(fmt.Sprint(value), service)
		}
	}
	return strings.EqualFold(fmt.Sprint(doc["project"]), service)
}

func errorsGet(_ context.Context, fixture json.RawMessage, args arguments) (any, error) {
	id, err := args.required("id")
	if err != nil {
		return nil, err
	}
	_, incidents, err := decodeList(fixture, "incidents")
	if err != nil {
		return nil, err
	}
	incident, ok := findByField(incidents, "id", id)
	if !ok {
		return nil, fmt.Errorf("incident %s not found", id)
	}
	return incident, nil
}

const docsSnippetChars = 240

func docsSearch(_ context.Context, fixture json.RawMessage, args arguments) (any, error) {
	query, err := args.required("q")
	if err != nil {
		return nil, err
	}
	_, pages, err := decodeList(fixture, "pages")
	if err != nil {
		return nil, err
	}
	results := []object{}
	for _, page := range pages {
		if !matchesAll(textOf(page["path"], page["title"], page["body"]), query) {
			continue
		}
		results = append(results, object{"path": page["path"], "title": page["title"], "snippet": snippet(fmt.Sprint(page["body"]), query)})
	}
	return object{"results": results}, nil
}

func snippet(body, query string) string {
	runes := []rune(body)
	lower := []rune(strings.ToLower(body))
	if terms := strings.Fields(strings.ToLower(query)); len(terms) > 0 && len(lower) == len(runes) {
		if at := strings.Index(string(lower), terms[0]); at >= 0 {
			if offset := len([]rune(string(lower)[:at])); offset > docsSnippetChars/2 {
				runes = runes[offset-docsSnippetChars/2:]
			}
		}
	}
	if len(runes) > docsSnippetChars {
		return string(runes[:docsSnippetChars]) + "…"
	}
	return string(runes)
}

func docsGet(_ context.Context, fixture json.RawMessage, args arguments) (any, error) {
	path, err := args.required("path")
	if err != nil {
		return nil, err
	}
	_, pages, err := decodeList(fixture, "pages")
	if err != nil {
		return nil, err
	}
	page, ok := findByField(pages, "path", path)
	if !ok {
		return nil, fmt.Errorf("page %s not found", path)
	}
	return page, nil
}

func readDataset(_ context.Context, fixture json.RawMessage, args arguments) (any, error) {
	var doc any
	if err := json.Unmarshal(fixture, &doc); err != nil {
		return nil, fmt.Errorf("the data source is unavailable")
	}
	query := args.optional("query")
	fields, isObject := doc.(object)
	if query == "" || !isObject {
		return doc, nil
	}
	filtered := object{}
	for key, value := range fields {
		items, isList := value.([]any)
		if !isList {
			filtered[key] = value
			continue
		}
		kept := []any{}
		for _, item := range items {
			if matchesAll(textOf(item), query) {
				kept = append(kept, item)
			}
		}
		filtered[key] = kept
	}
	return filtered, nil
}

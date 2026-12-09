package mcptools

import "slices"

const DatasetTool = "data_read"

var Families = map[string][]string{
	"tracker": {"tracker_list_tickets", "tracker_get_ticket"},
	"errors":  {"errors_list_incidents", "errors_get_incident"},
	"sql":     {"sql_list_tables", "sql_describe", "sql_query"},
	"docs":    {"docs_search", "docs_get"},
}

var aliases = map[string]string{"incidents": "errors"}

type Binding struct {
	Tool     string
	Family   string
	Source   string
	Datasets []string
}

func Bind(sources []string) []Binding {
	bindings := []Binding{}
	var datasets []string
	for _, source := range sources {
		family := familyOf(source)
		names := Families[family]
		if len(names) == 0 || slices.ContainsFunc(bindings, func(b Binding) bool { return b.Family == family }) {
			datasets = append(datasets, source)
			continue
		}
		for _, name := range names {
			bindings = append(bindings, Binding{Tool: name, Family: family, Source: source})
		}
	}
	if len(datasets) > 0 {
		bindings = append(bindings, Binding{Tool: DatasetTool, Datasets: datasets})
	}
	return bindings
}

func Names(sources []string) []string {
	names := []string{}
	for _, binding := range Bind(sources) {
		names = append(names, binding.Tool)
	}
	return names
}

func Datasets(sources []string) []string {
	for _, binding := range Bind(sources) {
		if binding.Tool == DatasetTool {
			return binding.Datasets
		}
	}
	return nil
}

func familyOf(source string) string {
	if family, ok := aliases[source]; ok {
		return family
	}
	return source
}

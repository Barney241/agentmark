package web

import (
	"bytes"
	"html/template"
	"io/fs"
	"net/http"
	"strings"
	"sync"

	"github.com/pocketbase/pocketbase/core"

	"github.com/Barney241/agentmark/internal/guide"
	"github.com/Barney241/agentmark/web"
)

type OpenGraph struct {
	Title       string
	Description string
	URL         string
}

type Page struct {
	Template    string
	Title       string
	Description string
	Section     string
	BodyClass   string
	Meta        map[string]string
	Scripts     []string
	OG          *OpenGraph
	Status      int
	Heading     string
	Message     string
	Viewer      *Viewer
	Guide       []guide.Step
	NextSteps   []guide.Line
}

var (
	templatesOnce sync.Once
	templates     map[string]*template.Template
	templatesErr  error
)

func loadTemplates() (map[string]*template.Template, error) {
	templatesOnce.Do(func() {
		templates, templatesErr = parseTemplates(web.Pages())
	})
	return templates, templatesErr
}

func parseTemplates(pages fs.FS) (map[string]*template.Template, error) {
	shared := []string{"layout.html", "partials.html"}
	names, err := fs.Glob(pages, "*.html")
	if err != nil {
		return nil, err
	}
	adminNames, err := fs.Glob(pages, "admin/*.html")
	if err != nil {
		return nil, err
	}
	parsed := map[string]*template.Template{}
	for _, name := range append(names, adminNames...) {
		if name == "layout.html" || name == "partials.html" {
			continue
		}
		tmpl, err := template.New("layout.html").Funcs(template.FuncMap{"asset": Asset}).ParseFS(pages, append(shared, name)...)
		if err != nil {
			return nil, err
		}
		parsed[strings.TrimSuffix(name, ".html")] = tmpl
	}
	return parsed, nil
}

func Render(e *core.RequestEvent, page Page) error { return render(e, page) }

func render(e *core.RequestEvent, page Page) error {
	if page.Viewer == nil && !strings.HasPrefix(page.Template, "admin/") {
		page.Viewer = currentViewer(e)
	}
	set, err := loadTemplates()
	if err != nil {
		return e.InternalServerError("", err)
	}
	tmpl, ok := set[page.Template]
	if !ok {
		return e.InternalServerError("unknown page "+page.Template, nil)
	}
	page.Scripts = versioned(page.Scripts)
	var out bytes.Buffer
	if err := tmpl.Execute(&out, page); err != nil {
		return e.InternalServerError("", err)
	}
	status := page.Status
	if status == 0 {
		status = http.StatusOK
	}
	e.Response.Header().Set("Cache-Control", "no-cache")
	return e.HTML(status, out.String())
}

func versioned(scripts []string) []string {
	out := make([]string, 0, len(scripts))
	for _, script := range scripts {
		out = append(out, Asset(script))
	}
	return out
}

func notFound(e *core.RequestEvent, heading, message string) error {
	return render(e, Page{
		Template: "notfound",
		Title:    "Not found · agentmark",
		Status:   http.StatusNotFound,
		Heading:  heading,
		Message:  message,
		Scripts:  []string{"/static/js/pages/plain.js"},
	})
}

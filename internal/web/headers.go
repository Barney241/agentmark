package web

import (
	"strings"

	"github.com/pocketbase/pocketbase/core"
)

const (
	ContentSecurityPolicy = "default-src 'self'; img-src 'self' data:; style-src 'self'; frame-ancestors 'none'"
	headersPriority       = -10000
)

func securityHeaders(e *core.RequestEvent) error {
	header := e.Response.Header()
	header.Set("X-Content-Type-Options", "nosniff")
	header.Set("Referrer-Policy", "same-origin")
	if !servesPocketBaseDashboard(e.Request.URL.Path) {
		header.Set("Content-Security-Policy", ContentSecurityPolicy)
	}
	return e.Next()
}

func servesPocketBaseDashboard(path string) bool {
	return path == "/_" || strings.HasPrefix(path, "/_/")
}

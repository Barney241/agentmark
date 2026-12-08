package websession

import (
	"net/http"

	"github.com/pocketbase/pocketbase/core"

	"github.com/Barney241/agentmark/internal/registry/routes"
	"github.com/Barney241/agentmark/internal/web"
)

const SignoutPath = "/signout"

func init() {
	routes.Register(routes.Route{Audience: routes.Public, Method: http.MethodPost, Path: SignoutPath, Handle: signout})
	web.Viewers.Use(lookupViewer)
}

func signout(e *core.RequestEvent) error {
	if !sameOrigin(e) {
		return signinRefused(e, http.StatusForbidden, "Sign out from this site", "This sign-out request came from another site, so it was ignored. Use the Sign out button on agentmark.")
	}
	revokePrevious(e.App, e.Request)
	clearCookie(e, CookieName, "/", http.SameSiteLaxMode)
	return e.Redirect(http.StatusSeeOther, "/")
}

func lookupViewer(e *core.RequestEvent) *web.Viewer {
	holder, err := Current(e.App, e.Request)
	if err != nil {
		return nil
	}
	return viewerOf(holder.Identity)
}

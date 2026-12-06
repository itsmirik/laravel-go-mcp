package mcp

import (
	"cmp"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/oauthex"
	"go.laravel.com/config"
	"go.laravel.com/routing"
	"go.laravel.com/urls"
	"go.laravel.com/web"
)

// metadataPath is where OAuth protected resource metadata lives (RFC 9728).
const metadataPath = "/.well-known/oauth-protected-resource"

// protectedResource is how agents get access tokens for the web servers.
type protectedResource struct {
	authorizationServers []string
	scopes               []string
}

// ProtectedResource returns a copy of p whose web servers tell agents which
// OAuth authorization servers issue their access tokens, so agents such as
// Claude can sign the user in on their own instead of asking for a token:
//
//	mcp.New().
//		Web("/mcp/orders", servers.Orders(), auth.Via(tokens.User), auth.Authenticate{}).
//		ProtectedResource([]string{"https://auth.example.com"}, "orders:read")
//
// Each web server then publishes OAuth protected resource metadata (RFC 9728)
// at /.well-known/oauth-protected-resource followed by its path, and the
// application's root at /.well-known/oauth-protected-resource. When a server's
// middleware answers 401, the response's WWW-Authenticate header points the
// agent to the metadata and names scopes, as the MCP authorization
// specification requires.
//
// Verifying the tokens stays the job of your middleware. Register fails if
// authorizationServers is empty.
func (p *Package) ProtectedResource(authorizationServers []string, scopes ...string) *Package {
	c := p.clone()
	c.oauth = &protectedResource{authorizationServers: slices.Clone(authorizationServers), scopes: slices.Clone(scopes)}

	return c
}

func (o *protectedResource) check() error {
	if len(o.authorizationServers) == 0 {
		return errors.New("mcp: a protected resource needs at least one authorization server")
	}

	return nil
}

// routes publishes the metadata of every web server and of the root.
func (o *protectedResource) routes(route *routing.Router, cfg *config.Config, paths []string) {
	for _, path := range append(slices.Clone(paths), "") {
		route.Handle(metadataPath+path, o.metadataHandler(cfg.App.Name, path))
	}
}

func (o *protectedResource) metadataHandler(name, path string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		resource := strings.TrimSuffix(urls.To(r.Context(), cmp.Or(path, "/")), "/")
		auth.ProtectedResourceMetadataHandler(&oauthex.ProtectedResourceMetadata{
			Resource:               resource,
			AuthorizationServers:   o.authorizationServers,
			ScopesSupported:        o.scopes,
			BearerMethodsSupported: []string{"header"},
			ResourceName:           name,
		}).ServeHTTP(w, r)
	})
}

// challenge is middleware that points agents answered 401 to a web server's
// metadata.
func (o *protectedResource) challenge(path string) web.Middleware {
	return web.MiddlewareFunc(func(r *web.Request, next web.Next) *web.Response {
		res := next(r)
		if res == nil || res.Status != http.StatusUnauthorized || res.Header.Get("WWW-Authenticate") != "" {
			return res
		}
		value := fmt.Sprintf(`Bearer resource_metadata="%s"`, urls.To(r.Context(), metadataPath+path))
		if len(o.scopes) > 0 {
			value += fmt.Sprintf(`, scope="%s"`, strings.Join(o.scopes, " "))
		}

		return res.WithHeader("WWW-Authenticate", value)
	})
}

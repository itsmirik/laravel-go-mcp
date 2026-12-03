// Package mcp lets a Laravel for Go application serve the Model Context
// Protocol, so AI agents such as Claude, ChatGPT, and Cursor can call your
// application's tools, read its resources, and use its prompts. It is a port
// of laravel/mcp, built on the official MCP Go SDK.
//
// Build a [Server] from tools, resources, and prompts, then install it in
// bootstrap/app.go. [Package.Web] serves it over HTTP for remote agents, and
// [Package.Local] serves it over stdio for agents on the same machine:
//
//	laravel.Options{
//		Packages: []laravel.Package{
//			mcp.New().
//				Web("/mcp/weather", servers.Weather(), auth.Via(apitokens.User)).
//				Local("weather", servers.Weather()),
//		},
//	}
package mcp

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/routing"
	"go.laravel.com/web"
)

// Package installs MCP servers in a Laravel application. Create one with
// [New] and list it in laravel.Options.Packages. Packages are immutable: each
// method returns a new package.
type Package struct {
	web   []webServer
	local []localServer
}

type webServer struct {
	path       string
	server     *Server
	middleware []web.Middleware
}

type localServer struct {
	handle string
	server *Server
}

// New returns a package serving no servers yet.
func New() *Package {
	return &Package{}
}

// Web returns a copy of p that serves server over HTTP at path, for remote
// agents, using MCP's streamable HTTP transport.
//
// The route runs without the web group's session and CSRF middleware, as a
// webhook does, so protect it with middleware of your own. A request guard
// such as auth.Via authenticates agents by bearer token, and tools then read
// the caller with auth.User:
//
//	mcp.New().Web("/mcp/orders", servers.Orders(), auth.Via(apitokens.User), auth.Authenticate{})
//
// Every request is answered independently, so the server scales across
// processes without sticky sessions.
func (p *Package) Web(path string, server *Server, middleware ...web.Middleware) *Package {
	c := p.clone()
	c.web = append(c.web, webServer{path: path, server: server, middleware: slices.Clone(middleware)})

	return c
}

// Local returns a copy of p that serves server over stdio under handle, for
// agents running on the same machine. Agents start it with
// `laravel mcp:start <handle>`.
func (p *Package) Local(handle string, server *Server) *Package {
	c := p.clone()
	c.local = append(c.local, localServer{handle: handle, server: server})

	return c
}

func (p *Package) clone() *Package {
	return &Package{web: slices.Clone(p.web), local: slices.Clone(p.local)}
}

// Register installs the package's routes and commands. Laravel calls it when
// the application starts; it fails if two servers share a path or handle.
func (p *Package) Register(app *laravel.Registrar) error {
	if err := p.check(); err != nil {
		return err
	}
	app.Bare(func(route *routing.Router, _ *config.Config) {
		for _, s := range p.web {
			route.Middleware(s.middleware...).Handle(s.path, httpHandler(s.server)).Name(routeName(s.path))
		}
	})
	channels := strings.Split(app.Env().String("LOG_CHANNEL", "stderr"), ",")
	logsToStdout := slices.ContainsFunc(channels, func(c string) bool { return strings.TrimSpace(c) == "stdout" })
	app.Commands(&startCommand{pkg: p, logsToStdout: logsToStdout}, &listCommand{pkg: p}, &inspectorCommand{pkg: p})

	return nil
}

func (p *Package) check() error {
	seen := map[string]bool{}
	for _, s := range p.web {
		if !strings.HasPrefix(s.path, "/") {
			return fmt.Errorf("mcp: web server path %q must start with /", s.path)
		}
		if seen["web"+s.path] {
			return fmt.Errorf("mcp: two web servers use the path %q", s.path)
		}
		seen["web"+s.path] = true
	}
	for _, s := range p.local {
		if s.handle == "" || strings.ContainsAny(s.handle, " \t\n") {
			return fmt.Errorf("mcp: local server handle %q must be one word", s.handle)
		}
		if seen["local"+s.handle] {
			return fmt.Errorf("mcp: two local servers use the handle %q", s.handle)
		}
		seen["local"+s.handle] = true
	}

	return nil
}

func (p *Package) localServer(handle string) (*Server, bool) {
	for _, s := range p.local {
		if s.handle == handle {
			return s.server, true
		}
	}

	return nil, false
}

func (p *Package) handles() []string {
	handles := make([]string, 0, len(p.local))
	for _, s := range p.local {
		handles = append(handles, s.handle)
	}

	return handles
}

// routeName names a server's route after its path, such as mcp.weather for
// /mcp/weather, so applications can link to it with urls.Route.
func routeName(path string) string {
	name := strings.ReplaceAll(strings.Trim(path, "/"), "/", ".")
	if strings.HasPrefix(name, "mcp.") || name == "mcp" {
		return name
	}

	return "mcp." + name
}

// httpHandler serves server statelessly: each POST builds the server for the
// request's context, so tools see the caller that the route's middleware
// authenticated and [When] conditions are checked per request.
func httpHandler(server *Server) http.Handler {
	return sdk.NewStreamableHTTPHandler(
		func(r *http.Request) *sdk.Server { return server.SDKServer(r.Context()) },
		&sdk.StreamableHTTPOptions{Stateless: true, JSONResponse: true},
	)
}

// serveStdio serves server on the given streams until ctx is canceled or the
// client disconnects.
func serveStdio(ctx context.Context, server *Server, transport sdk.Transport) error {
	return server.SDKServer(ctx).Run(ctx, transport)
}

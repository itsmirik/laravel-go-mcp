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
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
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
	oauth *protectedResource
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
	return &Package{web: slices.Clone(p.web), local: slices.Clone(p.local), oauth: p.oauth}
}

// Register installs the package's routes and commands. Laravel calls it when
// the application starts; it fails if two servers share a path or handle.
func (p *Package) Register(app *laravel.Registrar) error {
	if err := p.check(); err != nil {
		return err
	}
	app.Bare(func(route *routing.Router, cfg *config.Config) {
		paths := make([]string, 0, len(p.web))
		for _, s := range p.web {
			middleware := s.middleware
			if p.oauth != nil {
				middleware = append([]web.Middleware{p.oauth.challenge(s.path)}, s.middleware...)
			}
			route.Middleware(middleware...).Handle(s.path, httpHandler(s.server)).Name(routeName(s.path))
			paths = append(paths, s.path)
		}
		if p.oauth != nil {
			p.oauth.routes(route, cfg, paths)
		}
	})
	channels := strings.Split(app.Env().String("LOG_CHANNEL", "stderr"), ",")
	logsToStdout := slices.ContainsFunc(channels, func(c string) bool { return strings.TrimSpace(c) == "stdout" })
	app.Commands(&startCommand{pkg: p, logsToStdout: logsToStdout}, &listCommand{pkg: p}, &inspectorCommand{pkg: p})
	app.Commands(makeCommands(app.Config().App.BasePath)...)

	return nil
}

func (p *Package) check() error {
	if p.oauth != nil {
		if err := p.oauth.check(); err != nil {
			return err
		}
	}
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
//
// Answers are plain JSON, which every proxy passes through, except for calls
// that ask for progress: those are answered as an event stream, because a
// JSON answer can't carry the progress notifications sent before the result.
func httpHandler(server *Server) http.Handler {
	build := func(r *http.Request) *sdk.Server { return server.SDKServer(r.Context()) }
	jsonHandler := sdk.NewStreamableHTTPHandler(build, &sdk.StreamableHTTPOptions{Stateless: true, JSONResponse: true})
	streamHandler := sdk.NewStreamableHTTPHandler(build, &sdk.StreamableHTTPOptions{Stateless: true})

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.Body == nil {
			jsonHandler.ServeHTTP(w, r)

			return
		}
		body, err := io.ReadAll(io.LimitReader(r.Body, maxBodyBytes+1))
		if tooLarge(err) || len(body) > maxBodyBytes {
			http.Error(w, "The request body is too large.", http.StatusRequestEntityTooLarge)

			return
		}
		if err != nil {
			http.Error(w, "The request body could not be read.", http.StatusBadRequest)

			return
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		if wantsProgress(body) {
			streamHandler.ServeHTTP(w, r)

			return
		}
		jsonHandler.ServeHTTP(w, r)
	})
}

// tooLarge reports whether reading a request body failed because the body
// broke a size limit, the framework's or the standard library's.
func tooLarge(err error) bool {
	var limited *http.MaxBytesError
	var framework *web.Error

	return errors.As(err, &limited) || (errors.As(err, &framework) && framework.Status == http.StatusRequestEntityTooLarge)
}

// maxBodyBytes caps the JSON-RPC messages a web server accepts, as the SDK
// does.
const maxBodyBytes = sdk.DefaultMaxRequestBodyBytes

// wantsProgress reports whether a JSON-RPC message, or any message of a
// batch, asks for progress with a progress token.
func wantsProgress(body []byte) bool {
	type message struct {
		Params struct {
			Meta struct {
				ProgressToken any `json:"progressToken"`
			} `json:"_meta"`
		} `json:"params"`
	}
	var batch []message
	if err := json.Unmarshal(body, &batch); err != nil {
		var single message
		if json.Unmarshal(body, &single) != nil {
			return false
		}
		batch = []message{single}
	}

	return slices.ContainsFunc(batch, func(m message) bool { return m.Params.Meta.ProgressToken != nil })
}

// serveStdio serves server on the given streams until ctx is canceled or the
// client disconnects.
func serveStdio(ctx context.Context, server *Server, transport sdk.Transport) error {
	return server.SDKServer(ctx).Run(ctx, transport)
}

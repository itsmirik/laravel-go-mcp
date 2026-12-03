package mcp_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	laravel "go.laravel.com"
	"go.laravel.com/laraveltest"
	"go.laravel.com/web"

	mcp "github.com/itsmirik/laravel-go-mcp"
)

type tokenKey struct{}

// requireToken is a stand-in for a real request guard such as auth.Via: it
// rejects requests without the token and passes the caller on in the context.
var requireToken = web.MiddlewareFunc(func(r *web.Request, next web.Next) *web.Response {
	if r.Header.Get("Authorization") != "Bearer secret" {
		return web.Text("Unauthenticated.").WithStatus(http.StatusUnauthorized)
	}

	return next(r.WithContext(context.WithValue(r.Context(), tokenKey{}, "mirik")))
})

func whoamiServer() *mcp.Server {
	return mcp.NewServer("Who", "1.0.0").Tools(
		mcp.NewTool("whoami", "Who is calling.", func(ctx context.Context, _ struct{}) (*mcp.Response, error) {
			name, _ := ctx.Value(tokenKey{}).(string)
			return mcp.Text("caller=" + name), nil
		}),
	)
}

func rpc(method string, params any) []byte {
	body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params})

	return body
}

func mcpHeaders(c *laraveltest.Client) *laraveltest.Client {
	return c.WithHeader("Accept", "application/json, text/event-stream").
		WithHeader("MCP-Protocol-Version", "2025-06-18")
}

func TestWebServerAnswersToolCallsOverHTTP(t *testing.T) {
	app := laraveltest.New(t, laravel.Options{Packages: []laravel.Package{
		mcp.New().Web("/mcp/weather", weatherServer()),
	}})

	res := mcpHeaders(app).PostBody("/mcp/weather", "application/json",
		rpc("tools/call", map[string]any{"name": "current-weather", "arguments": map[string]any{"location": "Bukhara"}}))

	res.AssertOK()
	if body := res.Body; !strings.Contains(body, "It is sunny in Bukhara") {
		t.Fatalf("body = %s", body)
	}
}

func TestWebServerRunsRouteMiddleware(t *testing.T) {
	app := laraveltest.New(t, laravel.Options{Packages: []laravel.Package{
		mcp.New().Web("/mcp/who", whoamiServer(), requireToken),
	}})
	call := rpc("tools/call", map[string]any{"name": "whoami", "arguments": map[string]any{}})

	mcpHeaders(app).PostBody("/mcp/who", "application/json", call).AssertStatus(http.StatusUnauthorized)

	res := mcpHeaders(app).WithToken("secret").PostBody("/mcp/who", "application/json", call)
	res.AssertOK()
	if body := res.Body; !strings.Contains(body, "caller=mirik") {
		t.Fatalf("middleware context did not reach the tool: %s", body)
	}
}

func TestListCommandShowsServers(t *testing.T) {
	app := laraveltest.New(t, laravel.Options{Packages: []laravel.Package{
		mcp.New().Web("/mcp/weather", weatherServer()).Local("weather", weatherServer()),
	}})

	app.Command("mcp:list").
		AssertSuccessful().
		AssertOutputContains("/mcp/weather").
		AssertOutputContains("weather").
		AssertOutputContains("Weather")
}

func TestStartCommandRejectsUnknownHandle(t *testing.T) {
	app := laraveltest.New(t, laravel.Options{Packages: []laravel.Package{
		mcp.New().Local("weather", weatherServer()),
	}})

	app.Command("mcp:start nope").AssertFailed().AssertErrorOutputContains("weather")
}

func TestRegisterRejectsDuplicateHandles(t *testing.T) {
	pkg := mcp.New().Local("weather", weatherServer()).Local("weather", whoamiServer())

	_, err := laravel.New(laravel.Options{Packages: []laravel.Package{pkg}})

	if err == nil || !strings.Contains(err.Error(), "weather") {
		t.Fatalf("err = %v, want duplicate handle error", err)
	}
}

func TestStartCommandRefusesWhenLogsGoToStdout(t *testing.T) {
	app := laraveltest.New(t, laravel.Options{Packages: []laravel.Package{
		mcp.New().Local("weather", weatherServer()),
	}}, laraveltest.Env(map[string]string{"LOG_CHANNEL": "stderr,stdout"}))

	app.Command("mcp:start weather").AssertFailed().AssertErrorOutputContains("LOG_CHANNEL")
}

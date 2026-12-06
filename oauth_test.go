package mcp_test

import (
	"encoding/json"
	"net/http"
	"slices"
	"testing"

	laravel "go.laravel.com"
	"go.laravel.com/laraveltest"

	mcp "github.com/itsmirik/laravel-go-mcp"
)

const authServer = "https://auth.example.com"

func protectedApp(t *testing.T) *laraveltest.Client {
	t.Helper()

	return laraveltest.New(t, laravel.Options{Packages: []laravel.Package{
		mcp.New().
			Web("/mcp/who", whoamiServer(), requireToken).
			ProtectedResource([]string{authServer}, "mcp:use"),
	}}, laraveltest.Env(map[string]string{"APP_NAME": "Orders"}))
}

func TestProtectedResourceMetadataIsPublishedPerServer(t *testing.T) {
	app := protectedApp(t)

	res := app.Get("/.well-known/oauth-protected-resource/mcp/who")

	res.AssertOK()
	var metadata struct {
		Resource             string   `json:"resource"`
		AuthorizationServers []string `json:"authorization_servers"`
		Scopes               []string `json:"scopes_supported"`
		BearerMethods        []string `json:"bearer_methods_supported"`
		ResourceName         string   `json:"resource_name"`
	}
	if err := json.Unmarshal([]byte(res.Body), &metadata); err != nil {
		t.Fatalf("decoding %s: %v", res.Body, err)
	}
	if metadata.Resource != "http://example.com/mcp/who" {
		t.Fatalf("resource = %q", metadata.Resource)
	}
	if !slices.Equal(metadata.AuthorizationServers, []string{authServer}) || !slices.Equal(metadata.Scopes, []string{"mcp:use"}) {
		t.Fatalf("metadata = %+v", metadata)
	}
	if !slices.Equal(metadata.BearerMethods, []string{"header"}) || metadata.ResourceName != "Orders" {
		t.Fatalf("metadata = %+v", metadata)
	}
	if got := res.Header.Get("Access-Control-Allow-Origin"); got != "*" {
		t.Fatalf("CORS header = %q, want *", got)
	}
}

func TestProtectedResourceMetadataIsPublishedAtTheRoot(t *testing.T) {
	app := protectedApp(t)

	res := app.Get("/.well-known/oauth-protected-resource")

	res.AssertOK()
	res.AssertSee(authServer)
}

func TestUnauthorizedResponsePointsToMetadata(t *testing.T) {
	app := protectedApp(t)

	res := mcpHeaders(app).PostBody("/mcp/who", "application/json",
		rpc("tools/call", map[string]any{"name": "whoami", "arguments": map[string]any{}}))

	res.AssertStatus(http.StatusUnauthorized)
	want := `Bearer resource_metadata="http://example.com/.well-known/oauth-protected-resource/mcp/who", scope="mcp:use"`
	if got := res.Header.Get("WWW-Authenticate"); got != want {
		t.Fatalf("WWW-Authenticate = %q\nwant %q", got, want)
	}
}

func TestAuthorizedRequestsStillReachTheServer(t *testing.T) {
	app := protectedApp(t)

	res := mcpHeaders(app).WithToken("secret").PostBody("/mcp/who", "application/json",
		rpc("tools/call", map[string]any{"name": "whoami", "arguments": map[string]any{}}))

	res.AssertOK()
	res.AssertSee("caller=mirik")
}

func TestWithoutProtectedResourceNoMetadataIsPublished(t *testing.T) {
	app := laraveltest.New(t, laravel.Options{Packages: []laravel.Package{
		mcp.New().Web("/mcp/who", whoamiServer(), requireToken),
	}})

	app.Get("/.well-known/oauth-protected-resource/mcp/who").AssertStatus(http.StatusNotFound)
}

func TestProtectedResourceRequiresAnAuthorizationServer(t *testing.T) {
	pkg := mcp.New().Web("/mcp/who", whoamiServer()).ProtectedResource(nil)

	if _, err := laravel.New(laravel.Options{Packages: []laravel.Package{pkg}}); err == nil {
		t.Fatal("registered a protected resource without an authorization server")
	}
}

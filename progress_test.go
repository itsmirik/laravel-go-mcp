package mcp_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	laravel "go.laravel.com"
	"go.laravel.com/laraveltest"

	mcp "github.com/itsmirik/laravel-go-mcp"
	"github.com/itsmirik/laravel-go-mcp/mcptest"
)

func importServer() *mcp.Server {
	return mcp.NewServer("Import", "1.0.0").Tools(
		mcp.NewTool("import", "Import rows.", func(ctx context.Context, _ struct{}) (*mcp.Response, error) {
			for i := 1; i <= 3; i++ {
				if err := mcp.Progress(ctx, float64(i), 3, "Imported row"); err != nil {
					return nil, err
				}
			}

			return mcp.Text("done"), nil
		}),
	)
}

func TestProgressReachesTheClient(t *testing.T) {
	client := mcptest.Connect(t, t.Context(), importServer())

	result := client.CallTool("import", nil).AssertOk().AssertSee("done")

	updates := result.Progress()
	if len(updates) != 3 {
		t.Fatalf("progress updates = %d, want 3", len(updates))
	}
	last := updates[2]
	if last.Progress != 3 || last.Total != 3 || last.Message != "Imported row" {
		t.Fatalf("last update = %+v", last)
	}
	result.AssertProgress(3)
}

func TestProgressWithoutTokenIsANoOp(t *testing.T) {
	err := mcp.Progress(t.Context(), 1, 2, "nothing listens")

	if err != nil {
		t.Fatalf("Progress outside a tool call = %v, want nil", err)
	}
}

func TestWebServerStreamsProgressWhenAsked(t *testing.T) {
	app := laraveltest.New(t, laravel.Options{Packages: []laravel.Package{
		mcp.New().Web("/mcp/import", importServer()),
	}})

	res := mcpHeaders(app).PostBody("/mcp/import", "application/json",
		rpc("tools/call", map[string]any{"name": "import", "arguments": map[string]any{}, "_meta": map[string]any{"progressToken": "job-1"}}))

	res.AssertOK()
	if ct := res.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
		t.Fatalf("Content-Type = %q, want an event stream", ct)
	}
	if n := strings.Count(res.Body, "notifications/progress"); n != 3 {
		t.Fatalf("progress notifications = %d, want 3:\n%s", n, res.Body)
	}
	if !strings.Contains(res.Body, `"progressToken":"job-1"`) || !strings.Contains(res.Body, "done") {
		t.Fatalf("body = %s", res.Body)
	}
}

func TestWebServerAnswersJSONWithoutProgressToken(t *testing.T) {
	app := laraveltest.New(t, laravel.Options{Packages: []laravel.Package{
		mcp.New().Web("/mcp/import", importServer()),
	}})

	res := mcpHeaders(app).PostBody("/mcp/import", "application/json",
		rpc("tools/call", map[string]any{"name": "import", "arguments": map[string]any{}}))

	res.AssertStatus(http.StatusOK)
	if ct := res.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Fatalf("Content-Type = %q, want JSON", ct)
	}
	if strings.Contains(res.Body, "notifications/progress") {
		t.Fatalf("progress sent without a token: %s", res.Body)
	}
}

func TestWebServerStreamsProgressForBatchedCalls(t *testing.T) {
	app := laraveltest.New(t, laravel.Options{Packages: []laravel.Package{
		mcp.New().Web("/mcp/import", importServer()),
	}})
	call := map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call",
		"params": map[string]any{"name": "import", "arguments": map[string]any{}, "_meta": map[string]any{"progressToken": 7}}}
	body, _ := json.Marshal([]any{call})

	res := mcpHeaders(app).PostBody("/mcp/import", "application/json", body)

	if ct := res.Header.Get("Content-Type"); strings.HasPrefix(ct, "application/json") {
		t.Fatalf("batched call asking for progress was answered as JSON: %s", res.Body)
	}
}

func TestWebServerRejectsOversizedBodies(t *testing.T) {
	app := laraveltest.New(t, laravel.Options{Packages: []laravel.Package{
		mcp.New().Web("/mcp/import", importServer()),
	}})
	body := bytes.Repeat([]byte(" "), 5<<20)

	mcpHeaders(app).PostBody("/mcp/import", "application/json", body).AssertStatus(http.StatusRequestEntityTooLarge)
}

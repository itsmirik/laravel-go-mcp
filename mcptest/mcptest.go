// Package mcptest tests MCP servers built with the mcp package. It connects a
// real MCP client to a server in memory, so tests exercise the same protocol
// agents use:
//
//	func TestCurrentWeather(t *testing.T) {
//		client := mcptest.Connect(t, t.Context(), servers.Weather())
//
//		client.CallTool("current-weather", map[string]any{"location": "Tashkent"}).
//			AssertOk().
//			AssertSee("sunny")
//	}
//
// In a Laravel application test, pass the laraveltest client's Context so
// tools see the application's database, configuration, and acting user:
//
//	app := laraveltest.New(t, bootstrap.Options()).ActingAs(user)
//	client := mcptest.Connect(t, app.Context(), servers.Weather())
package mcptest

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	mcp "github.com/itsmirik/laravel-go-mcp"
)

// Client is an MCP client connected to a server under test. Its methods fail
// the test on protocol errors.
type Client struct {
	t        testing.TB
	session  *sdk.ClientSession
	server   *sdk.ServerSession
	progress *progressLog
}

// Connect connects a client to server, serving requests with ctx, and closes
// the connection when the test ends.
func Connect(t testing.TB, ctx context.Context, server *mcp.Server) *Client {
	t.Helper()
	serverTransport, clientTransport := sdk.NewInMemoryTransports()
	serverSession, err := server.SDKServer(ctx).Connect(ctx, serverTransport, nil)
	if err != nil {
		t.Fatalf("mcptest: server failed to connect: %v", err)
	}
	progress := &progressLog{updates: map[any][]*sdk.ProgressNotificationParams{}}
	client := sdk.NewClient(&sdk.Implementation{Name: "mcptest", Version: "1.0.0"}, &sdk.ClientOptions{
		ProgressNotificationHandler: func(_ context.Context, req *sdk.ProgressNotificationClientRequest) {
			progress.add(req.Params)
		},
	})
	session, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatalf("mcptest: client failed to connect: %v", err)
	}
	t.Cleanup(func() {
		_ = session.Close()
		_ = serverSession.Wait()
	})

	return &Client{t: t, session: session, server: serverSession, progress: progress}
}

// awaitNotifications waits until the client has handled every notification
// the server sent so far. A result reaches the caller at once, but
// notifications wait in the client's queue; a ping from the server queues
// behind them, so its answer means they were all handled.
func (c *Client) awaitNotifications() {
	c.t.Helper()
	if err := c.server.Ping(c.t.Context(), nil); err != nil {
		c.t.Fatalf("mcptest: waiting for notifications: %v", err)
	}
}

// Capabilities returns the capabilities the server advertised when it
// connected.
func (c *Client) Capabilities() *sdk.ServerCapabilities {
	return c.session.InitializeResult().Capabilities
}

// Instructions returns the instructions the server sent when it connected.
func (c *Client) Instructions() string {
	return c.session.InitializeResult().Instructions
}

// Tools returns the tools the server lists.
func (c *Client) Tools() []*sdk.Tool {
	c.t.Helper()
	var tools []*sdk.Tool
	for tool, err := range c.session.Tools(c.t.Context(), nil) {
		if err != nil {
			c.t.Fatalf("mcptest: listing tools: %v", err)
		}
		tools = append(tools, tool)
	}

	return tools
}

// Tool returns the listed tool named name, failing the test if there is none.
func (c *Client) Tool(name string) *sdk.Tool {
	c.t.Helper()
	for _, tool := range c.Tools() {
		if tool.Name == name {
			return tool
		}
	}
	c.t.Fatalf("mcptest: no tool named %q is listed", name)

	return nil
}

// AssertToolListed fails the test unless the server lists the tool name.
func (c *Client) AssertToolListed(name string) *Client {
	c.t.Helper()
	if !c.hasTool(name) {
		c.t.Fatalf("mcptest: tool %q is not listed", name)
	}

	return c
}

// AssertToolMissing fails the test if the server lists the tool name.
func (c *Client) AssertToolMissing(name string) *Client {
	c.t.Helper()
	if c.hasTool(name) {
		c.t.Fatalf("mcptest: tool %q is listed", name)
	}

	return c
}

func (c *Client) hasTool(name string) bool {
	return slices.ContainsFunc(c.Tools(), func(t *sdk.Tool) bool { return t.Name == name })
}

// CallTool calls the tool name with arguments. The call asks for progress,
// so [ToolResult.Progress] holds the updates the tool reported.
func (c *Client) CallTool(name string, arguments map[string]any) *ToolResult {
	c.t.Helper()
	if arguments == nil {
		arguments = map[string]any{}
	}
	token := c.progress.nextToken()
	params := &sdk.CallToolParams{Name: name, Arguments: arguments}
	params.SetProgressToken(token)
	result, err := c.session.CallTool(c.t.Context(), params)
	if err != nil {
		c.t.Fatalf("mcptest: calling tool %q: %v", name, err)
	}
	c.awaitNotifications()

	return &ToolResult{t: c.t, result: result, progress: c.progress.take(token)}
}

// AssertResourceListed fails the test unless the server lists a resource at
// uri.
func (c *Client) AssertResourceListed(uri string) *Client {
	c.t.Helper()
	for resource, err := range c.session.Resources(c.t.Context(), nil) {
		if err != nil {
			c.t.Fatalf("mcptest: listing resources: %v", err)
		}
		if resource.URI == uri {
			return c
		}
	}
	c.t.Fatalf("mcptest: resource %q is not listed", uri)

	return c
}

// ReadResource reads the resource at uri.
func (c *Client) ReadResource(uri string) *Result {
	c.t.Helper()
	result, err := c.session.ReadResource(c.t.Context(), &sdk.ReadResourceParams{URI: uri})
	if err != nil {
		c.t.Fatalf("mcptest: reading resource %q: %v", uri, err)
	}
	var text []string
	for _, contents := range result.Contents {
		text = append(text, contents.Text)
	}

	return &Result{t: c.t, text: strings.Join(text, "\n")}
}

// ReadResourceErr reads the resource at uri and returns the error the server
// answered with, or nil.
func (c *Client) ReadResourceErr(uri string) error {
	_, err := c.session.ReadResource(c.t.Context(), &sdk.ReadResourceParams{URI: uri})

	return err
}

// GetPrompt gets the prompt name with arguments.
func (c *Client) GetPrompt(name string, arguments map[string]string) *PromptResult {
	c.t.Helper()
	result, err := c.getPrompt(name, arguments)
	if err != nil {
		c.t.Fatalf("mcptest: getting prompt %q: %v", name, err)
	}

	return &PromptResult{Result: Result{t: c.t, text: textOf(contentsOf(result))}, result: result}
}

// GetPromptErr gets the prompt name with arguments and returns the error the
// server answered with, or nil.
func (c *Client) GetPromptErr(name string, arguments map[string]string) error {
	_, err := c.getPrompt(name, arguments)

	return err
}

func (c *Client) getPrompt(name string, arguments map[string]string) (*sdk.GetPromptResult, error) {
	return c.session.GetPrompt(c.t.Context(), &sdk.GetPromptParams{Name: name, Arguments: arguments})
}

func contentsOf(result *sdk.GetPromptResult) []sdk.Content {
	var contents []sdk.Content
	for _, m := range result.Messages {
		contents = append(contents, m.Content)
	}

	return contents
}

// JSON encodes value for comparing in tests, failing the test if it can't.
func JSON(t testing.TB, value any) string {
	t.Helper()
	encoded, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("mcptest: encoding %T: %v", value, err)
	}

	return string(encoded)
}

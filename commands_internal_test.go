package mcp

import (
	"context"
	"io"
	"os"
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"go.laravel.com/console"
)

func echoServer() *Server {
	return NewServer("Echo", "1.0.0").Tools(
		NewTool("echo", "Echo text.", func(_ context.Context, in struct {
			Text string `json:"text"`
		}) (*Response, error) {
			return Text("echo: " + in.Text), nil
		}),
	)
}

func TestStartCommandServesOverStdio(t *testing.T) {
	// Arrange: wire the command's stdin/stdout to an SDK client.
	clientToServer, serverIn := io.Pipe()
	serverOut, serverToClient := io.Pipe()
	c := console.New(clientToServer, serverToClient, io.Discard)
	c.Args = []string{"echo"}
	cmd := &startCommand{pkg: New().Local("echo", echoServer())}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- cmd.Run(ctx, c) }()

	client := sdk.NewClient(&sdk.Implementation{Name: "test", Version: "1"}, nil)
	session, err := client.Connect(ctx, &sdk.IOTransport{Reader: serverOut, Writer: serverIn}, nil)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}

	// Act
	result, err := session.CallTool(ctx, &sdk.CallToolParams{Name: "echo", Arguments: map[string]any{"text": "hi"}})

	// Assert
	if err != nil {
		t.Fatalf("call: %v", err)
	}
	if text := result.Content[0].(*sdk.TextContent).Text; text != "echo: hi" {
		t.Fatalf("text = %q", text)
	}
	_ = session.Close()
	cancel()
	<-done
}

func TestInspectorArgs(t *testing.T) {
	cmd := &inspectorCommand{pkg: New().Local("echo", echoServer())}

	web, err := cmd.inspectorArgs("http://localhost:8000/mcp/echo")
	if err != nil || !strings.Contains(strings.Join(web, " "), "--server-url http://localhost:8000/mcp/echo") {
		t.Fatalf("web args = %v, %v", web, err)
	}
	local, err := cmd.inspectorArgs("echo")
	if err != nil || strings.Join(local[len(local)-2:], " ") != "mcp:start echo" {
		t.Fatalf("local args = %v, %v", local, err)
	}
	if _, err := cmd.inspectorArgs("missing"); err == nil || !strings.Contains(err.Error(), "echo") {
		t.Fatalf("missing handle err = %v", err)
	}
}

func TestRouteName(t *testing.T) {
	for path, want := range map[string]string{"/mcp/weather": "mcp.weather", "/mcp": "mcp", "/ai/orders": "mcp.ai.orders"} {
		if got := routeName(path); got != want {
			t.Errorf("routeName(%q) = %q, want %q", path, got, want)
		}
	}
}

func TestStdioStreamsFallBackToProcessStreams(t *testing.T) {
	c := console.New(nil, io.Discard, io.Discard)

	in, out := stdioStreams(c)

	if in != os.Stdin || out != os.Stdout {
		t.Fatalf("streams = %v, %v; want process stdin and stdout", in, out)
	}
}

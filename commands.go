package mcp

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	laravel "go.laravel.com"
	"go.laravel.com/console"
)

// startCommand serves a local server over stdio. Agents run it themselves,
// so it must write nothing but protocol messages to stdout.
type startCommand struct {
	pkg *Package
	// logsToStdout is set when LOG_CHANNEL includes stdout, where log lines
	// would corrupt the protocol stream.
	logsToStdout bool
}

func (*startCommand) Name() string        { return "mcp:start" }
func (*startCommand) Description() string { return "Start a local MCP server over stdio" }

func (*startCommand) Arguments() []laravel.Argument {
	return []laravel.Argument{{Name: "handle", Description: "The handle the server was installed under with Local", Required: true}}
}

func (s *startCommand) Run(ctx context.Context, c *console.Console) error {
	if s.logsToStdout {
		return errors.New("LOG_CHANNEL includes stdout, which would corrupt the MCP stream; log to stderr or a file instead, such as LOG_CHANNEL=stderr")
	}
	handle := c.Args[0]
	server, ok := s.pkg.localServer(handle)
	if !ok {
		return fmt.Errorf("no local MCP server is installed as %q; installed: %s", handle, describeHandles(s.pkg.handles()))
	}
	in, out := stdioStreams(c)
	transport := &sdk.IOTransport{Reader: io.NopCloser(in), Writer: nopWriteCloser{out}}

	return serveStdio(ctx, server, transport)
}

// stdioStreams returns the streams to speak MCP on: the console's own when a
// test gives it input, and the process's stdin and stdout otherwise. The
// process's stdout is used directly so --quiet can't silence the protocol.
func stdioStreams(c *console.Console) (io.Reader, io.Writer) {
	if c.Input == nil {
		return os.Stdin, os.Stdout
	}

	return c.Input, c.Stdout()
}

func describeHandles(handles []string) string {
	if len(handles) == 0 {
		return "none"
	}

	return strings.Join(handles, ", ")
}

type nopWriteCloser struct{ io.Writer }

func (nopWriteCloser) Close() error { return nil }

// listCommand lists the installed servers and what each offers.
type listCommand struct {
	pkg *Package
}

func (*listCommand) Name() string        { return "mcp:list" }
func (*listCommand) Description() string { return "List the installed MCP servers" }

func (l *listCommand) Run(_ context.Context, c *console.Console) error {
	rows := make([][]string, 0, len(l.pkg.web)+len(l.pkg.local))
	for _, s := range l.pkg.web {
		rows = append(rows, serverRow("web", s.path, s.server))
	}
	for _, s := range l.pkg.local {
		rows = append(rows, serverRow("local", s.handle, s.server))
	}
	if len(rows) == 0 {
		c.Info("No MCP servers are installed.")

		return nil
	}
	c.Table([]string{"Transport", "Path / handle", "Server", "Tools", "Resources", "Prompts"}, rows)

	return nil
}

func serverRow(transport, where string, s *Server) []string {
	return []string{
		transport, where, s.name,
		strconv.Itoa(len(s.tools)), strconv.Itoa(len(s.resources)), strconv.Itoa(len(s.prompts)),
	}
}

// inspectorCommand opens the official MCP Inspector against a server, so you
// can call its tools by hand while developing.
type inspectorCommand struct {
	pkg *Package
}

func (*inspectorCommand) Name() string { return "mcp:inspector" }
func (*inspectorCommand) Description() string {
	return "Open the MCP Inspector for a local handle or web path (requires npx)"
}

func (*inspectorCommand) Arguments() []laravel.Argument {
	return []laravel.Argument{{Name: "server", Description: "A local server's handle, or a web server's URL", Required: true}}
}

func (i *inspectorCommand) Run(ctx context.Context, c *console.Console) error {
	args, err := i.inspectorArgs(c.Args[0])
	if err != nil {
		return err
	}
	c.Infof("Starting the MCP Inspector: npx %s", strings.Join(args, " "))
	cmd := exec.CommandContext(ctx, "npx", args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = c.Input, c.Stdout(), os.Stderr

	return cmd.Run()
}

// inspectorArgs returns npx's arguments for target: a web server's URL is
// passed through, and a local handle runs this binary's mcp:start.
func (i *inspectorCommand) inspectorArgs(target string) ([]string, error) {
	if strings.HasPrefix(target, "http://") || strings.HasPrefix(target, "https://") {
		return []string{"@modelcontextprotocol/inspector", "--transport", "http", "--server-url", target}, nil
	}
	if _, ok := i.pkg.localServer(target); !ok {
		return nil, fmt.Errorf("no local MCP server is installed as %q; installed: %s (or pass a web server's URL)", target, describeHandles(i.pkg.handles()))
	}
	binary, err := os.Executable()
	if err != nil {
		return nil, fmt.Errorf("finding this application's binary: %w", err)
	}

	return []string{"@modelcontextprotocol/inspector", binary, "mcp:start", target}, nil
}

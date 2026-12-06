package mcp

import (
	"context"
	"fmt"
	"regexp"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// Option configures a tool, resource, or prompt. Options that don't apply to
// a primitive, such as [ReadOnly] on a prompt, are ignored.
type Option func(*spec)

type spec struct {
	title       string
	readOnly    bool
	destructive *bool
	idempotent  bool
	openWorld   *bool
	when        func(ctx context.Context) bool
	mimeType    string
	arguments   []*sdk.PromptArgument
	completers  []completer
}

func newSpec(opts []Option) spec {
	var s spec
	for _, opt := range opts {
		opt(&s)
	}

	return s
}

// visible reports whether the primitive should be offered in ctx.
func (s spec) visible(ctx context.Context) bool {
	return s.when == nil || s.when(ctx)
}

// Title sets a human-friendly name that clients show instead of the
// primitive's machine name.
func Title(title string) Option {
	return func(s *spec) { s.title = title }
}

// ReadOnly tells clients the tool doesn't change anything, so they may run it
// without asking the user first.
func ReadOnly() Option {
	return func(s *spec) { s.readOnly = true }
}

// Destructive tells clients the tool may delete or overwrite data, so they
// should confirm with the user before running it.
func Destructive() Option {
	yes := true

	return func(s *spec) { s.destructive = &yes }
}

// Idempotent tells clients that calling the tool again with the same input
// has no further effect.
func Idempotent() Option {
	return func(s *spec) { s.idempotent = true }
}

// OpenWorld tells clients the tool reaches systems outside your application,
// such as a third-party API or the web.
func OpenWorld() Option {
	yes := true

	return func(s *spec) { s.openWorld = &yes }
}

// When offers the primitive only to requests for which allow returns true,
// such as tools for administrators. The context carries the request's
// authenticated user on web servers:
//
//	mcp.When(func(ctx context.Context) bool { return auth.Check(ctx) })
func When(allow func(ctx context.Context) bool) Option {
	return func(s *spec) { s.when = allow }
}

// MIMEType sets the media type of a resource's content, such as
// "application/json". Resources default to "text/plain".
func MIMEType(mimeType string) Option {
	return func(s *spec) { s.mimeType = mimeType }
}

// Argument declares an argument a prompt accepts. Clients must send required
// arguments; the prompt's handler receives them through [PromptArguments].
func Argument(name, description string, required bool) Option {
	return func(s *spec) {
		s.arguments = append(s.arguments, &sdk.PromptArgument{Name: name, Description: description, Required: required})
	}
}

// validName matches the names the MCP specification allows for tools and
// prompts.
var validName = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,128}$`)

func mustName(kind, name string) {
	if !validName.MatchString(name) {
		panic(fmt.Sprintf("mcp: %s name %q must be 1-128 letters, digits, '_', '-' or '.'", kind, name))
	}
}

package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"reflect"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"go.laravel.com/validation"
)

// toolFailedMessage is what agents see when a tool returns a Go error. The
// error itself is logged, never sent, so it can't leak internals such as
// hostnames or queries.
const toolFailedMessage = "The tool failed. Try again later, or tell the user it is unavailable."

// Tool is an action an agent may call, such as looking up an order. Create
// one with [NewTool] and offer it with [Server.Tools].
type Tool struct {
	name        string
	description string
	spec        spec
	schema      *jsonschema.Schema
	resolved    *jsonschema.Resolved
	call        func(ctx context.Context, arguments json.RawMessage) (*Response, error)
}

// NewTool returns a tool that runs handle with the agent's arguments decoded
// into In, a struct whose fields are the tool's parameters.
//
// The tool's input schema is inferred from In: each field's json tag names a
// parameter, fields without omitempty are required, and a jsonschema tag
// describes a parameter to the agent. Before handle runs, the arguments are
// checked against that schema and, when *In has a Rules method, against your
// Laravel validation rules. Input that fails either check never reaches handle;
// the agent receives the messages as a tool error so it can correct itself.
//
//	type OrderInput struct {
//		ID int `json:"id" jsonschema:"The order number"`
//	}
//
//	mcp.NewTool("find-order", "Look up an order by its number.", orders.Find, mcp.ReadOnly())
//
// Return [Error] from handle for failures the agent should read, such as "No
// order has that number." A returned Go error is logged, and the agent
// receives a generic failure message instead.
//
// NewTool panics if name isn't a valid MCP tool name or In isn't a struct.
func NewTool[In any](name, description string, handle func(ctx context.Context, in In) (*Response, error), opts ...Option) *Tool {
	mustName("tool", name)
	if t := reflect.TypeFor[In](); t.Kind() != reflect.Struct {
		panic(fmt.Sprintf("mcp: tool %q input must be a struct, not %s", name, t))
	}
	schema, err := jsonschema.For[In](nil)
	if err != nil {
		panic(fmt.Sprintf("mcp: tool %q can't infer an input schema: %v", name, err))
	}
	resolved, err := schema.Resolve(nil)
	if err != nil {
		panic(fmt.Sprintf("mcp: tool %q has an invalid input schema: %v", name, err))
	}

	t := &Tool{name: name, description: description, spec: newSpec(opts), schema: schema, resolved: resolved}
	t.call = func(ctx context.Context, arguments json.RawMessage) (*Response, error) {
		in, rejected := decodeInput[In](ctx, resolved, arguments)
		if rejected != nil {
			return rejected, nil
		}

		return handle(ctx, in)
	}

	return t
}

// Name returns the name agents call the tool by.
func (t *Tool) Name() string { return t.name }

func (t *Tool) definition() *sdk.Tool {
	annotations := &sdk.ToolAnnotations{
		Title:           t.spec.title,
		ReadOnlyHint:    t.spec.readOnly,
		DestructiveHint: t.spec.destructive,
		IdempotentHint:  t.spec.idempotent,
		OpenWorldHint:   t.spec.openWorld,
	}

	return &sdk.Tool{Name: t.name, Title: t.spec.title, Description: t.description, InputSchema: t.schema, Annotations: annotations}
}

func (t *Tool) handler() sdk.ToolHandler {
	return func(ctx context.Context, req *sdk.CallToolRequest) (result *sdk.CallToolResult, _ error) {
		// A panicking tool must not take down a stdio server, which serves
		// every tool call from one process.
		defer func() {
			if p := recover(); p != nil {
				slog.ErrorContext(ctx, "mcp tool panicked", "tool", t.name, "panic", p)
				result = Error(toolFailedMessage).toolResult()
			}
		}()
		res, err := t.call(withProgress(ctx, req), req.Params.Arguments)
		if err != nil {
			slog.ErrorContext(ctx, "mcp tool failed", "tool", t.name, "error", err)

			return Error(toolFailedMessage).toolResult(), nil
		}
		if res == nil {
			res = Text("")
		}

		return res.toolResult(), nil
	}
}

// decodeInput checks arguments against the tool's schema and Laravel rules,
// returning the decoded input, or a response explaining why it was rejected.
func decodeInput[In any](ctx context.Context, resolved *jsonschema.Resolved, arguments json.RawMessage) (In, *Response) {
	var in In
	if len(arguments) == 0 || string(arguments) == "null" {
		arguments = json.RawMessage("{}")
	}

	var instance map[string]any
	if err := json.Unmarshal(arguments, &instance); err != nil {
		return in, Error("The arguments must be a JSON object.")
	}
	if err := resolved.Validate(instance); err != nil {
		return in, Error("The arguments are invalid: " + err.Error())
	}
	if err := json.Unmarshal(arguments, &in); err != nil {
		return in, Error("The arguments are invalid: " + err.Error())
	}

	failures, err := validation.Validate(ctx, &in)
	if err != nil {
		slog.ErrorContext(ctx, "mcp tool validation failed", "error", err)

		return in, Error(toolFailedMessage)
	}
	if len(failures) > 0 {
		return in, Error(validationMessage(failures))
	}

	return in, nil
}

func validationMessage(failures validation.Errors) string {
	var b strings.Builder
	b.WriteString("The arguments are invalid:")
	for field, messages := range failures.All() {
		for _, message := range messages {
			fmt.Fprintf(&b, "\n- %s: %s", field, message)
		}
	}

	return b.String()
}

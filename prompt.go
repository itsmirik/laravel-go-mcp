package mcp

import (
	"context"
	"fmt"
	"log/slog"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// Prompt is a reusable message template that users pick in their agent, such
// as "review this pull request". Create one with [NewPrompt] and offer it with
// [Server.Prompts].
type Prompt struct {
	name        string
	description string
	spec        spec
	handle      func(ctx context.Context, args PromptArguments) (*Response, error)
}

// PromptArguments are the arguments a client sent for a prompt.
type PromptArguments map[string]string

// Get returns the argument named name, or "" if the client didn't send it.
func (a PromptArguments) Get(name string) string { return a[name] }

// NewPrompt returns a prompt whose handle builds the messages. Each [Response]
// part becomes one message, spoken by the user unless it is marked with
// [Response.AsAssistant]. Declare arguments with [Argument]; clients must send
// the required ones before handle runs.
//
// NewPrompt panics if name isn't a valid MCP prompt name.
func NewPrompt(name, description string, handle func(ctx context.Context, args PromptArguments) (*Response, error), opts ...Option) *Prompt {
	mustName("prompt", name)

	return &Prompt{name: name, description: description, spec: newSpec(opts), handle: handle}
}

func (p *Prompt) definition() *sdk.Prompt {
	return &sdk.Prompt{Name: p.name, Title: p.spec.title, Description: p.description, Arguments: p.spec.arguments}
}

func (p *Prompt) handler() sdk.PromptHandler {
	return func(ctx context.Context, req *sdk.GetPromptRequest) (*sdk.GetPromptResult, error) {
		args := PromptArguments(req.Params.Arguments)
		for _, arg := range p.spec.arguments {
			if arg.Required && args.Get(arg.Name) == "" {
				return nil, fmt.Errorf("prompt %s requires the %q argument", p.name, arg.Name)
			}
		}
		res, err := p.handle(ctx, args)
		if err != nil {
			slog.ErrorContext(ctx, "mcp prompt failed", "prompt", p.name, "error", err)

			return nil, fmt.Errorf("prompt %s failed", p.name)
		}
		if res == nil {
			res = &Response{}
		}

		return res.promptResult(p.description), nil
	}
}

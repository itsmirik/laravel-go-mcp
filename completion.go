package mcp

import (
	"context"
	"fmt"
	"slices"
	"strings"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// maxCompletionValues is the most suggestions one completion may carry, as
// the MCP specification sets.
const maxCompletionValues = 100

// Completer suggests values for an argument, given what the user typed so far
// and the arguments they filled in already.
type Completer func(ctx context.Context, value string, filled map[string]string) []string

// Complete has a prompt suggest values for its argument named argument, or a
// resource template for its variable of that name, while the user types:
//
//	mcp.Complete("city", func(ctx context.Context, value string, _ map[string]string) []string {
//		return cities.Starting(ctx, value)
//	})
//
// Clients show the first 100 suggestions.
func Complete(argument string, complete Completer) Option {
	return func(s *spec) {
		s.completers = append(slices.Clone(s.completers), completer{argument: argument, complete: complete})
	}
}

// CompleteFrom has a prompt or resource template suggest those of values that
// start with what the user typed, ignoring case:
//
//	mcp.CompleteFrom("units", "celsius", "fahrenheit")
func CompleteFrom(argument string, values ...string) Option {
	values = slices.Clone(values)

	return Complete(argument, func(_ context.Context, value string, _ map[string]string) []string {
		prefix := strings.ToLower(value)

		return slices.DeleteFunc(slices.Clone(values), func(v string) bool {
			return !strings.HasPrefix(strings.ToLower(v), prefix)
		})
	})
}

type completer struct {
	argument string
	complete Completer
}

// suggest returns the values s's completer for argument suggests, or none
// when argument has no completer.
func (s spec) suggest(ctx context.Context, argument, value string, filled map[string]string) []string {
	for _, c := range s.completers {
		if c.argument == argument {
			return c.complete(ctx, value, filled)
		}
	}

	return nil
}

// completionHandler answers completion requests for the prompts and resource
// templates visible in ctx, or is nil when none of them complete anything.
func (s *Server) completionHandler(ctx context.Context) func(context.Context, *sdk.CompleteRequest) (*sdk.CompleteResult, error) {
	specs := map[string]spec{}
	for _, p := range s.prompts {
		if len(p.spec.completers) > 0 && p.spec.visible(ctx) {
			specs["ref/prompt "+p.name] = p.spec
		}
	}
	for _, r := range s.resources {
		if r.template != nil && len(r.spec.completers) > 0 && r.spec.visible(ctx) {
			specs["ref/resource "+r.uri] = r.spec
		}
	}
	if len(specs) == 0 {
		return nil
	}

	return func(ctx context.Context, req *sdk.CompleteRequest) (*sdk.CompleteResult, error) {
		ref := req.Params.Ref
		if ref == nil {
			return nil, fmt.Errorf("completion needs a reference")
		}
		key := ref.Type + " " + ref.Name
		if ref.Type == "ref/resource" {
			key = ref.Type + " " + ref.URI
		}
		target, ok := specs[key]
		if !ok {
			return nil, fmt.Errorf("nothing to complete for %s", strings.TrimPrefix(key, "ref/"))
		}
		var filled map[string]string
		if req.Params.Context != nil {
			filled = req.Params.Context.Arguments
		}
		values := target.suggest(ctx, req.Params.Argument.Name, req.Params.Argument.Value, filled)

		return &sdk.CompleteResult{Completion: completion(values)}, nil
	}
}

func completion(values []string) sdk.CompletionResultDetails {
	if values == nil {
		values = []string{}
	}
	details := sdk.CompletionResultDetails{Values: values, Total: len(values)}
	if len(values) > maxCompletionValues {
		details.Values = values[:maxCompletionValues]
		details.HasMore = true
	}

	return details
}

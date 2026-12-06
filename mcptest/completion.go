package mcptest

import (
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// CompletePrompt returns the values the server suggests for the argument of
// the prompt name, given what the user typed so far and the arguments filled
// in already.
func (c *Client) CompletePrompt(name, argument, value string, filled map[string]string) []string {
	c.t.Helper()

	return c.Completion("ref/prompt", name, argument, value, filled).Values
}

// CompleteResource returns the values the server suggests for a variable of
// the resource template uriTemplate.
func (c *Client) CompleteResource(uriTemplate, variable, value string, filled map[string]string) []string {
	c.t.Helper()

	return c.Completion("ref/resource", uriTemplate, variable, value, filled).Values
}

// Completion asks the server to complete an argument of the prompt or
// resource template that refType ("ref/prompt" or "ref/resource") and name
// identify, failing the test on an error.
func (c *Client) Completion(refType, name, argument, value string, filled map[string]string) sdk.CompletionResultDetails {
	c.t.Helper()
	result, err := c.complete(refType, name, argument, value, filled)
	if err != nil {
		c.t.Fatalf("mcptest: completing %s %q: %v", refType, name, err)
	}

	return result.Completion
}

// CompleteErr asks the server to complete an argument and returns the error
// it answered with, or nil.
func (c *Client) CompleteErr(refType, name, argument, value string) error {
	_, err := c.complete(refType, name, argument, value, nil)

	return err
}

func (c *Client) complete(refType, name, argument, value string, filled map[string]string) (*sdk.CompleteResult, error) {
	ref := &sdk.CompleteReference{Type: refType, Name: name}
	if refType == "ref/resource" {
		ref = &sdk.CompleteReference{Type: refType, URI: name}
	}
	params := &sdk.CompleteParams{Ref: ref, Argument: sdk.CompleteParamsArgument{Name: argument, Value: value}}
	if filled != nil {
		params.Context = &sdk.CompleteContext{Arguments: filled}
	}

	return c.session.Complete(c.t.Context(), params)
}

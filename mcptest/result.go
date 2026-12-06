package mcptest

import (
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// Result is the text a server answered with.
type Result struct {
	t    testing.TB
	text string
}

// Text returns the answer's text content, one part per line.
func (r *Result) Text() string { return r.text }

// AssertSee fails the test unless the answer's text contains text.
func (r *Result) AssertSee(text string) *Result {
	r.t.Helper()
	if !strings.Contains(r.text, text) {
		r.t.Fatalf("mcptest: answer does not contain %q:\n%s", text, r.text)
	}

	return r
}

// AssertDontSee fails the test if the answer's text contains text.
func (r *Result) AssertDontSee(text string) *Result {
	r.t.Helper()
	if strings.Contains(r.text, text) {
		r.t.Fatalf("mcptest: answer contains %q:\n%s", text, r.text)
	}

	return r
}

// ToolResult is the answer to a tool call.
type ToolResult struct {
	t        testing.TB
	result   *sdk.CallToolResult
	progress []*sdk.ProgressNotificationParams
}

// Progress returns the progress updates the tool reported, in order.
func (r *ToolResult) Progress() []*sdk.ProgressNotificationParams { return r.progress }

// AssertProgress fails the test unless the tool reported count progress
// updates.
func (r *ToolResult) AssertProgress(count int) *ToolResult {
	r.t.Helper()
	if len(r.progress) != count {
		r.t.Fatalf("mcptest: tool reported %d progress updates, want %d", len(r.progress), count)
	}

	return r
}

// Content returns the parts of the answer.
func (r *ToolResult) Content() []sdk.Content { return r.result.Content }

// Structured returns the answer's structured content, or nil.
func (r *ToolResult) Structured() any { return r.result.StructuredContent }

// AssertOk fails the test if the tool answered with an error.
func (r *ToolResult) AssertOk() *ToolResult {
	r.t.Helper()
	if r.result.IsError {
		r.t.Fatalf("mcptest: tool answered with an error:\n%s", textOf(r.result.Content))
	}

	return r
}

// AssertError fails the test unless the tool answered with an error.
func (r *ToolResult) AssertError() *ToolResult {
	r.t.Helper()
	if !r.result.IsError {
		r.t.Fatalf("mcptest: tool did not answer with an error:\n%s", textOf(r.result.Content))
	}

	return r
}

// AssertSee fails the test unless the answer's text contains text.
func (r *ToolResult) AssertSee(text string) *ToolResult {
	r.t.Helper()
	(&Result{t: r.t, text: textOf(r.result.Content)}).AssertSee(text)

	return r
}

// AssertDontSee fails the test if the answer's text contains text.
func (r *ToolResult) AssertDontSee(text string) *ToolResult {
	r.t.Helper()
	(&Result{t: r.t, text: textOf(r.result.Content)}).AssertDontSee(text)

	return r
}

// PromptResult is the answer to a prompt request.
type PromptResult struct {
	Result
	result *sdk.GetPromptResult
}

// Roles returns who speaks each message, in order.
func (r *PromptResult) Roles() []string {
	roles := make([]string, 0, len(r.result.Messages))
	for _, m := range r.result.Messages {
		roles = append(roles, string(m.Role))
	}

	return roles
}

func textOf(contents []sdk.Content) string {
	var parts []string
	for _, c := range contents {
		if text, ok := c.(*sdk.TextContent); ok {
			parts = append(parts, text.Text)
		}
	}

	return strings.Join(parts, "\n")
}

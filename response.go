package mcp

import (
	"encoding/json"
	"fmt"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// part is one piece of content in a [Response], with the role that speaks it
// when the response answers a prompt.
type part struct {
	content sdk.Content
	role    sdk.Role
	text    string
	blob    []byte
	mime    string
}

// Response is what a tool, resource, or prompt returns to the agent. Build one
// with [Text], [Error], [JSON], [Image], [Audio], or [Blob], and join several
// with [Response.And]. Responses are immutable: every method returns a copy.
type Response struct {
	parts      []part
	isError    bool
	structured any
	meta       map[string]any
}

// Text returns a response holding plain text.
func Text(text string) *Response {
	return &Response{parts: []part{{content: &sdk.TextContent{Text: text}, role: roleUser, text: text}}}
}

// Error returns a response that tells the agent the tool call failed, with a
// message the agent can read and act on, such as "City not found." Agents see
// tool errors and may retry with different input.
func Error(message string) *Response {
	r := Text(message)
	r.isError = true

	return r
}

// JSON returns a response holding value as structured content, plus the same
// value encoded as text for clients that only read text. JSON panics if value
// can't be encoded, which is a programming error.
func JSON(value any) *Response {
	encoded, err := json.Marshal(value)
	if err != nil {
		panic(fmt.Sprintf("mcp: JSON response can't encode %T: %v", value, err))
	}
	r := Text(string(encoded))
	r.structured = value

	return r
}

// Image returns a response holding an image, such as a chart a tool rendered.
func Image(data []byte, mimeType string) *Response {
	return &Response{parts: []part{{content: &sdk.ImageContent{Data: data, MIMEType: mimeType}, role: roleUser, blob: data, mime: mimeType}}}
}

// Audio returns a response holding audio.
func Audio(data []byte, mimeType string) *Response {
	return &Response{parts: []part{{content: &sdk.AudioContent{Data: data, MIMEType: mimeType}, role: roleUser, blob: data, mime: mimeType}}}
}

// Blob returns a response holding binary data. Resources use it to serve
// files, such as a PDF; tools should prefer [Image] or [Audio].
func Blob(data []byte, mimeType string) *Response {
	return &Response{parts: []part{{role: roleUser, blob: data, mime: mimeType}}}
}

const (
	roleUser      sdk.Role = "user"
	roleAssistant sdk.Role = "assistant"
)

// And returns a new response holding r's content followed by other's. The
// result is an error if either is, and keeps the last structured value.
func (r *Response) And(other *Response) *Response {
	joined := r.clone()
	joined.parts = append(joined.parts, other.parts...)
	joined.isError = r.isError || other.isError
	if other.structured != nil {
		joined.structured = other.structured
	}
	for k, v := range other.meta {
		joined.meta[k] = v // joined.meta is clone's fresh copy
	}

	return joined
}

// AsAssistant returns a copy of r spoken by the assistant. Prompts use it to
// seed the conversation with what the assistant said; content is spoken by
// the user otherwise.
func (r *Response) AsAssistant() *Response {
	c := r.clone()
	for i := range c.parts {
		c.parts[i].role = roleAssistant
	}

	return c
}

// WithMeta returns a copy of r carrying key in its _meta object.
func (r *Response) WithMeta(key string, value any) *Response {
	c := r.clone()
	c.meta = withKey(c.meta, key, value)

	return c
}

// IsError reports whether r tells the agent the call failed.
func (r *Response) IsError() bool { return r.isError }

func (r *Response) clone() *Response {
	c := *r
	c.parts = append([]part(nil), r.parts...)
	c.meta = withKey(r.meta, "", nil)

	return &c
}

func withKey(m map[string]any, key string, value any) map[string]any {
	out := make(map[string]any, len(m)+1)
	for k, v := range m {
		out[k] = v
	}
	if key != "" {
		out[key] = value
	}

	return out
}

func (r *Response) toolResult() *sdk.CallToolResult {
	result := &sdk.CallToolResult{IsError: r.isError, StructuredContent: r.structured, Content: []sdk.Content{}}
	for _, p := range r.parts {
		if p.content != nil {
			result.Content = append(result.Content, p.content)
		}
	}
	if len(r.meta) > 0 {
		result.Meta = r.meta
	}

	return result
}

func (r *Response) resourceResult(uri, defaultMIME string) *sdk.ReadResourceResult {
	result := &sdk.ReadResourceResult{}
	for _, p := range r.parts {
		mime := p.mime
		if mime == "" {
			mime = defaultMIME
		}
		contents := &sdk.ResourceContents{URI: uri, MIMEType: mime}
		if p.blob != nil {
			contents.Blob = p.blob
		} else {
			contents.Text = p.text
		}
		result.Contents = append(result.Contents, contents)
	}
	if len(r.meta) > 0 {
		result.Meta = r.meta
	}

	return result
}

func (r *Response) promptResult(description string) *sdk.GetPromptResult {
	result := &sdk.GetPromptResult{Description: description}
	for _, p := range r.parts {
		if p.content != nil {
			result.Messages = append(result.Messages, &sdk.PromptMessage{Role: p.role, Content: p.content})
		}
	}
	if len(r.meta) > 0 {
		result.Meta = r.meta
	}

	return result
}

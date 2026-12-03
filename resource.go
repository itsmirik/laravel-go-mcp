package mcp

import (
	"context"
	"fmt"
	"log/slog"
	"regexp"
	"strings"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

const defaultMIMEType = "text/plain"

// Resource is content an agent may read for context, such as your coding
// guidelines or one customer's record. Create one with [NewResource] or
// [NewResourceTemplate] and offer it with [Server.Resources].
type Resource struct {
	uri         string
	name        string
	description string
	spec        spec
	template    *regexp.Regexp
	params      []string
	handle      func(ctx context.Context, r *ResourceRequest) (*Response, error)
}

// ResourceRequest is a request to read a resource.
type ResourceRequest struct {
	// URI is the URI the agent asked for.
	URI    string
	params map[string]string
}

// Param returns the value of the template variable name in the requested
// URI, such as "samarkand" for {city} in "weather://cities/{city}", or "" if
// the resource has no such variable.
func (r *ResourceRequest) Param(name string) string {
	return r.params[name]
}

// NewResource returns a resource served at a fixed uri, such as
// "app://guidelines". The content is plain text unless you pass [MIMEType].
//
// NewResource panics if uri or name is empty.
func NewResource(uri, name, description string, handle func(ctx context.Context, r *ResourceRequest) (*Response, error), opts ...Option) *Resource {
	mustResource(uri, name)

	return &Resource{uri: uri, name: name, description: description, spec: newSpec(opts), handle: handle}
}

// NewResourceTemplate returns a family of resources whose uriTemplate holds
// {variables}, such as "app://customers/{id}". Agents read one member by
// filling in the variables, and handle reads them with [ResourceRequest.Param].
// A variable matches one path segment.
//
// NewResourceTemplate panics if uriTemplate has no variables, or uriTemplate
// or name is empty.
func NewResourceTemplate(uriTemplate, name, description string, handle func(ctx context.Context, r *ResourceRequest) (*Response, error), opts ...Option) *Resource {
	mustResource(uriTemplate, name)
	pattern, params := compileTemplate(uriTemplate)
	if len(params) == 0 {
		panic(fmt.Sprintf("mcp: resource template %q has no {variables}; use NewResource", uriTemplate))
	}

	return &Resource{uri: uriTemplate, name: name, description: description, spec: newSpec(opts), template: pattern, params: params, handle: handle}
}

func mustResource(uri, name string) {
	if uri == "" || name == "" {
		panic("mcp: a resource needs a URI and a name")
	}
}

var templateVariable = regexp.MustCompile(`\{([A-Za-z0-9_]+)\}`)

// compileTemplate turns a URI template into a regular expression matching
// its members, and returns the template's variable names in order.
func compileTemplate(uriTemplate string) (*regexp.Regexp, []string) {
	var params []string
	var b strings.Builder
	b.WriteString("^")
	last := 0
	for _, loc := range templateVariable.FindAllStringSubmatchIndex(uriTemplate, -1) {
		b.WriteString(regexp.QuoteMeta(uriTemplate[last:loc[0]]))
		b.WriteString(`([^/]+)`)
		params = append(params, uriTemplate[loc[2]:loc[3]])
		last = loc[1]
	}
	b.WriteString(regexp.QuoteMeta(uriTemplate[last:]))
	b.WriteString("$")

	return regexp.MustCompile(b.String()), params
}

func (r *Resource) mimeType() string {
	if r.spec.mimeType != "" {
		return r.spec.mimeType
	}

	return defaultMIMEType
}

func (r *Resource) request(uri string) (*ResourceRequest, bool) {
	if r.template == nil {
		return &ResourceRequest{URI: uri}, uri == r.uri
	}
	match := r.template.FindStringSubmatch(uri)
	if match == nil {
		return nil, false
	}
	params := make(map[string]string, len(r.params))
	for i, name := range r.params {
		params[name] = match[i+1]
	}

	return &ResourceRequest{URI: uri, params: params}, true
}

func (r *Resource) handler() sdk.ResourceHandler {
	return func(ctx context.Context, req *sdk.ReadResourceRequest) (*sdk.ReadResourceResult, error) {
		uri := req.Params.URI
		request, ok := r.request(uri)
		if !ok {
			return nil, sdk.ResourceNotFoundError(uri)
		}
		res, err := r.handle(ctx, request)
		if err != nil {
			slog.ErrorContext(ctx, "mcp resource failed", "resource", r.name, "uri", uri, "error", err)

			return nil, fmt.Errorf("resource %s could not be read", uri)
		}
		if res == nil {
			return nil, sdk.ResourceNotFoundError(uri)
		}

		return res.resourceResult(uri, r.mimeType()), nil
	}
}

func (r *Resource) add(s *sdk.Server) {
	if r.template != nil {
		s.AddResourceTemplate(&sdk.ResourceTemplate{
			URITemplate: r.uri, Name: r.name, Title: r.spec.title, Description: r.description, MIMEType: r.mimeType(),
		}, r.handler())

		return
	}
	s.AddResource(&sdk.Resource{
		URI: r.uri, Name: r.name, Title: r.spec.title, Description: r.description, MIMEType: r.mimeType(),
	}, r.handler())
}

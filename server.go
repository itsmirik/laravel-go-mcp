package mcp

import (
	"context"
	"fmt"
	"slices"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// Server is an MCP server: a named set of tools, resources, and prompts that
// agents connect to. Build one with [NewServer], then serve it over HTTP with
// [Package.Web] or to local agents with [Package.Local]:
//
//	weather := mcp.NewServer("Weather", "1.0.0").
//		Instructions("Answers questions about the weather.").
//		Tools(tools.CurrentWeather()).
//		Resources(resources.Guidelines()).
//		Prompts(prompts.DescribeWeather())
//
// Servers are immutable: each method returns a new server, so one server may
// be the base of several.
type Server struct {
	name         string
	version      string
	instructions string
	tools        []*Tool
	resources    []*Resource
	prompts      []*Prompt
}

// NewServer returns a server that introduces itself to agents with name and
// version. NewServer panics if name is empty.
func NewServer(name, version string) *Server {
	if name == "" {
		panic("mcp: a server needs a name")
	}

	return &Server{name: name, version: version}
}

// Name returns the server's name.
func (s *Server) Name() string { return s.name }

// Instructions returns a copy of s that tells agents how to use it, such as
// which tool to call first. Agents may add the text to their system prompt.
func (s *Server) Instructions(text string) *Server {
	c := s.clone()
	c.instructions = text

	return c
}

// Tools returns a copy of s offering tools as well. Tool names must be unique
// within a server.
func (s *Server) Tools(tools ...*Tool) *Server {
	c := s.clone()
	c.tools = append(c.tools, tools...)
	c.mustUnique()

	return c
}

// Resources returns a copy of s offering resources as well. Resource URIs
// must be unique within a server.
func (s *Server) Resources(resources ...*Resource) *Server {
	c := s.clone()
	c.resources = append(c.resources, resources...)
	c.mustUnique()

	return c
}

// Prompts returns a copy of s offering prompts as well. Prompt names must be
// unique within a server.
func (s *Server) Prompts(prompts ...*Prompt) *Server {
	c := s.clone()
	c.prompts = append(c.prompts, prompts...)
	c.mustUnique()

	return c
}

func (s *Server) clone() *Server {
	c := *s
	c.tools = slices.Clone(s.tools)
	c.resources = slices.Clone(s.resources)
	c.prompts = slices.Clone(s.prompts)

	return &c
}

// mustUnique panics on a duplicate tool, resource, or prompt, which is a
// programming error that would otherwise hide one of them from agents.
func (s *Server) mustUnique() {
	seen := map[string]bool{}
	check := func(kind, key string) {
		if seen[kind+key] {
			panic(fmt.Sprintf("mcp: server %q has two %ss named %q", s.name, kind, key))
		}
		seen[kind+key] = true
	}
	for _, t := range s.tools {
		check("tool", t.name)
	}
	for _, r := range s.resources {
		check("resource", r.uri)
	}
	for _, p := range s.prompts {
		check("prompt", p.name)
	}
}

// SDKServer returns the [sdk.Server] that serves s to a client whose requests
// carry ctx, offering only the primitives whose [When] condition allows ctx.
// Most applications never call it; [Package] and the mcptest package do.
func (s *Server) SDKServer(ctx context.Context) *sdk.Server {
	server := sdk.NewServer(&sdk.Implementation{Name: s.name, Version: s.version}, &sdk.ServerOptions{
		Instructions:      s.instructions,
		CompletionHandler: s.completionHandler(ctx),
	})
	for _, t := range s.tools {
		if t.spec.visible(ctx) {
			server.AddTool(t.definition(), t.handler())
		}
	}
	for _, r := range s.resources {
		if r.spec.visible(ctx) {
			r.add(server)
		}
	}
	for _, p := range s.prompts {
		if p.spec.visible(ctx) {
			server.AddPrompt(p.definition(), p.handler())
		}
	}

	return server
}

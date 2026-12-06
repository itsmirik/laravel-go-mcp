# Laravel MCP for Go

[![Go Reference](https://pkg.go.dev/badge/github.com/itsmirik/laravel-go-mcp.svg)](https://pkg.go.dev/github.com/itsmirik/laravel-go-mcp)
[![Tests](https://github.com/itsmirik/laravel-go-mcp/actions/workflows/test.yml/badge.svg)](https://github.com/itsmirik/laravel-go-mcp/actions/workflows/test.yml)

Let AI agents such as Claude, ChatGPT, and Cursor use your [Laravel for Go](https://laravel.com/go) application through the [Model Context Protocol](https://modelcontextprotocol.io). It is a port of [laravel/mcp](https://github.com/laravel/mcp), built on the official [MCP Go SDK](https://github.com/modelcontextprotocol/go-sdk).

```go
func forecast(ctx context.Context, in ForecastInput) (*mcp.Response, error) {
	return mcp.Text("Sunny in " + in.City), nil
}

weather := mcp.NewServer("Weather", "1.0.0").
	Tools(mcp.NewTool("forecast", "Forecast the weather for a city.", forecast, mcp.ReadOnly()))

laravel.Options{
	Packages: []laravel.Package{
		mcp.New().
			Web("/mcp/weather", weather, auth.Via(apitokens.User)). // remote agents, over HTTP
			Local("weather", weather),                              // local agents, over stdio
	},
}
```

> [!WARNING]
> Laravel for Go is in beta, and so is this package. It is a community package, not affiliated with the Laravel team. Pin a version and expect changes before v1.

## Installation

```shell
go get github.com/itsmirik/laravel-go-mcp
```

Requires Go 1.27 and Laravel for Go v0.1.

## Servers

A server is a named set of **tools** (actions an agent calls), **resources** (content an agent reads), and **prompts** (message templates a user picks). Servers are immutable, so one server can be the base of several:

```go
func Weather() *mcp.Server {
	return mcp.NewServer("Weather", "1.0.0").
		Instructions("Call forecast to answer weather questions.").
		Tools(Forecast()).
		Resources(Guidelines(), CityReport()).
		Prompts(DescribeWeather())
}
```

Install it in `bootstrap/app.go`:

- `Web(path, server, middleware...)` serves it over [streamable HTTP](https://modelcontextprotocol.io/specification/2025-06-18/basic/transports#streamable-http). Each request is answered on its own, so it scales across processes with no sticky sessions.
- `Local(handle, server)` serves it over stdio for agents on the same machine, started with `laravel mcp:start <handle>`.

## Tools

A tool's input is a struct. Its fields become the JSON schema the agent sees, and fields without `omitempty` are required. Add a `Rules` method to validate with Laravel's own rules:

```go
type ForecastInput struct {
	City string `json:"city" jsonschema:"The city to forecast"`
	Days int    `json:"days,omitempty" jsonschema:"How many days ahead, 1 to 7"`
}

func (in *ForecastInput) Rules() validation.Rules {
	return validation.For(in, rule.Field(&in.Days, rule.Min(0), rule.Max(7)))
}

func Forecast() *mcp.Tool {
	return mcp.NewTool("forecast", "Forecast the weather for a city.",
		func(ctx context.Context, in ForecastInput) (*mcp.Response, error) {
			report, err := weather.For(ctx, in.City, in.Days)
			if errors.Is(err, weather.ErrUnknownCity) {
				return mcp.Error("No city has that name."), nil // the agent reads this and can retry
			}
			if err != nil {
				return nil, err // logged; the agent gets a generic message, never your internals
			}

			return mcp.JSON(report), nil
		},
		mcp.Title("Weather forecast"), mcp.ReadOnly(), mcp.Idempotent())
}
```

Input that fails the schema or your rules never reaches the handler. The agent gets Laravel's messages, such as `days: The days field must not be greater than 7.`, and can correct itself.

| Response | Use |
| --- | --- |
| `mcp.Text(s)` | Plain text |
| `mcp.JSON(v)` | Structured content, plus the same JSON as text |
| `mcp.Error(s)` | A failure the agent should read |
| `mcp.Image(data, mime)`, `mcp.Audio(data, mime)` | Media |
| `mcp.Blob(data, mime)` | Binary resource content |
| `a.And(b)` | Several parts in one response |
| `r.WithMeta(key, v)` | Adds `_meta` |

**Annotations** tell clients how careful to be: `mcp.ReadOnly()`, `mcp.Destructive()`, `mcp.Idempotent()`, `mcp.OpenWorld()`.

**Conditional tools** are offered only when `mcp.When` allows the request, such as tools for administrators:

```go
mcp.NewTool("refund", "Refund an order.", refund,
	mcp.Destructive(),
	mcp.When(func(ctx context.Context) bool { return auth.User[models.User](ctx).IsAdmin }))
```

**Progress** keeps the agent informed during a long call. It does nothing when the client didn't ask for progress; over HTTP, a call that asks is answered as an event stream so updates arrive before the result:

```go
for i, row := range rows {
	if err := mcp.Progress(ctx, float64(i+1), float64(len(rows)), "Importing rows"); err != nil {
		return nil, err
	}
	// ...
}
```

A tool that returns a Go error or panics is logged, and the agent receives a generic failure, so a stdio server keeps running and no internals leak.

## Resources

```go
mcp.NewResource("weather://guidelines", "guidelines", "How to describe the weather.",
	func(ctx context.Context, r *mcp.ResourceRequest) (*mcp.Response, error) {
		return mcp.Text(guidelines), nil
	}, mcp.MIMEType("text/markdown"))

mcp.NewResourceTemplate("weather://cities/{city}", "city", "Today's report for one city.",
	func(ctx context.Context, r *mcp.ResourceRequest) (*mcp.Response, error) {
		return mcp.Text(report(r.Param("city"))), nil
	})
```

## Prompts

Each part of the response becomes one message, spoken by the user unless marked `AsAssistant`:

```go
mcp.NewPrompt("describe-weather", "Describe the weather in a given tone.",
	func(ctx context.Context, args mcp.PromptArguments) (*mcp.Response, error) {
		return mcp.Text("You are a " + args.Get("tone") + " forecaster.").AsAssistant().
			And(mcp.Text("Describe today's weather.")), nil
	},
	mcp.Argument("tone", "The tone to use, such as cheerful", true))
```

## Completions

Prompts and resource templates can suggest argument values while the user types. `CompleteFrom` matches a fixed list by prefix, ignoring case; `Complete` runs your function, which also receives the arguments filled in so far:

```go
mcp.NewPrompt("describe-weather", "Describe a city's weather.", describe,
	mcp.Argument("city", "The city", true),
	mcp.Argument("tone", "The tone to use", false),
	mcp.CompleteFrom("tone", "cheerful", "formal", "pirate"),
	mcp.Complete("city", func(ctx context.Context, value string, filled map[string]string) []string {
		return cities.Starting(ctx, value)
	}))

mcp.NewResourceTemplate("weather://cities/{city}", "city", "Today's report for one city.", report,
	mcp.CompleteFrom("city", "Tashkent", "Samarkand", "Bukhara"))
```

The server advertises the `completions` capability only when something completes. Clients get at most 100 values, with `total` and `hasMore`.

## Authentication

`Web` routes skip the web group's session and CSRF middleware, as a webhook does, so protect them with middleware. A [request guard](https://laravel.com/go/docs/authentication#stateless-authentication) authenticates agents by bearer token, and tools read the caller with `auth.User`:

```go
mcp.New().Web("/mcp/orders", servers.Orders(), auth.Via(apitokens.User), auth.Authenticate{})

func listOrders(ctx context.Context, _ struct{}) (*mcp.Response, error) {
	user := auth.User[models.User](ctx)
	// ...
}
```

### OAuth

To let agents such as Claude sign users in on their own, name the OAuth authorization servers that issue your tokens:

```go
mcp.New().
	Web("/mcp/orders", servers.Orders(), auth.Via(tokens.User), auth.Authenticate{}).
	ProtectedResource([]string{"https://auth.example.com"}, "orders:read")
```

Each web server then publishes [OAuth protected resource metadata](https://datatracker.ietf.org/doc/html/rfc9728) at `/.well-known/oauth-protected-resource/mcp/orders` (and the app at `/.well-known/oauth-protected-resource`). A 401 from your middleware gets a `WWW-Authenticate: Bearer resource_metadata="…", scope="…"` header, as the [MCP authorization spec](https://modelcontextprotocol.io/specification/2025-06-18/basic/authorization) requires. Your middleware still verifies the tokens.

## Connecting agents

Claude Code, over HTTP:

```shell
claude mcp add --transport http weather https://example.com/mcp/weather --header "Authorization: Bearer $TOKEN"
```

Claude Code, over stdio (build your app first, or use `go run .`):

```shell
claude mcp add weather -- /path/to/your-app mcp:start weather
```

A stdio server speaks the protocol on stdout, so `mcp:start` refuses to run if `LOG_CHANNEL` includes `stdout`. The default, `stderr`, is safe.

## Commands

| Command | Does |
| --- | --- |
| `mcp:start <handle>` | Serves a local server over stdio |
| `mcp:list` | Lists installed servers and what each offers |
| `mcp:inspector <handle or URL>` | Opens the [MCP Inspector](https://github.com/modelcontextprotocol/inspector) (needs `npx`) |
| `make:mcp-server <name>` | Creates `mcp/servers/<name>.go` and shows how to install it |
| `make:mcp-tool <name>` | Creates `mcp/tools/<name>.go`: an input struct with Laravel rules, and a handler |
| `make:mcp-resource <name>` | Creates `mcp/resources/<name>.go` |
| `make:mcp-prompt <name>` | Creates `mcp/prompts/<name>.go` |

Names may be `CurrentWeather` or `current-weather`; the tool is then offered to agents as `current-weather`. The make commands never overwrite a file.

## Testing

`mcptest` connects a real MCP client to your server in memory. Pass a `laraveltest` client's context, and tools see your database, configuration, and acting user:

```go
func TestForecast(t *testing.T) {
	app := tests.New(t).ActingAs(user)
	client := mcptest.Connect(t, app.Context(), servers.Weather())

	client.CallTool("forecast", map[string]any{"city": "Tashkent"}).
		AssertOk().
		AssertSee("Tashkent")

	client.CallTool("forecast", map[string]any{"city": "Tashkent", "days": 30}).
		AssertError().
		AssertSee("days")

	client.AssertToolMissing("refund")
}
```

`CallTool` asks for progress, so `result.Progress()` and `AssertProgress(n)` check what a tool reported. `CompletePrompt` and `CompleteResource` return suggestions.

## Compared with laravel/mcp

| laravel/mcp | Here |
| --- | --- |
| Tools, resources, resource templates, prompts | ✅ |
| `Mcp::web`, `Mcp::local` | ✅ `Web`, `Local` |
| Input schema and validation | ✅ inferred schema plus Laravel rules |
| Annotations, `shouldRegister` | ✅ options, `When` |
| Text, structured, error, image, audio, blob responses | ✅ |
| Middleware and token auth | ✅ |
| Test helpers | ✅ `mcptest` |
| `mcp:start`, `mcp:inspector` | ✅ |
| `make:mcp-*` generators | ✅ server, tool, resource, prompt |
| Streaming progress notifications | ✅ `mcp.Progress` |
| Completions | ✅ `Complete`, `CompleteFrom` |
| OAuth protected resource metadata, `WWW-Authenticate` | ✅ `ProtectedResource` |
| OAuth 2.1 authorization server (Passport) | Planned; use any external authorization server |
| MCP Apps, MCP client | Planned |

## Example

[`examples/weather`](examples/weather) is a complete application:

```shell
go run ./examples/weather mcp:list
go run ./examples/weather serve
```

## License

MIT. See [LICENSE](LICENSE).

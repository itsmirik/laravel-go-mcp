package mcp_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"

	mcp "github.com/itsmirik/laravel-go-mcp"
	"github.com/itsmirik/laravel-go-mcp/mcptest"
)

type weatherInput struct {
	Location string `json:"location" jsonschema:"The city to get the weather for"`
	Units    string `json:"units,omitempty" jsonschema:"celsius or fahrenheit"`
}

func (in *weatherInput) Rules() validation.Rules {
	return validation.For(in,
		rule.Field(&in.Location, rule.Max(50)),
		rule.Field(&in.Units, rule.In("celsius", "fahrenheit")),
	)
}

func currentWeather(_ context.Context, in weatherInput) (*mcp.Response, error) {
	return mcp.Text("It is sunny in " + in.Location), nil
}

func weatherServer() *mcp.Server {
	return mcp.NewServer("Weather", "1.0.0").
		Instructions("Answers questions about the weather.").
		Tools(
			mcp.NewTool("current-weather", "Get the current weather for a city.", currentWeather,
				mcp.Title("Current weather"), mcp.ReadOnly(), mcp.Idempotent()),
		)
}

func TestToolReturnsText(t *testing.T) {
	client := mcptest.Connect(t, t.Context(), weatherServer())

	client.CallTool("current-weather", map[string]any{"location": "Tashkent"}).
		AssertOk().
		AssertSee("It is sunny in Tashkent")
}

func TestToolListsInferredSchemaAndAnnotations(t *testing.T) {
	client := mcptest.Connect(t, t.Context(), weatherServer())

	tool := client.Tool("current-weather")

	if tool.Description != "Get the current weather for a city." {
		t.Fatalf("description = %q", tool.Description)
	}
	if tool.Annotations == nil || !tool.Annotations.ReadOnlyHint || !tool.Annotations.IdempotentHint {
		t.Fatalf("annotations = %+v, want read-only and idempotent", tool.Annotations)
	}
	if tool.Annotations.Title != "Current weather" {
		t.Fatalf("title = %q", tool.Annotations.Title)
	}
	schema := mcptest.JSON(t, tool.InputSchema)
	for _, want := range []string{`"location"`, `"required":["location"]`, "The city to get the weather for"} {
		if !strings.Contains(schema, want) {
			t.Fatalf("schema %s does not contain %s", schema, want)
		}
	}
}

func TestToolRejectsInputFailingSchema(t *testing.T) {
	client := mcptest.Connect(t, t.Context(), weatherServer())

	client.CallTool("current-weather", map[string]any{}).
		AssertError().
		AssertSee("location")
}

func TestToolRejectsInputFailingLaravelRules(t *testing.T) {
	client := mcptest.Connect(t, t.Context(), weatherServer())

	client.CallTool("current-weather", map[string]any{"location": "Tashkent", "units": "kelvin"}).
		AssertError().
		AssertSee("units")
}

func TestToolErrorResponseIsReturnedToAgent(t *testing.T) {
	server := mcp.NewServer("S", "1").Tools(
		mcp.NewTool("fail", "Always fails.", func(context.Context, struct{}) (*mcp.Response, error) {
			return mcp.Error("City not found."), nil
		}),
	)

	mcptest.Connect(t, t.Context(), server).
		CallTool("fail", nil).
		AssertError().
		AssertSee("City not found.")
}

func TestToolGoErrorIsHiddenFromAgent(t *testing.T) {
	server := mcp.NewServer("S", "1").Tools(
		mcp.NewTool("boom", "Fails internally.", func(context.Context, struct{}) (*mcp.Response, error) {
			return nil, errors.New("dial tcp 10.0.0.5:5432: secret internals")
		}),
	)

	result := mcptest.Connect(t, t.Context(), server).CallTool("boom", nil).AssertError()

	result.AssertSee("The tool failed")
	result.AssertDontSee("10.0.0.5")
}

func TestJSONResponseReturnsStructuredContent(t *testing.T) {
	type forecast struct {
		Days []string `json:"days"`
	}
	server := mcp.NewServer("S", "1").Tools(
		mcp.NewTool("forecast", "Forecast.", func(context.Context, struct{}) (*mcp.Response, error) {
			return mcp.JSON(forecast{Days: []string{"mon", "tue"}}), nil
		}),
	)

	result := mcptest.Connect(t, t.Context(), server).CallTool("forecast", nil).AssertOk()

	result.AssertSee(`"days":["mon","tue"]`)
	if got := mcptest.JSON(t, result.Structured()); got != `{"days":["mon","tue"]}` {
		t.Fatalf("structured = %s", got)
	}
}

func TestResponsesCombineContent(t *testing.T) {
	server := mcp.NewServer("S", "1").Tools(
		mcp.NewTool("two", "Two parts.", func(context.Context, struct{}) (*mcp.Response, error) {
			return mcp.Text("first").And(mcp.Text("second")), nil
		}),
	)

	result := mcptest.Connect(t, t.Context(), server).CallTool("two", nil).AssertOk()

	if n := len(result.Content()); n != 2 {
		t.Fatalf("content parts = %d, want 2", n)
	}
}

func TestWhenHidesToolsConditionally(t *testing.T) {
	type flagKey struct{}
	server := mcp.NewServer("S", "1").Tools(
		mcp.NewTool("admin", "Admin only.", func(context.Context, struct{}) (*mcp.Response, error) {
			return mcp.Text("ok"), nil
		}, mcp.When(func(ctx context.Context) bool { return ctx.Value(flagKey{}) == true })),
	)

	mcptest.Connect(t, t.Context(), server).AssertToolMissing("admin")

	admin := context.WithValue(t.Context(), flagKey{}, true)
	mcptest.Connect(t, admin, server).AssertToolListed("admin")
}

func TestToolHandlerReceivesCallerContext(t *testing.T) {
	type userKey struct{}
	server := mcp.NewServer("S", "1").Tools(
		mcp.NewTool("whoami", "Who am I.", func(ctx context.Context, _ struct{}) (*mcp.Response, error) {
			name, _ := ctx.Value(userKey{}).(string)
			return mcp.Text("you are " + name), nil
		}),
	)
	ctx := context.WithValue(t.Context(), userKey{}, "mirik")

	mcptest.Connect(t, ctx, server).CallTool("whoami", nil).AssertSee("you are mirik")
}

func TestResourceIsReadable(t *testing.T) {
	server := mcp.NewServer("S", "1").Resources(
		mcp.NewResource("weather://guidelines", "guidelines", "How to describe weather.",
			func(context.Context, *mcp.ResourceRequest) (*mcp.Response, error) {
				return mcp.Text("Always mention the temperature."), nil
			}, mcp.MIMEType("text/markdown")),
	)
	client := mcptest.Connect(t, t.Context(), server)

	client.AssertResourceListed("weather://guidelines")
	client.ReadResource("weather://guidelines").AssertSee("Always mention the temperature.")
}

func TestResourceTemplateReceivesParams(t *testing.T) {
	server := mcp.NewServer("S", "1").Resources(
		mcp.NewResourceTemplate("weather://cities/{city}", "city", "Weather for one city.",
			func(_ context.Context, r *mcp.ResourceRequest) (*mcp.Response, error) {
				return mcp.Text("Report for " + r.Param("city")), nil
			}),
	)

	mcptest.Connect(t, t.Context(), server).
		ReadResource("weather://cities/samarkand").
		AssertSee("Report for samarkand")
}

func TestPromptRendersMessagesWithArguments(t *testing.T) {
	server := mcp.NewServer("S", "1").Prompts(
		mcp.NewPrompt("describe-weather", "Describe the weather.",
			func(_ context.Context, args mcp.PromptArguments) (*mcp.Response, error) {
				return mcp.Text("You are a " + args.Get("tone") + " forecaster.").AsAssistant().
					And(mcp.Text("Describe today's weather.")), nil
			},
			mcp.Argument("tone", "The tone to use.", true)),
	)
	client := mcptest.Connect(t, t.Context(), server)

	result := client.GetPrompt("describe-weather", map[string]string{"tone": "cheerful"})

	result.AssertSee("You are a cheerful forecaster.")
	if roles := result.Roles(); strings.Join(roles, ",") != "assistant,user" {
		t.Fatalf("roles = %v", roles)
	}
}

func TestPromptRequiresRequiredArguments(t *testing.T) {
	server := mcp.NewServer("S", "1").Prompts(
		mcp.NewPrompt("p", "P.", func(context.Context, mcp.PromptArguments) (*mcp.Response, error) {
			return mcp.Text("x"), nil
		}, mcp.Argument("tone", "Tone.", true)),
	)

	err := mcptest.Connect(t, t.Context(), server).GetPromptErr("p", nil)

	if err == nil || !strings.Contains(err.Error(), "tone") {
		t.Fatalf("err = %v, want missing tone", err)
	}
}

func TestServerInstructionsAreSent(t *testing.T) {
	client := mcptest.Connect(t, t.Context(), weatherServer())

	if got := client.Instructions(); got != "Answers questions about the weather." {
		t.Fatalf("instructions = %q", got)
	}
}

func TestNewToolPanicsOnBadName(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("expected panic for empty name")
		}
	}()
	mcp.NewTool("", "d", func(context.Context, struct{}) (*mcp.Response, error) { return nil, nil })
}

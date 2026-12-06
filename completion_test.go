package mcp_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	mcp "github.com/itsmirik/laravel-go-mcp"
	"github.com/itsmirik/laravel-go-mcp/mcptest"
)

func noPrompt(context.Context, mcp.PromptArguments) (*mcp.Response, error) {
	return mcp.Text("ok"), nil
}

func noResource(context.Context, *mcp.ResourceRequest) (*mcp.Response, error) {
	return mcp.Text("ok"), nil
}

func completingServer() *mcp.Server {
	return mcp.NewServer("Complete", "1.0.0").
		Prompts(mcp.NewPrompt("forecast", "Forecast for a city.", noPrompt,
			mcp.Argument("city", "The city", true),
			mcp.Argument("units", "Units", false),
			mcp.CompleteFrom("units", "celsius", "fahrenheit", "kelvin"),
			mcp.Complete("city", func(_ context.Context, value string, filled map[string]string) []string {
				cities := []string{"Tashkent", "Termez", "Samarkand"}
				if filled["units"] == "kelvin" {
					cities = []string{"Tokyo"}
				}
				return slices.DeleteFunc(cities, func(c string) bool { return !strings.HasPrefix(c, value) })
			}),
		)).
		Resources(mcp.NewResourceTemplate("weather://cities/{city}", "city-weather", "Weather by city.", noResource,
			mcp.CompleteFrom("city", "Bukhara", "Buka", "Andijan"),
		))
}

func TestCompletesPromptArgumentFromValues(t *testing.T) {
	client := mcptest.Connect(t, t.Context(), completingServer())

	got := client.CompletePrompt("forecast", "units", "f", nil)

	if !slices.Equal(got, []string{"fahrenheit"}) {
		t.Fatalf("completion = %v", got)
	}
}

func TestCompletionMatchingIgnoresCase(t *testing.T) {
	client := mcptest.Connect(t, t.Context(), completingServer())

	got := client.CompleteResource("weather://cities/{city}", "city", "bu", nil)

	if !slices.Equal(got, []string{"Bukhara", "Buka"}) {
		t.Fatalf("completion = %v", got)
	}
}

func TestCompletesWithFunctionAndContext(t *testing.T) {
	client := mcptest.Connect(t, t.Context(), completingServer())

	if got := client.CompletePrompt("forecast", "city", "T", nil); !slices.Equal(got, []string{"Tashkent", "Termez"}) {
		t.Fatalf("completion = %v", got)
	}
	if got := client.CompletePrompt("forecast", "city", "T", map[string]string{"units": "kelvin"}); !slices.Equal(got, []string{"Tokyo"}) {
		t.Fatalf("completion with context = %v", got)
	}
}

func TestCompletionOfUnknownArgumentIsEmpty(t *testing.T) {
	client := mcptest.Connect(t, t.Context(), completingServer())

	if got := client.CompletePrompt("forecast", "nope", "", nil); len(got) != 0 {
		t.Fatalf("completion = %v, want none", got)
	}
}

func TestCompletionOfUnknownPromptFails(t *testing.T) {
	client := mcptest.Connect(t, t.Context(), completingServer())

	if err := client.CompleteErr("ref/prompt", "nope", "city", ""); err == nil {
		t.Fatal("completing an unknown prompt succeeded")
	}
}

func TestCompletionCapsAtOneHundredValues(t *testing.T) {
	values := make([]string, 150)
	for i := range values {
		values[i] = "v" + strings.Repeat("x", i)
	}
	server := mcp.NewServer("Many", "1.0.0").Prompts(
		mcp.NewPrompt("many", "Many values.", noPrompt, mcp.Argument("v", "", false), mcp.CompleteFrom("v", values...)),
	)
	client := mcptest.Connect(t, t.Context(), server)

	result := client.Completion("ref/prompt", "many", "v", "v", nil)

	if len(result.Values) != 100 || result.Total != 150 || !result.HasMore {
		t.Fatalf("values=%d total=%d hasMore=%v", len(result.Values), result.Total, result.HasMore)
	}
}

func TestServerWithoutCompletionsDoesNotAdvertiseThem(t *testing.T) {
	client := mcptest.Connect(t, t.Context(), weatherServer())

	if client.Capabilities().Completions != nil {
		t.Fatal("server advertises completions it can't give")
	}
	withCompletions := mcptest.Connect(t, t.Context(), completingServer())
	if withCompletions.Capabilities().Completions == nil {
		t.Fatal("server doesn't advertise its completions")
	}
}

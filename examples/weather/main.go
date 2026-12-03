// Command weather is a minimal Laravel for Go application serving an MCP
// server over HTTP at /mcp/weather and over stdio as the "weather" handle.
//
//	go run ./examples/weather serve
//	go run ./examples/weather mcp:start weather
package main

import (
	"context"
	"fmt"

	laravel "go.laravel.com"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"

	mcp "github.com/itsmirik/laravel-go-mcp"
)

// ForecastInput is the forecast tool's input. Its fields become the tool's
// JSON schema, and Rules adds Laravel validation on top.
type ForecastInput struct {
	City string `json:"city" jsonschema:"The city to forecast"`
	Days int    `json:"days,omitempty" jsonschema:"How many days ahead, 1 to 7"`
}

// Rules validates the input with Laravel's validation rules.
func (in *ForecastInput) Rules() validation.Rules {
	return validation.For(in, rule.Field(&in.Days, rule.Min(0), rule.Max(7)))
}

func forecast(_ context.Context, in ForecastInput) (*mcp.Response, error) {
	days := max(in.Days, 1)

	return mcp.Text(fmt.Sprintf("%s: sunny for the next %d day(s).", in.City, days)), nil
}

func weather() *mcp.Server {
	return mcp.NewServer("Weather", "1.0.0").
		Instructions("Call forecast to answer weather questions.").
		Tools(mcp.NewTool("forecast", "Forecast the weather for a city.", forecast, mcp.ReadOnly()))
}

func main() {
	laravel.Run(laravel.Options{
		Packages: []laravel.Package{
			mcp.New().Web("/mcp/weather", weather()).Local("weather", weather()),
		},
	})
}

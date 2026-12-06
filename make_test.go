package mcp_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	laravel "go.laravel.com"
	"go.laravel.com/laraveltest"

	mcp "github.com/itsmirik/laravel-go-mcp"
)

// makeApp returns an application whose base path is a new directory.
func makeApp(t *testing.T) (*laraveltest.Client, string) {
	t.Helper()
	base := t.TempDir()
	app := laraveltest.New(t, laravel.Options{Packages: []laravel.Package{mcp.New()}},
		laraveltest.Env(map[string]string{"APP_BASE_PATH": base}))

	return app, base
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading %s: %v", path, err)
	}

	return string(data)
}

func TestMakeToolCreatesATool(t *testing.T) {
	app, base := makeApp(t)

	app.Command("make:mcp-tool CurrentWeather").
		AssertSuccessful().
		AssertErrorOutputContains("mcp/tools/current_weather.go")

	source := readFile(t, filepath.Join(base, "mcp", "tools", "current_weather.go"))
	for _, want := range []string{"package tools", "func CurrentWeather() *mcp.Tool", `mcp.NewTool("current-weather"`, "type CurrentWeatherInput struct"} {
		if !strings.Contains(source, want) {
			t.Fatalf("tool source lacks %q:\n%s", want, source)
		}
	}
}

func TestMakeToolAcceptsAKebabName(t *testing.T) {
	app, base := makeApp(t)

	app.Command("make:mcp-tool current-weather").AssertSuccessful()

	if source := readFile(t, filepath.Join(base, "mcp", "tools", "current_weather.go")); !strings.Contains(source, "func CurrentWeather()") {
		t.Fatalf("source = %s", source)
	}
}

func TestMakeResourceCreatesAResource(t *testing.T) {
	app, base := makeApp(t)

	app.Command("make:mcp-resource WeatherGuidelines").AssertSuccessful()

	source := readFile(t, filepath.Join(base, "mcp", "resources", "weather_guidelines.go"))
	if !strings.Contains(source, "func WeatherGuidelines() *mcp.Resource") || !strings.Contains(source, `"app://weather-guidelines"`) {
		t.Fatalf("resource source:\n%s", source)
	}
}

func TestMakePromptCreatesAPrompt(t *testing.T) {
	app, base := makeApp(t)

	app.Command("make:mcp-prompt DescribeWeather").AssertSuccessful()

	source := readFile(t, filepath.Join(base, "mcp", "prompts", "describe_weather.go"))
	if !strings.Contains(source, "func DescribeWeather() *mcp.Prompt") || !strings.Contains(source, `mcp.NewPrompt("describe-weather"`) {
		t.Fatalf("prompt source:\n%s", source)
	}
}

func TestMakeServerCreatesAServerAndExplainsInstalling(t *testing.T) {
	app, base := makeApp(t)

	app.Command("make:mcp-server Weather").
		AssertSuccessful().
		AssertErrorOutputContains(`Web("/mcp/weather", servers.Weather())`)

	source := readFile(t, filepath.Join(base, "mcp", "servers", "weather.go"))
	if !strings.Contains(source, "func Weather() *mcp.Server") || !strings.Contains(source, `mcp.NewServer("Weather"`) {
		t.Fatalf("server source:\n%s", source)
	}
}

func TestMakeRefusesToOverwrite(t *testing.T) {
	app, base := makeApp(t)
	app.Command("make:mcp-tool CurrentWeather").AssertSuccessful()
	path := filepath.Join(base, "mcp", "tools", "current_weather.go")
	if err := os.WriteFile(path, []byte("package tools // mine\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	app.Command("make:mcp-tool CurrentWeather").AssertFailed().AssertErrorOutputContains("already exists")

	if got := readFile(t, path); got != "package tools // mine\n" {
		t.Fatalf("file was overwritten: %s", got)
	}
}

func TestMakeRejectsInvalidNames(t *testing.T) {
	app, _ := makeApp(t)

	for _, name := range []string{"1Weather", "bad.name", "WeatherTest"} {
		app.Command("make:mcp-tool " + name).AssertFailed()
	}
}

// TestGeneratedCodeCompiles builds every stub inside a scratch application
// that uses this module, so a stub can't drift from the package's API.
func TestGeneratedCodeCompiles(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a scratch module")
	}
	app, base := makeApp(t)
	for _, command := range []string{"make:mcp-tool CurrentWeather", "make:mcp-resource WeatherGuidelines", "make:mcp-prompt DescribeWeather", "make:mcp-server Weather"} {
		app.Command(command).AssertSuccessful()
	}
	repo, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	goMod := "module example.com/app\n\ngo " + strings.TrimPrefix(runtime.Version(), "go") + "\n\n" +
		"require github.com/itsmirik/laravel-go-mcp v0.0.0\n\nreplace github.com/itsmirik/laravel-go-mcp => " + repo + "\n"
	if err := os.WriteFile(filepath.Join(base, "go.mod"), []byte(goMod), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(base, "go.sum"), []byte(readFile(t, filepath.Join(repo, "go.sum"))), 0o644); err != nil {
		t.Fatal(err)
	}

	build := exec.CommandContext(t.Context(), "go", "vet", "./...")
	build.Dir = base
	build.Env = append(os.Environ(), "GOFLAGS=-mod=mod", "GOTOOLCHAIN=local")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("generated code doesn't build: %v\n%s", err, out)
	}
}

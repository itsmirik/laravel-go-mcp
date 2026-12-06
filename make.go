package mcp

import (
	"context"
	"errors"
	"fmt"
	"go/format"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	laravel "go.laravel.com"
	"go.laravel.com/console"
	"go.laravel.com/str"
)

// makeNamePattern matches the names make:mcp-* accepts, such as
// CurrentWeather or current-weather.
var makeNamePattern = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9]*(?:[_-][A-Za-z0-9]+)*$`)

// stubNames are the names a stub is filled in with.
type stubNames struct {
	Type  string // CurrentWeather: the constructor and file's type.
	Kebab string // current-weather: the name agents see.
	Title string // Current Weather: a server's display name.
}

// makeCommand writes a new tool, resource, prompt, or server to
// mcp/<kind>s beneath the application's base path, as laravel/mcp's
// make:mcp-* commands do under app/Mcp.
type makeCommand struct {
	kind     string
	basePath string
	stub     string
	// installHint, if set, is printed after the file is created, with %[1]s
	// for the kebab name and %[2]s for the type.
	installHint string
}

func makeCommands(basePath string) []laravel.Command {
	return []laravel.Command{
		&makeCommand{kind: "tool", basePath: basePath, stub: toolStub},
		&makeCommand{kind: "resource", basePath: basePath, stub: resourceStub},
		&makeCommand{kind: "prompt", basePath: basePath, stub: promptStub},
		&makeCommand{kind: "server", basePath: basePath, stub: serverStub, installHint: serverInstallHint},
	}
}

func (m *makeCommand) Name() string        { return "make:mcp-" + m.kind }
func (m *makeCommand) Description() string { return "Create an MCP " + m.kind }

func (m *makeCommand) Arguments() []laravel.Argument {
	return []laravel.Argument{{Name: "NAME", Description: "The " + m.kind + "'s name, such as CurrentWeather or current-weather", Required: true}}
}

func (m *makeCommand) Run(_ context.Context, c *console.Console) error {
	names, err := namesFor(c.Args[0])
	if err != nil {
		return err
	}
	pkg := m.kind + "s"
	file := filepath.ToSlash(filepath.Join("mcp", pkg, str.Snake(names.Type)+".go"))
	path := filepath.Join(m.basePath, filepath.FromSlash(file))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	err = createFile(path, render(m.stub, pkg, names))
	if errors.Is(err, fs.ErrExist) {
		return fmt.Errorf("an MCP %s already exists in `%s`", m.kind, file)
	}
	if err != nil {
		return err
	}
	c.Success(fmt.Sprintf("MCP %s created at `%s`.", m.kind, file))
	if m.installHint != "" {
		c.Info(fmt.Sprintf(m.installHint, names.Kebab, names.Type))
	}

	return nil
}

// namesFor returns the names a stub needs for name, or an error explaining
// why name can't be used.
func namesFor(name string) (stubNames, error) {
	name = strings.TrimSpace(name)
	if !makeNamePattern.MatchString(name) {
		return stubNames{}, fmt.Errorf("the name `%s` needs to start with a letter and have only letters, digits, dashes, and underscores", name)
	}
	typeName := str.Studly(name)
	if !strings.ContainsAny(name, "-_") {
		typeName = strings.ToUpper(name[:1]) + name[1:]
	}
	if strings.HasSuffix(str.Snake(typeName), "_test") {
		return stubNames{}, fmt.Errorf("the name `%s` can't end in `test`, since Go builds files ending in `_test.go` only for tests", name)
	}

	return stubNames{Type: typeName, Kebab: str.Kebab(typeName), Title: str.Headline(typeName)}, nil
}

// render fills in a stub and formats it as Go source.
func render(stub, pkg string, names stubNames) []byte {
	source := strings.NewReplacer(
		"{{package}}", pkg,
		"{{Type}}", names.Type,
		"{{kebab}}", names.Kebab,
		"{{Title}}", names.Title,
	).Replace(stub)
	formatted, err := format.Source([]byte(source))
	if err != nil {
		panic("mcp: a make:mcp-* stub doesn't parse: " + err.Error())
	}

	return formatted
}

// createFile writes data to a new file at path. Its error matches
// [fs.ErrExist] when there's a file at path already.
func createFile(path string, data []byte) error {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	_, err = file.Write(data)

	return errors.Join(err, file.Close())
}

const serverInstallHint = "Install it in `bootstrap/app.go`: mcp.New().Web(\"/mcp/%[1]s\", servers.%[2]s()) or .Local(\"%[1]s\", servers.%[2]s())."

const toolStub = `package {{package}}

import (
	"context"

	mcp "github.com/itsmirik/laravel-go-mcp"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
)

// {{Type}}Input is the {{kebab}} tool's input. Each field is a parameter
// agents fill in: the json tag names it, the jsonschema tag describes it,
// and fields without omitempty are required.
type {{Type}}Input struct {
	Query string ` + "`" + `json:"query" jsonschema:"Describe the parameter"` + "`" + `
}

// Rules validates the input with Laravel's validation rules before the tool
// runs. Agents read the messages and correct themselves.
func (in *{{Type}}Input) Rules() validation.Rules {
	return validation.For(in, rule.Field(&in.Query, rule.Max(255)))
}

// {{Type}} returns the {{kebab}} tool. Offer it with Server.Tools.
func {{Type}}() *mcp.Tool {
	return mcp.NewTool("{{kebab}}", "Describe what the tool does and when to use it.", handle{{Type}})
}

func handle{{Type}}(ctx context.Context, in {{Type}}Input) (*mcp.Response, error) {
	return mcp.Text("You asked for " + in.Query), nil
}
`

const resourceStub = `package {{package}}

import (
	"context"

	mcp "github.com/itsmirik/laravel-go-mcp"
)

// {{Type}} returns the {{kebab}} resource. Offer it with Server.Resources.
func {{Type}}() *mcp.Resource {
	return mcp.NewResource("app://{{kebab}}", "{{kebab}}", "Describe what the resource holds.", read{{Type}})
}

func read{{Type}}(ctx context.Context, r *mcp.ResourceRequest) (*mcp.Response, error) {
	return mcp.Text("The resource's content."), nil
}
`

const promptStub = `package {{package}}

import (
	"context"

	mcp "github.com/itsmirik/laravel-go-mcp"
)

// {{Type}} returns the {{kebab}} prompt. Offer it with Server.Prompts.
func {{Type}}() *mcp.Prompt {
	return mcp.NewPrompt("{{kebab}}", "Describe what the prompt is for.", build{{Type}},
		mcp.Argument("topic", "Describe the argument", true))
}

func build{{Type}}(ctx context.Context, args mcp.PromptArguments) (*mcp.Response, error) {
	return mcp.Text("Write about " + args.Get("topic") + "."), nil
}
`

const serverStub = `package {{package}}

import (
	mcp "github.com/itsmirik/laravel-go-mcp"
)

// {{Type}} returns the {{Title}} MCP server. Install it in bootstrap/app.go
// with mcp.New().Web or mcp.New().Local.
func {{Type}}() *mcp.Server {
	return mcp.NewServer("{{Title}}", "1.0.0").
		Instructions("Tell agents what this server is for and which tool to call first.").
		Tools().
		Resources().
		Prompts()
}
`

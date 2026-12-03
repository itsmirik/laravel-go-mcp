package mcp_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	mcp "github.com/itsmirik/laravel-go-mcp"
	"github.com/itsmirik/laravel-go-mcp/mcptest"
)

func TestResponseMethodsReturnCopies(t *testing.T) {
	base := mcp.Text("hello")

	_ = base.WithMeta("k", "v")
	_ = base.AsAssistant()
	_ = base.And(mcp.Error("oops"))

	if base.IsError() {
		t.Fatal("And changed the original response")
	}
	if !base.And(mcp.Error("oops")).IsError() {
		t.Fatal("joined response should be an error")
	}
}

func TestToolReturnsImageAudioAndMeta(t *testing.T) {
	server := mcp.NewServer("S", "1").Tools(
		mcp.NewTool("media", "Media.", func(context.Context, struct{}) (*mcp.Response, error) {
			return mcp.Image([]byte{1, 2}, "image/png").And(mcp.Audio([]byte{3}, "audio/wav")).WithMeta("source", "test"), nil
		}),
	)

	content := mcptest.Connect(t, t.Context(), server).CallTool("media", nil).AssertOk().Content()

	if img, ok := content[0].(*sdk.ImageContent); !ok || img.MIMEType != "image/png" {
		t.Fatalf("first part = %#v, want png image", content[0])
	}
	if _, ok := content[1].(*sdk.AudioContent); !ok {
		t.Fatalf("second part = %#v, want audio", content[1])
	}
}

func TestDestructiveAndOpenWorldHints(t *testing.T) {
	server := mcp.NewServer("S", "1").Tools(
		mcp.NewTool("delete-city", "Delete.", func(context.Context, struct{}) (*mcp.Response, error) {
			return mcp.Text("gone"), nil
		}, mcp.Destructive(), mcp.OpenWorld()),
	)

	a := mcptest.Connect(t, t.Context(), server).Tool("delete-city").Annotations

	if a.DestructiveHint == nil || !*a.DestructiveHint || a.OpenWorldHint == nil || !*a.OpenWorldHint {
		t.Fatalf("annotations = %+v", a)
	}
}

func TestBlobResourceIsServedAsBinary(t *testing.T) {
	server := mcp.NewServer("S", "1").Resources(
		mcp.NewResource("app://logo", "logo", "Logo.", func(context.Context, *mcp.ResourceRequest) (*mcp.Response, error) {
			return mcp.Blob([]byte("PNG"), "image/png"), nil
		}),
	)

	result := mcptest.Connect(t, t.Context(), server).ReadResource("app://logo")

	if result.Text() != "" {
		t.Fatalf("blob served as text: %q", result.Text())
	}
}

func TestResourceErrorIsHiddenFromAgent(t *testing.T) {
	server := mcp.NewServer("S", "1").Resources(
		mcp.NewResource("app://secret", "secret", "Fails.", func(context.Context, *mcp.ResourceRequest) (*mcp.Response, error) {
			return nil, errors.New("password=hunter2")
		}),
	)

	err := mcptest.Connect(t, t.Context(), server).ReadResourceErr("app://secret")

	if err == nil || strings.Contains(err.Error(), "hunter2") {
		t.Fatalf("err = %v, want a generic error", err)
	}
}

func TestServerMethodsReturnCopies(t *testing.T) {
	base := mcp.NewServer("Base", "1")
	tool := mcp.NewTool("t", "T.", func(context.Context, struct{}) (*mcp.Response, error) { return mcp.Text("x"), nil })

	_ = base.Tools(tool)

	mcptest.Connect(t, t.Context(), base).AssertToolMissing("t")
}

func TestServerPanicsOnDuplicateTool(t *testing.T) {
	tool := mcp.NewTool("t", "T.", func(context.Context, struct{}) (*mcp.Response, error) { return nil, nil })
	defer func() {
		if r := recover(); r == nil || !strings.Contains(r.(string), `"t"`) {
			t.Fatalf("recover = %v, want duplicate tool panic", r)
		}
	}()

	mcp.NewServer("S", "1").Tools(tool, tool)
}

func TestNewToolPanicsOnNonStructInput(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("expected panic for string input")
		}
	}()
	mcp.NewTool("t", "T.", func(context.Context, string) (*mcp.Response, error) { return nil, nil })
}

func TestNilResponseIsEmptySuccess(t *testing.T) {
	server := mcp.NewServer("S", "1").Tools(
		mcp.NewTool("noop", "Nothing.", func(context.Context, struct{}) (*mcp.Response, error) { return nil, nil }),
	)

	mcptest.Connect(t, t.Context(), server).CallTool("noop", nil).AssertOk()
}

func TestToolPanicIsRecovered(t *testing.T) {
	server := mcp.NewServer("S", "1").Tools(
		mcp.NewTool("panics", "Panics.", func(context.Context, struct{}) (*mcp.Response, error) {
			panic("nil map write at secret.go:12")
		}),
	)

	mcptest.Connect(t, t.Context(), server).CallTool("panics", nil).
		AssertError().
		AssertDontSee("secret.go")
}

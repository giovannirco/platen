package mcpserver_test

import (
	"bytes"
	"context"
	"log/slog"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/giovannirco/platen/internal/mcpserver"
)

type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func TestAPanicInAHandlerFailsOnlyThatCall(t *testing.T) {
	for _, tc := range []struct {
		name      string
		stateless bool
	}{{"stdio", false}, {"http", true}} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			var log lockedBuffer
			logger := slog.New(slog.NewTextHandler(&log, nil))
			srv := mcpserver.New(newFixture(t).hub, mcpserver.Options{Version: "test", Stateless: tc.stateless, Logger: logger})
			mcp.AddTool(srv, &mcp.Tool{Name: "broken"}, func(context.Context, *mcp.CallToolRequest, struct{}) (*mcp.CallToolResult, any, error) {
				panic("broken tool")
			})
			srv.AddResource(&mcp.Resource{URI: "platen://broken", Name: "broken"}, func(context.Context, *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
				panic("broken resource")
			})
			srv.AddPrompt(&mcp.Prompt{Name: "broken"}, func(context.Context, *mcp.GetPromptRequest) (*mcp.GetPromptResult, error) {
				panic("broken prompt")
			})

			var transport mcp.Transport
			if tc.stateless {
				ts := httptest.NewServer(mcpserver.HTTPHandler(srv, logger))
				t.Cleanup(ts.Close)
				transport = &mcp.StreamableClientTransport{Endpoint: ts.URL}
			} else {
				var server mcp.Transport
				server, transport = mcp.NewInMemoryTransports()
				if _, err := srv.Connect(ctx, server, nil); err != nil {
					t.Fatal(err)
				}
			}
			cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(ctx, transport, nil)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { cs.Close() })

			res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "broken"})
			if err != nil || !res.IsError || !strings.Contains(textOf(res), "internal error") {
				t.Errorf("tool: %+v, %v", res, err)
			}
			if _, err := cs.ReadResource(ctx, &mcp.ReadResourceParams{URI: "platen://broken"}); err == nil || !strings.Contains(err.Error(), "internal error") {
				t.Errorf("resource: %v", err)
			}
			if _, err := cs.GetPrompt(ctx, &mcp.GetPromptParams{Name: "broken"}); err == nil || !strings.Contains(err.Error(), "internal error") {
				t.Errorf("prompt: %v", err)
			}
			if _, err := cs.ListTools(ctx, nil); err != nil {
				t.Errorf("after the panics: %v", err)
			}
			for _, want := range []string{"broken tool", "broken resource", "broken prompt", "panic_test.go"} {
				if !strings.Contains(log.String(), want) {
					t.Errorf("the log lacks %q", want)
				}
			}
		})
	}
}

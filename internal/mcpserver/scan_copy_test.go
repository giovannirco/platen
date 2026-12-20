package mcpserver_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestCopyScanWithoutReadingDocumentResource(t *testing.T) {
	for _, mode := range []string{"stdio", "http"} {
		t.Run(mode, func(t *testing.T) {
			f := newFixture(t)
			var cs *mcp.ClientSession
			if mode == "stdio" {
				cs = connect(t, f, nil)
			} else {
				cs = connectHTTP(t, f, nil)
			}
			res, scan := call(t, cs, "scan_document", map[string]any{"resolution": 75, "paper": "4x6"})
			if res.IsError {
				t.Fatal(textOf(res))
			}
			id := scan["scan_id"].(string)
			for pages := 1; pages <= 2; pages++ {
				res, copy := call(t, cs, "print_document", map[string]any{"scan_id": id, "dry_run": true})
				if res.IsError || copy["pages"] != float64(pages) || copy["state"] != "not-printed" {
					t.Fatalf("copy %d pages: %s %+v", pages, textOf(res), copy)
				}
				if pages == 1 {
					res, _ = call(t, cs, "scan_document", map[string]any{"scan_id": id})
					if res.IsError {
						t.Fatal(textOf(res))
					}
				}
			}
			if len(f.printer.Jobs()) != 0 {
				t.Fatal("a scan copy dry run printed")
			}
		})
	}
}

func TestIDCardCopyOfAScan(t *testing.T) {
	f := newFixture(t)
	cs := connect(t, f, nil)
	res, scan := call(t, cs, "scan_document", map[string]any{"resolution": 75})
	if res.IsError {
		t.Fatal(textOf(res))
	}
	id := scan["scan_id"].(string)
	idCard := map[string]any{"scan_id": id, "layout": "id-card", "dry_run": true}
	if res, _ := call(t, cs, "print_document", idCard); !res.IsError || !strings.Contains(textOf(res), "exactly 2 pages") {
		t.Errorf("one side: %s", textOf(res))
	}
	if res, _ := call(t, cs, "scan_document", map[string]any{"scan_id": id}); res.IsError {
		t.Fatal(textOf(res))
	}
	res, copy := call(t, cs, "print_document", idCard)
	if res.IsError || copy["pages"] != float64(1) || copy["document_pages"] != float64(1) {
		t.Errorf("both sides: %s %+v", textOf(res), copy)
	}
	if res, _ := call(t, cs, "print_document", map[string]any{"text": "hi", "layout": "id-card", "dry_run": true}); !res.IsError || !strings.Contains(textOf(res), "scan id") {
		t.Errorf("text with the id-card layout: %s", textOf(res))
	}
	tools, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range tools.Tools {
		if raw, _ := json.Marshal(tool.InputSchema); tool.Name == "print_document" && !strings.Contains(string(raw), `"id-card"`) {
			t.Errorf("print_document input schema lacks the id-card layout: %s", raw)
		}
	}
}

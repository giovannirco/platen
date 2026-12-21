package mcpserver

import (
	"context"
	"errors"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/giovannirco/platen/internal/hub"
)

type presetsOut struct {
	Presets []hub.Preset `json:"presets" jsonschema:"scan presets; run one with scan_document and preset"`
}

var errPresetSettings = errors.New("a preset brings its own settings: give preset alone (format may be added), or leave preset out to choose the settings")

func (s *server) addPresetTools(srv *mcp.Server) {
	if len(s.hub.Presets()) == 0 {
		return
	}
	mcp.AddTool(srv, &mcp.Tool{
		Name:  "list_presets",
		Title: "Scan presets",
		Description: "List the scan presets: named scans with fixed settings that also send the document somewhere " +
			"(file it in Paperless-ngx, email it, or just keep it). Run one with scan_document and its id as preset.",
		Annotations: readOnly("Scan presets"),
	}, func(_ context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, presetsOut, error) {
		out := presetsOut{Presets: s.hub.Presets()}
		msg := fmt.Sprintf("%d preset(s).", len(out.Presets))
		for _, p := range out.Presets {
			msg += fmt.Sprintf("\n%s  %q, scanner %s, destination: %s", p.ID, p.Name, p.Scanner, p.Destination)
		}
		return &mcp.CallToolResult{Content: text("%s", msg)}, out, nil
	})
}

// runPreset answers scan_document with a preset: the scan, and what its
// destination did with it.
func (s *server) runPreset(ctx context.Context, in scanIn) (*mcp.CallToolResult, *scanOut, error) {
	if in.ScanID != "" || in.Scanner != "" || in.Source != "" || in.Duplex || in.Color != "" || in.Resolution != 0 ||
		in.Paper != "" || in.Title != "" || in.SkipBlank || in.AskForMorePages || in.Adjust != nil {
		return nil, nil, errPresetSettings
	}
	run, err := s.hub.RunPreset(ctx, in.Preset, "mcp")
	if err != nil {
		return nil, nil, err
	}
	sc := run.Scan
	msg := fmt.Sprintf("Ran preset %s: scanned %d page(s) into scan %s (%s, %d dpi).", run.Preset, len(sc.Pages), sc.ID, sc.Color, sc.DPI)
	if sc.SkippedBlank > 0 {
		msg += fmt.Sprintf(" %d blank page(s) skipped.", sc.SkippedBlank)
	}
	switch {
	case run.Paperless != nil && run.Paperless.Status == "success":
		msg += fmt.Sprintf(" Filed in Paperless-ngx as document %d: %s", run.Paperless.DocumentID, run.Paperless.URL)
	case run.Paperless != nil:
		msg += fmt.Sprintf(" Sent to Paperless-ngx; import status: %s.", run.Paperless.Status)
	case run.Email != nil:
		msg += " Sent by email to " + run.Email.SentTo + "."
	default:
		msg += " The scan is kept in Platen."
	}
	res, out, err := s.scanResult(sc, 0, in.Format)
	if err != nil {
		return nil, nil, err
	}
	res.Content[0] = &mcp.TextContent{Text: msg}
	out.Message, out.Preset, out.Destination = msg, run.Preset, run.Destination
	if run.Email != nil {
		out.SentTo = run.Email.SentTo
	}
	return res, out, nil
}

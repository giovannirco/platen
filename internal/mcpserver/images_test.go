package mcpserver_test

import (
	"bytes"
	"context"
	"image/jpeg"
	"image/png"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/giovannirco/platen/internal/mcpserver"
)

func TestScanDocumentAsPictures(t *testing.T) {
	cs := connect(t, newFixture(t), nil)
	ctx := context.Background()
	res, out := call(t, cs, "scan_document", map[string]any{"resolution": 75, "title": "Letter", "format": "png"})
	if res.IsError {
		t.Fatal(textOf(res))
	}
	id := out["scan_id"].(string)
	uri := "platen://scans/" + id + "/document?format=png"
	if out["document_url"] != "http://platen.test:8080/api/v1/scans/"+id+"/document?format=png" || out["resource"] != uri {
		t.Errorf("links: %v %v", out["document_url"], out["resource"])
	}
	var link *mcp.ResourceLink
	for _, c := range res.Content {
		if l, ok := c.(*mcp.ResourceLink); ok {
			link = l
		}
	}
	if link == nil || link.URI != uri || link.MIMEType != "image/png" || link.Name != "Letter.png" {
		t.Errorf("resource link: %+v", link)
	}

	rr, err := cs.ReadResource(ctx, &mcp.ReadResourceParams{URI: uri})
	if err != nil || len(rr.Contents) != 1 || rr.Contents[0].MIMEType != "image/png" {
		t.Fatalf("one page as png: %v", err)
	}
	if _, err := png.DecodeConfig(bytes.NewReader(rr.Contents[0].Blob)); err != nil {
		t.Errorf("png: %v", err)
	}

	res, _ = call(t, cs, "scan_document", map[string]any{"scan_id": id, "format": "jpeg"})
	for _, c := range res.Content {
		if l, ok := c.(*mcp.ResourceLink); ok && (l.Name != "Letter" || l.MIMEType != "image/jpeg") {
			t.Errorf("link to the pictures of two pages: %+v", l)
		}
	}
	rr, err = cs.ReadResource(ctx, &mcp.ReadResourceParams{URI: "platen://scans/" + id + "/document?format=jpeg"})
	if err != nil || len(rr.Contents) != 2 {
		t.Fatalf("two pages as jpeg: %v", err)
	}
	for i, c := range rr.Contents {
		if _, err := jpeg.DecodeConfig(bytes.NewReader(c.Blob)); err != nil || c.MIMEType != "image/jpeg" {
			t.Errorf("page %d: %q %v", i+1, c.MIMEType, err)
		}
	}

	rr, err = cs.ReadResource(ctx, &mcp.ReadResourceParams{URI: "platen://scans/" + id + "/document?format=pdf"})
	if err != nil || len(rr.Contents) != 1 || !bytes.HasPrefix(rr.Contents[0].Blob, []byte("%PDF-")) {
		t.Errorf("pdf: %v", err)
	}
	if _, err := cs.ReadResource(ctx, &mcp.ReadResourceParams{URI: "platen://scans/" + id + "/document?format=gif"}); err == nil {
		t.Error("a gif should not be readable")
	}
}

func TestReadingPicturesIsBounded(t *testing.T) {
	cs := connect(t, newFixture(t), nil)
	_, out := call(t, cs, "scan_document", map[string]any{"resolution": 75})
	id := out["scan_id"].(string)
	mcpserver.SetMaxPictureBytes(t, 100)
	for _, format := range []string{"png", "jpeg"} {
		_, err := cs.ReadResource(context.Background(), &mcp.ReadResourceParams{URI: "platen://scans/" + id + "/document?format=" + format})
		if err == nil || !strings.Contains(err.Error(), "/pages/1") {
			t.Errorf("%s: got %v", format, err)
		}
	}
}

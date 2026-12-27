# Platen as an MCP server

Platen speaks the Model Context Protocol in two ways:

| Transport | How to use it | When |
|---|---|---|
| Streamable HTTP at `/mcp` | point the client at `http://<platen>/mcp` | Platen runs as a service; any number of agents share it |
| stdio | the client starts `platen mcp -config platen.yaml` | a single desktop client on the machine that reaches the devices |

Both expose the same tools, prompts and resources.

## Built for the 2026-07-28 revision

The protocol changed a lot in the 2026-07-28 revision, and Platen is written for it:

- **No server-side HTTP session.** Each request stands alone. Scans and print history live in a local directory, so run **one** Platen process. Do not put several replicas on the same data directory, and do not expect a second replica to see scans the first one stored.
- **Multi round-trip requests.** When a tool needs a decision from the person, it does not call the client back. It returns an *input request*; the client asks the person and repeats the call with the answer. Platen uses this for:
  - `print_document`: "Print "Report" on Inkjet? It takes 12 sheets of paper";
  - `scan_document` with `ask_for_more_pages`: "Page 1 is scanned. To add a page, put it on the glass…".
- **Signed request state.** The opaque state that accompanies an input request is signed with HMAC-SHA256 and expires after 30 minutes. A print confirmation binds the document bytes and the resolved print settings, including the printer, page order, copies, paper, sides, colour and quality. If the document or settings change, the retried call is rejected and the client must request a new confirmation. This also applies when a URL returns different content between calls. Set `server.state_secret` or `PLATEN_STATE_SECRET` to a stable value. If it is empty, Platen generates a new secret every process, and a confirmation that was in flight dies on restart.
- **Structured results.** Every tool declares an output schema. Results carry text for the model, structured content for programs, pictures of scanned pages, and a resource link to the PDF instead of the PDF itself.
- **Annotations.** Every tool sets the four hints: read-only, destructive, idempotent and open-world. Read-only tools are idempotent. `print_document` can fetch a URL, so its world is open. `scan_document` (without presets that send) and `print_test_page` are additive. `adjust_scan_page` is idempotent and not destructive, because the scanned original is kept. `cancel_print_job` and `delete_scan` are destructive and idempotent. `email_scan` sends a document out of the network, so its world is open. So does `scan_document` when a scan preset files or emails its document; with no such preset it stays closed-world.
- **Cache hints.** The tool, prompt and resource lists carry a five-minute `ttlMs`. The tool list is marked `private`, because `email_scan` names the allowed recipients; the others are `public`. Tools are listed in a stable order, which helps clients and prompt caches.
- **MCP Apps.** `printer_status` and `scan_document` reference interactive views (`ui://platen/printer-status.html`, `ui://platen/scan.html`). They are single HTML files with their script and style inline, so they run under the default content security policy without network access. A host that doesn't support MCP Apps ignores them and shows the text result.

Clients on older revisions still work. Over stdio the SDK bridges input requests to classic elicitation. Over stateless HTTP an older client can't be asked anything, so Platen tells the model to ask the person and to repeat the call with `confirm: true`. A setting that refuses the job instead, when the client cannot prompt, is not implemented yet.

**Browser-based hosts.** A host that runs in a browser (the MCP Inspector in direct mode, an MCP Apps host, a web agent) connects from another origin. Platen answers the CORS preflight and accepts such requests when they carry a bearer token in the `Authorization` header; without one, cross-origin requests are refused, because that is how a malicious page would use a logged-in browser.

## Tools

| Tool | Changes something? | Notes |
|---|---|---|
| `list_devices` | no | start here; each scanner's `sources_detail` gives the resolutions, colour modes and area of the glass, the feeder and the two-sided feeder. `discover: true` also searches the network over mDNS and WS-Discovery (for WSD scanners) for `timeout` seconds (1 to 10, default 3) and returns in `discovered` the printers and scanners that are not configured, each with the YAML (`config`) that adds it to the configuration file (it starts with the `printers:` or `scanners:` key; under an existing list, only the lines from `- id:` on go in); one search runs at a time and its result is reused for 10 seconds |
| `printer_status` | no | ink, paper, queue; interactive view. `kind` is `ipp` or `raw`; a raw printer also gives its `language` (`pcl`, `postscript`, `escpos`) and reports no state, ink or queue |
| `print_document` | prints | exactly one source: `url`, `paperless_document_id`, `scan_id`, `text`, `file_path`, `content_base64`; `layout: "id-card"` for a two-page scan of a card |
| `print_test_page` | prints one sheet | never asks for confirmation; `printer_status` gives the printer's `admin_url` for head cleaning |
| `list_print_jobs` | no | Platen's own history |
| `cancel_print_job` | cancels | |
| `scan_document` | scans, stores the result; with `preset`, may file or email it | `preset` runs a scan preset (see `list_presets`) and allows no other scan setting except `format`; the result adds `preset`, `destination`, the Paperless filing state or `sent_to`. When a preset has a destination, the tool is marked open-world. Otherwise returns up to three page pictures and a link to the document, a PDF unless `format` is `jpeg` or `png`; `resolution` is one the source lists in `sources_detail`; `skip_blank` leaves out nearly empty pages and the result reports `skipped_blank`; `adjust` crops, trims, straightens, rotates or corrects every page; interactive view |
| `adjust_scan_page` | changes a page, reversibly | `crop` (`{x, y, w, h}` in fractions of the page as scanned, before rotation), `trim`, `deskew`, rotate (90, 180, 270), `auto_levels`, `brightness`, `contrast`; one `page` or all; settings apply to the page as scanned in that order, none restores it |
| `list_scans` | no | |
| `list_presets` | no | only when `presets` are configured; each preset's settings and the kind of its destination (`paperless`, `email` or `none`), never its recipient or Paperless names |
| `file_scan_in_paperless` | uploads | waits for Paperless to import the document and returns its address |
| `search_paperless` | no | |
| `email_scan` | sends an email | only when `email` is configured; the PDF goes to one address from `email.allowed_recipients`, which the tool description lists |
| `delete_scan` | deletes | a copy already filed in Paperless is not touched |

To copy a scan, pass its `scan_id` to `print_document`. Platen prepares a PDF from the current pages, including pages added since the previous copy. Reading the PDF resource or calling a separate finish endpoint first is unnecessary. Use `dry_run: true` to check the page and sheet counts before printing.

- **Two-sided copy.** Scan with `source: "feeder"` and `duplex: true`, then print with `duplex: "long-edge"`: page 1 and 2 become the front and back of the first sheet, and so on. Check `printer_status` for two-sided support first. If the scan result reports `skipped_blank` or an odd `page_count`, fronts and backs no longer pair up (Platen does not record where blank pages were left out), so print it one-sided.
- **ID card copy.** Ask the person to place the card in the top-left corner of the glass, scan the front with `scan_document`, ask them to turn the card over, and add the back with `scan_document` and the same `scan_id`. Then call `print_document` with the `scan_id` and `layout: "id-card"`: both sides print on one sheet at actual size, one above the other. The layout needs a scan of exactly 2 pages and no other source; otherwise the tool returns an error that says so.

## Prompts

- `scan_and_file`: scan, read, propose title/tags/correspondent/date, file after the person agrees.
- `print_carefully`: check the printer, do a dry run, then print.

## Resources

- `platen://scans/{scan_id}/document`: the PDF of a scan. With `?format=jpeg` or `?format=png`, one picture per page instead, up to 32 MB in one read; read longer scans page by page.
- `platen://scans/{scan_id}/pages/{page}`: one page as JPEG.
- `platen://printers/{printer_id}`: printer state as JSON.

## What has been checked

- The confirmation and "next page" flows over stdio and stateless HTTP, with the Go SDK, in the test suite.
- Every tool, prompt and resource template with the MCP Inspector CLI (TypeScript SDK) against the real printer, scanner and Paperless.
- The two views in the reference MCP Apps host (`examples/basic-host` in the ext-apps repository): rendering of tool results, `tools/call` from the view (Refresh, Scan next page), `ui/message` and `ui/open-link`.

## Trying it by hand

With the MCP Inspector:

```sh
npx @modelcontextprotocol/inspector --transport http http://localhost:8080/mcp
```

Or, without any client, the JSON-RPC call for a dry run (2026-07-28 style, no handshake):

```sh
curl -s http://localhost:8080/mcp \
  -H 'Content-Type: application/json' -H 'Accept: application/json, text/event-stream' \
  -H 'Mcp-Protocol-Version: 2026-07-28' -H 'Mcp-Method: tools/call' -H 'Mcp-Name: print_document' \
  -d '{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"print_document",
       "arguments":{"text":"hello","dry_run":true},
       "_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28",
                "io.modelcontextprotocol/clientCapabilities":{}}}}'
```

# Security policy

Platen can print, scan and read documents. Treat a reachable Platen as a way to use the printer and anything it is allowed to fetch.

## Reporting a vulnerability

Please report vulnerabilities privately. Use [GitHub private vulnerability reporting](https://github.com/giovannirco/platen/security/advisories/new) for this repository.

Do not open a public GitHub issue for a security report, and do not include tokens, scanned documents or live network addresses in the report.

Dependabot alerts and security updates are on, and Dependabot version updates are configured in [`.github/dependabot.yml`](.github/dependabot.yml) for Go modules, GitHub Actions and Docker.

## Supported versions

Security fixes go into the next release from `master`. Only the latest release is supported; upgrade rather than expecting backports.

## Defaults

Platen does not start an open service on a non-loopback address.

- With no `auth.tokens` and no `auth.trusted_networks`, `platen serve` listens only on a loopback address (`127.0.0.1`, `::1`, `localhost`).
- `:8080`, `0.0.0.0` and any other non-loopback address are refused in that configuration.
- On a loopback address without tokens, Platen refuses requests that carry `X-Forwarded-For`, `Forwarded` or `X-Real-IP`: a reverse proxy or tunnel on the same machine would otherwise hand every client behind it the loopback exception. This only catches proxies that add one of those headers (plain nginx `proxy_pass` does not), so whenever a proxy or tunnel is involved, set a token, or a trusted network together with `server.trusted_proxies`.
- The same refusal is lifted only by an explicit opt-in: `auth.open: true`, `--insecure-open`, or `PLATEN_ALLOW_OPEN=1`. Those three are the same gate. A warning is written at startup. Setting the variable to `0` or `false` does not enable it and does not turn a yaml opt-in off.
- `deploy/compose.yaml` publishes `127.0.0.1:8080:8080` and refuses to start unless `PLATEN_AUTH_TOKENS` and `PLATEN_STATE_SECRET` are set. Inside the container the process listens on every interface so Docker can publish the port; that is why the token is mandatory even when the host port is loopback-only. To reach Platen from other machines, publish one explicit host address and keep the token.

Generate a token with `openssl rand -hex 24` (at least 16 characters).

## What a token can do

One bearer token is one trust domain. It can print, scan, cancel, file documents and call every MCP tool. There are no per-tool scopes. Give agents and scripts their own token only if you are willing to rotate that whole token; it is not a limited role.

`auth.trusted_networks` lets those clients in with no token. A trusted network that is the whole LAN is the same as sharing the printer with everyone on that LAN. Name a reverse proxy in `server.trusted_proxies` or every client behind it looks like the proxy.

The web session cookie carries the time it was issued and an HMAC of that time and the token, not the token itself. Platen accepts it for 180 days and checks that itself, so a stolen cookie stops working then even if the browser kept it; signing out only removes the browser's copy. It is not a bearer token. Rotate the token or `state_secret` to end every session at once. `X-Forwarded-Proto` is honoured only from a trusted proxy, and only to mark the cookie `Secure`.

`/healthz`, `/readyz` and `/metrics` are unauthenticated so a local probe can run. They do not return tokens. `/readyz` and `/metrics` do show whether configured devices answered. Do not publish them on the public internet. `/healthz` only means the process is up.

## Paperless

Use a Paperless-ngx user that is not an admin. Pass its token in `PLATEN_PAPERLESS_TOKEN` or `paperless.token_file`. Do not commit it.

Give that user these permissions (Paperless: Users & Groups, or the user's groups):

| Object | Permission | Why |
|---|---|---|
| Document | View, Add | search and print documents; upload scans |
| Tag | View | health check, tag suggestions; also **Add** to let filing create missing tags |
| Correspondent | View | suggestions; also **Add** to let filing create new ones |
| Document type | View | suggestions; also **Add** to let filing create new ones |
| PaperlessTask | View | follow the import of a filed scan |

Without the view permission on tasks, the upload still succeeds, but Platen cannot confirm the import and says so. Paperless's own object permissions also apply: Platen only finds and prints the documents this user may view.

## Alerts

`alerts.webhook_url` is the one outbound connection Platen makes on its own. It usually carries a secret (an ntfy topic, a Home Assistant webhook id): Platen never shows it in the API or in error messages and logs only its host. Keep the configuration file private or pass the address in `PLATEN_ALERTS_WEBHOOK_URL`, use a long, unguessable topic or id, and prefer HTTPS when the webhook is outside your network. The webhook may point into your private network (Home Assistant usually lives there); it is not subject to `fetch.allow_private_networks`, which only governs documents fetched for printing.

## Email

With `email` configured, a token can send the PDF of any stored scan out of your network. `email.allowed_recipients` is what limits where: only an exact address on the list, or an address of exactly a listed `@domain` (`@example.com` does not match `example.com.attacker.net` or `sub.example.com`), is accepted, so a leaked token or a misled agent cannot mail documents to anyone else. Keep the list short, and prefer exact addresses to domains you do not control entirely. Without a list, email is off.

The recipient must be one address. Line breaks in the recipient or the subject are refused, so no header can be added. Platen logs only the recipient's domain, and the code a mail server refused a message with, never the password. The full answer of the mail server goes to whoever asked for the email. Nothing is sent without TLS, neither the password nor the scan, unless the mail server runs on the same machine; pass it in `PLATEN_SMTP_PASSWORD` or `email.password_file`, and prefer an app password over the account's own.

## Supply chain

Continuous integration runs `govulncheck` and fails on findings. Release images are pushed with build provenance (`mode=max`) and an SBOM, and signed with keyless cosign. GitHub Actions are pinned to commit SHAs. The Go build image and the distroless base image are pinned by digest. Binary releases still include `checksums.txt`.

Production installs should pin a version tag (and the checksum), not the moving `:latest` tag. `:latest` is updated only for release tags that do not contain a hyphen, so a prerelease does not move it. A GitHub release whose tag contains `-` is published with `--prerelease` and `--latest=false`, so the GitHub Latest marker does not move either.

Verify a published image with the keyless certificate from the release workflow. From 0.2.0 images are signed with cosign 3, which stores the signature as an OCI referrer in the Sigstore bundle format; verify them with cosign 3 or newer. Images up to 0.1.3 were signed with cosign 2.

```sh
cosign verify \
  --certificate-identity-regexp '^https://github.com/giovannirco/platen/\.github/workflows/release\.yml@refs/tags/v' \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com \
  ghcr.io/giovannirco/platen@sha256:<digest>
```

## Out of scope for this policy

Platen does not sandbox the printer. Anyone who can call it can use paper and ink, up to the configured sheet and copy limits. URL fetches do not follow private addresses unless `fetch.allow_private_networks` is set. Printing by filesystem path stays off until `fetch.allowed_dirs` lists a directory.

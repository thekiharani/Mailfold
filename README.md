# Mailfold

Mailfold brings Gmail and Zoho Mail into one self-hosted inbox. Read conversations,
send mail, and manage calendars and contacts from a single Go server with an embedded
React client. AI assistance is optional and requires per-account consent.

This preview targets one trusted installation with a dedicated PostgreSQL database.

## Layout

```
cmd/server/          entrypoint: wiring, signals, graceful shutdown
internal/config/     env + credentials loading and validation
db/migrations/      dbmate PostgreSQL migrations (UUIDv7, TIMESTAMPTZ, JSONB)
internal/store/      PostgreSQL token and mail-cache store, AES-256-GCM encryption at rest
internal/gsvc/       Google API wrappers (tokens, gmail, calendar, contacts)
internal/server/     routes, auth (session cookie / API key), SPA handler, handlers
web/                 React UI (embedded into the binary from web/dist)
```

## Web client

`web/` is a React 19 + Vite + Tailwind v4 + shadcn/ui mail client. The production build is embedded
into the Go binary (`web/embed.go`), so **one process serves the UI, `/api` and `/auth` on `127.0.0.1:8080` by default**.

```sh
make run                          # builds the UI, then serves everything on http://localhost:8080
make build                        # single static binary at bin/server
docker compose up --build         # same, containerised
```

**Auth.** OAuth sign-in issues an opaque, HttpOnly, SameSite=Lax cookie. Each session
covers the mailboxes linked in that browser. Cookie-authenticated writes require a matching
origin. Sign-out revokes the session on the server. Sessions expire after seven days and
a server restart signs everyone out.

**UI development** with hot reload: run `make web-build` once, then `make run-api` and `make web-dev` (http://localhost:3800).
The Vite proxy forwards the browser session. Use `localhost` for both ports so the browser shares
cookies across them. Set `FRONTEND_URL=http://localhost:3800` to return to Vite after OAuth.
Leave `FRONTEND_URL` unset in production.

Shortcuts: `j/k` move, `e` archive, `#` delete, `!` spam, `u` unread, `s` star, `r`/`a`/`f`
reply/reply-all/forward, `c` compose, `/` search, `⌘K` palette.

## Multi-provider setup (Gmail + Direct Zoho Mail API `.com`)

Google Gmail uses `credentials.json` (or `GOOGLE_CREDENTIALS_FILE`). To enable **Direct Zoho Mail API**
(`.com` data center) side-by-side, create a **Server-based Application** at
`https://api-console.zoho.com` with Redirect URI `http://localhost:8080/auth/zoho/callback` and fill
these keys in `.env`:

```sh
ZOHO_CLIENT_ID=...
ZOHO_CLIENT_SECRET=...
ZOHO_REDIRECT_URI=http://localhost:8080/auth/zoho/callback
ZOHO_ACCOUNTS_URL=https://accounts.zoho.com
ZOHO_MAIL_URL=https://mail.zoho.com
ZOHO_WEBHOOK_SECRET=...
```

Scopes requested: `ZohoMail.accounts.READ,ZohoMail.folders.ALL,ZohoMail.messages.ALL`.
Once set, **Continue with Zoho Mail** appears on the sign-in screen and **Add Zoho Mail account**
appears in the account switcher. Optional webhooks hit `POST /webhooks/zoho` with
`X-Webhook-Secret: $ZOHO_WEBHOOK_SECRET`.

## Endpoints

| Route | Auth | Purpose |
|---|---|---|
| `GET /healthz`, `/readyz` | none | liveness / DB readiness |
| `GET /auth/google/login` | none | start OAuth flow |
| `GET <redirect path>` | none | OAuth callback, stores token |
| `GET /api/accounts` | session or API key | connected accounts |
| `GET /api/gmail?email=&label=&limit=&q=&page_token=` | session or API key | message list |
| `GET /api/gmail/messages/{id}` | session or API key | full message (html/text, attachments) |
| `GET /api/gmail/messages/{id}/attachments/{att}` | session or API key | attachment download |
| `GET /api/gmail/labels`, `/api/gmail/profile` | session or API key | labels with counts / profile |
| `POST /api/gmail/messages/modify` | session or API key | add/remove labels (archive, star, read…) |
| `POST /api/gmail/send` | session or API key | send mail |
| `GET /api/calendar?email=&limit=&page_token=` | session or API key | upcoming events |
| `GET /api/contacts?email=&limit=&page_token=&sort_order=` | session or API key | contacts |

## Configuration

Use Go and pnpm at the versions specified in [go.mod](go.mod) and
[web/package.json](web/package.json), PostgreSQL 18 or later, and dbmate.
Create a private database and a dedicated role. Copy [.env.example](.env.example)
to `.env`, set permissions to `0600`, and replace the example connection strings.
Set `ALLOWED_EMAILS` to a comma-separated list of addresses or `@domain` entries.
Generate `TOKEN_ENCRYPTION_KEY` once with `openssl rand -hex 32`.
For Google, configure a web OAuth client with the callback
`http://localhost:8080/auth/google/callback` and save its credentials in
`credentials.json` with permissions `0600`. Use the same host for OAuth and the UI.

For native use, export the variables from your own trusted, shell-compatible file
before running the server.

```sh
set -a
. ./.env
set +a
make db-up
make run
```

For Docker, apply the migrations first and set `DOCKER_DATABASE_URL` for the
external network specified by `MAILFOLD_NETWORK` (default `mailfold`). The supplied Compose file publishes the server on
loopback and mounts Google credentials read-only. For a Zoho-only deployment,
omit the Google credentials mount. Use encrypted database transport outside a
trusted local network.

## Security and privacy

- **Upgrade**. Stop older instances, back up the database and retain the original
  encryption key. Startup upgrades plaintext and v1 tokens, cached bodies and AI
  insights in batches before serving requests. Keep the original key for existing
  encrypted tokens. An older binary requires a pre-upgrade backup. Protect old
  backups, WAL and database snapshots, which may contain plaintext.
- **Storage**. AES-256-GCM protects tokens, bodies and AI insights. Subjects,
  snippets, addresses, labels, signatures, contacts and calendar data remain
  readable by the database role. Encrypt the volume and backups, restrict access
  to logs, and store the encryption key separately. Losing the key prevents
  recovery of encrypted data.
- **Browser**. Drafts stay in memory and disappear on reload or sign-out. Remote
  images are blocked by default. Loading them can disclose your IP and reading
  activity to senders. Sign-out ends the browser session. Disconnecting removes
  the account and its cache and attempts provider revocation.
- **API access**. Set `ENABLE_API_KEY=true` and generate a separate `API_KEY` only
  for trusted scripts. A bearer key grants access to every connected mailbox.
  Keep it out of browser code and URLs. For remote access, use an HTTPS reverse
  proxy that preserves the host and sets `X-Forwarded-Proto` itself. Restrict
  direct backend access.
- **AI**. With `AI_API_KEY` configured, enable AI separately for each mailbox in
  Account settings. Summaries, suggested replies and drafting can send message
  text, addresses and drafts to the displayed provider and model. A provider,
  endpoint or model change requires renewed consent.
- **Google**. The client requests Gmail modification, Calendar and Contacts
  access. Review [Gmail scope requirements](https://developers.google.com/workspace/gmail/api/auth/scopes)
  and the [Workspace user data policy](https://developers.google.com/workspace/workspace-api-user-data-developer-policy)
  before distributing a hosted integration. Restricted scope verification and
  a security assessment may apply.

See [SECURITY.md](SECURITY.md) for private reporting.

## Tests

Run `make web-build`, `make test` and `make vet`. To include store integration tests, set `TEST_DATABASE_URL` to a
dedicated PostgreSQL database ending in `_test`, such as `mail_integration_test`. The test role
needs permission to create schemas. Each test applies the migrations in its own schema and
drops that schema on cleanup. The helper rejects database names used by `DATABASE_URL` or
`DOCKER_DATABASE_URL`. Without `TEST_DATABASE_URL`, the integration tests are skipped.

## Known limits

OAuth state and sessions are process-local. Use a single replica. Each installation
has one trusted operator and one database.

## Contributing

Start a feature branch from `dev` and open a pull request against `dev`. The
`main` branch tracks releases and requires one approval. Run the frontend type check, production build,
Go vet and race tests before requesting review. Report vulnerabilities privately
using the [security policy](SECURITY.md).

## License

[MIT](LICENSE)

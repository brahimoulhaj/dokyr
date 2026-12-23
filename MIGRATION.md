# Migrating Dokyr to Laravel Go

This document tracks the move of Dokyr's panel from hand-written Go (`net/http` API +
TanStack Router SPA) to [Laravel Go](https://laravel.com/go/docs) (Inertia + React),
done **in place in this repository** so the git history stays intact. It is written so
that a person or an AI agent can pick the work up cold: read it top to bottom, then
continue from the first unchecked step.

**Status marks:** `[ ]` not started · `[~]` in progress · `[x]` done and verified (tests
pass, and checked in the browser where there is UI). Commit hashes are on branch
`laravel-go`.

## Goal

One Laravel Go application (`main.go`, `bootstrap/`, `routes/`, `handlers/`, …) that
replaces the old panel (`cmd/panel` + `internal/api` + `internal/webui` + `web/`)
screen by screen, while:

- **keeping history:** small commits, files moved with `git mv`, no "rewrite everything" commit;
- **reusing the domain code:** the packages in `internal/` (deploy, builder, proxy,
  compose, database, mail, registry, store, …) are plain Go and are imported as they are,
  not rewritten;
- **keeping both apps running** until the end: the old panel still builds and serves
  (`make dev-api`), the Laravel app runs beside it (`laravel dev`, port 8000);
- **tracking the beta:** Laravel Go is pre-1.0 (`go.laravel.com v0.3.0`). Upgrade with
  each release, one commit per upgrade (skill: `.agents/skills/upgrading-laravel-go`).
  1.0 is expected around January 2027 with an AI SDK and Laravel Passport;
  `internal/mcpserver` (and AI features) are kept isolated so they can move onto the
  Laravel AI SDK when it is released, and OAuth (`handlers/oauthauth`, OAuth grants)
  will migrate onto Laravel Passport once it ships.

## Decisions already made (don't relitigate)

| Topic | Decision | Why |
| --- | --- | --- |
| Go module | Renamed `panel` → `app` | Laravel Go requires the module to be `app`. |
| Database | **One SQLite file shared by both apps** | Same data, no sync. `go.laravel.com/db/sqlite` uses `modernc.org/sqlite`, the panel's driver, so `CGO_ENABLED=0` still works. |
| Schema ownership | The panel's SQL migrations (`internal/store/migrations`) own its tables, `users` included. Laravel's first migration runs them via `store.MigrateDB`. New tables may be Laravel migrations. | One owner per table; fresh installs and in-memory test DBs get the panel schema. |
| Laravel sessions | Table `web_sessions` (`SESSION_TABLE`) | The panel's `sessions` table holds its API sessions. |
| Passwords | Stay PBKDF2 (`internal/auth`). Check with `auth.VerifyPassword`, then `laravelauth.Login`. **Never** `auth.Attempt`, `hash.Check` or `auth.CurrentPassword` (they are bcrypt). | Every existing account keeps working. |
| Store on Laravel's connection | `services.Store(ctx)` → `store.FromConn(db.From(ctx), …)` | The store's queries join Laravel's transactions; tests run each case in one transaction on a 1-connection in-memory DB, so `Pool()` deadlocks. |
| Team and role | `teams.Resolve` middleware, via `account.ActAs` (shared with the old API). Pages see the **acting role in the team**, not `users.role`. Chosen team in the session; `PUT /org` switches. | One implementation of the security-critical rule. |
| Blanket rules | `teams.allowed`: suspended team = view only; maintainers cannot `DELETE`. Applied to every web route. | Mirrors `internal/api.allowed`, so new routes are covered by default. |
| Frontend reuse | Pages import the old UI kit, i18n (en/fr/ar/es), theme and fonts from `web/src` through the `@legacy` Vite alias, not copies. | No duplication; at the end, `git mv` those modules into `resources/js` so history follows. |
| Layout | Inertia persistent layout `resources/js/layouts/AppLayout.tsx` (`Page.layout = …`). | Shell stays mounted between pages. |

## How to work on it

- Read `AGENTS.md` (conventions) and load the skills in `.agents/skills/` for the area.
  Framework docs for the installed version: run
  `.agents/skills/writing-laravel-go-apps/scripts/docs-path.sh`. Never guess Laravel Go
  APIs from Laravel PHP.
- Before porting a screen, read the old one: route in `web/src/router.tsx`, page in
  `web/src/routes/`, data in `web/src/lib/api.ts`, server side in `internal/api/` (the
  handler **and** its permission wrapper: `ownerOnly`, `adminOnly`, `serverOwnerOnly`,
  `sessionOnly`, `scope.go`).
- Port one resource per commit: Go handler(s) in `handlers/<resource>`, route in
  `routes/web.go`, page in `resources/js/pages`, feature tests in `tests/feature`.
  Data comes from `services.Store(r)` and the existing `internal/` services. Props replace
  the old `/api/...` JSON calls.
- Permission checks must match the old API exactly (see the threat model: owner > admin >
  maintainer, and maintainer → host escalation is a real finding). Add a feature test for
  each role a screen treats differently.
- Checks before each commit:

  ```bash
  gofmt -l . | grep -v node_modules   # must print nothing
  go vet ./... && go test ./...
  npm run check && npm run types:check && npm run build
  ```

- Try it in a browser: `laravel dev` (or `go run . serve` after `npm run build`), on
  `storage/database.sqlite`. To rebuild it with a test owner (`test@example.com` /
  `password`): `go run . migrate:fresh --seed`. To use real data, point `DATABASE_URL` at
  the panel's database (`.data/dokyr.db` in development).
- Commit only your own files. Other work may be in progress in the same tree. Build and
  test the staged tree on its own (`git checkout-index -a --prefix=<tmp>/`) when unsure.

## Steps

### Phase 0 · Foundation

- [x] Rename the Go module `panel` → `app`, Go 1.27 (`3a30917`)
- [x] Add the Laravel Go skeleton beside the panel, SQLite, split air configs (`701cb19`)
- [x] Docker build image on Go 1.27 (`6005525`); dev API image fetches Go 1.27 via `GOTOOLCHAIN=auto` (`f443b3f`)

### Phase 1 · Auth and shell

- [x] Log in / log out with panel accounts, shared DB, `web_sessions`, rate limit (`7515926`)
- [x] App shell: navbar, sidebar, account menu, team switch, acting role, blanket rules (`c7c37a1`)
- [x] First-time setup (`/setup`: setup token, create owner): `account.CompleteSetup` (`cf22f33`)
- [x] Invites (`/invite`): `account.InviteByToken`, `AcceptInvite` (`4c69be5`)
- [x] Passkey login and passkey unlock (`web/src/lib/passkeys.ts`, `internal/api` passkey handlers) (`418e773`)
- [x] GitHub login (`/api/auth/github/*`, login methods) (`815eede`)
- [x] Password reset / change, using PBKDF2 (not `auth.UpdatePassword`'s bcrypt; keep Laravel's other-device logout by changing the stored hash) (`7fc80df`)
- [x] Onboarding (`/onboarding`) (`135a994`)
- [x] CLI and OAuth authorize screens (`/cli/authorize`, `/oauth/authorize`) *(OAuth will migrate to Laravel Passport once released)* (`560f6de`)

### Phase 2 · Shell, rest

- [x] Sidebar counts and the recent-projects list (projects, databases, routes, registries, git sources, storage state) (`d8f3955`)
- [x] Settings sub-tabs under Settings in the sidebar (`9be0394`)
- [x] Command palette (`web/src/components/command-palette.tsx`) (`a9d0639`)
- [x] Update check and "update available" badge (`update-check.tsx`, `internal/update`) (`b7047d7`)
- [x] Queue menu and deploy toasts (active deployments, database and mail operations; see `useMailOperation` in `web/src/components/mail-operation.tsx`) (`df674e2`)
- [x] Live updates: using Laravel broadcasting / Reverb (`events.ResourceChanged` on `private-teams.{org}`, `routes/channels.go`, `resources/js/lib/reverb.ts`) (`af2997e`)
- [x] Host terminal dock (password/passkey unlock, admins only) (`f45156b`)
- [ ] Pages for not-yet-ported links: today they 404. Decide whether to proxy or link to the old panel in the meantime.

### Phase 3 · Screens (one commit each, with role tests)

- [x] Overview (`/`, `handlers/dashboard`, `resources/js/pages/Dashboard.tsx`) (`1b35a89`)
- [x] Activity (`/activity`) (`5f4aa6d`)
- [x] Projects list (`/projects`) and new project (`9a3594b`)
- [x] Project (`/projects/{id}`) (`b67b1f7`)
- [x] New app (`/projects/{id}/new`), templates, sources (`b5f771c`)
- [x] App (`/projects/{id}/apps/{app}`): deployments, logs, environment, mounts, processes, health checks, routing, metrics, terminal (`3e6c9ae`)
- [x] Databases (`/databases`) and database (`/databases/{id}`): backups, policies, users, public port, Adminer (`d09ad37`)
- [x] Routing (`/routing`) and domains (`/domains`) (`e335ccd`)
- [x] Mail (`/mail`): the mail work has landed (Stalwart, plus install/turn-off operations with a log, `c51c9cf` on main). Port its operation toast and setup log too (`web/src/components/mail-operation.tsx`, `GET /api/mail/server/operation[/log]`, admins only). (`1a7d1bb`)
- [x] Storage (`/storage`) (`c67f9df`)
- [x] Registry (`/registry`, `/registry/builtin`) (`2ab3dd4`)
- [x] Git connections (`/git`) (`9039f29`)
- [x] Backups (`/backups`, admins) (`8a44aa2`)
- [x] Cron jobs (`/cron`, admins) (`56e1043`)
- [x] API tokens (`/tokens`, browser session only, never via a token) (`24417ba`)
- [x] Settings (`/settings`): general, users, orgs, security, sessions, notifications, builds, updates, storage, backup (`c900449`)

### Phase 4 · Non-UI surfaces

- [x] JSON API for `cmd/dokyr` (the remote CLI): keep `/api/...` paths and `api_version` stable. Bearer tokens via an `auth.Via` request guard (SHA-256 token lookup, as `tokenAuth` does). (`e23d7b4`)
- [x] Laravel Go serves the 43 production MCP tools at `/mcp` through `handlers/mcpendpoint`. The private `internal/mcpapi` adapter reuses the v0.44.0 handlers for token-authorized calls. When the Laravel Go AI SDK ships, replace the SDK integration in `internal/mcpserver` and recheck the tool schemas and permissions.
- [x] Webhooks / deploy hooks, OAuth grants (`7265960`)
- [x] Server-sent events and WebSockets (logs, terminals): check what Laravel Go offers, or mount the existing handlers (`bc2d85b`)
- [x] Background work: map `hostcron`, metrics collection, backup schedules and health monitoring onto Laravel jobs, schedule and workflows (or keep them as services started by the app) (`a7bd32e`)
- [x] Security headers, same-origin (CSRF), trusted-proxy client IP: compare `internal/api/middleware.go` with Laravel's defaults (`71b2a32`)

### Phase 5 · Cut-over

- [x] One binary: the Laravel app serves everything; `cmd/panel serve` retired (keep its other subcommands as Laravel commands) (`5ba7472`)
- [x] Docker image and `install/` build the Laravel app; set `-X app/internal/brand.Version` at build time; `SESSION_TABLE=web_sessions` in the production env; embed or ship `public/build` (`d6fff06`)
- [x] Upgrade path on an existing server: the shared DB migrates (`migrations` + `web_sessions` + panel migrations) and every existing account logs in (`0a40773`). The panel fills in an old `panel.env` and migrates a copy of the database before it starts (`internal/startup`), because the v0.57 update helper only swaps the image
- [x] The panel updates itself again: `services/updates.go` runs the hourly check in the HTTP process (it replaces the `CheckUpdates` job, which no process could run), `panel update-apply` is the helper and `dokyr update` the command (`install/e2e.sh`, modes `update` and `rollback`)
- [x] Alert rules send again: every store `services` builds has the event hook (`services/alerts.go`), and the `watch-alerts` tick checks disk and container usage in the HTTP server only
- [x] `git mv` the shared modules from `web/src` into `resources/js`, drop the `@legacy` alias, delete `web/`, `internal/api`, `internal/webui` (`21f2e9a`)
- [x] Remove the old air config (`.air.panel.toml`) and `make dev-api` (`377230e`)
- [x] Docs (`docs/`, `README.md`, `Roadmap.md`) updated for the new layout
- [ ] Laravel Go 1.0: upgrade, then migrate MCP/AI onto the Laravel AI SDK and OAuth onto Laravel Passport (coming soon)

## Known gaps and gotchas

- The 820 kB JS bundle comes from the legacy i18n tables (all four languages), as in the old panel. Code-split later.
- `models.User` keeps `CreatedAt`/`UpdatedAt` as RFC 3339 **strings**, the panel's format (`internal/store` `timeLayout`). Laravel's automatic timestamps do not fill them, so set them when creating users.
- `database/factories.User` joins the default org (`store.DefaultOrgID`) with its role; `factories.Teamless` does not.
- `ActingAs` in tests lasts one request and does not touch the session. Log in through `POST /login` (see `logIn` in `tests/feature/teams_test.go`) when a test needs the session.
- The mail server's current operation and its log live in memory on `mail.Server` (`internal/mail/operation.go`), not in the DB. The Laravel app sees them only if it uses the same `mail.Server` instance, i.e. after both apps run in one process (Phase 5), or the state moves to the DB.
- `main` keeps getting fixes during the migration: merge `main` into `laravel-go` regularly (last: `20f3fb4`, v0.57.0).
- `npm run check` (Vite Plus) is told to skip `web/`, `website/`, `internal/` and the old YAML/TOML configs; they keep their own tooling.

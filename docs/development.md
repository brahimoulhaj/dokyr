# Development

Back to the [docs index](README.md).

A lightweight, single-node PaaS panel: one Go binary with an embedded React app, SQLite for
state, Docker for workloads and Caddy in front. The name lives in `internal/brand/brand.go`;
nothing else hard-codes it.

## Requirements

Go 1.27+, Node 22+, npm, and a running Docker daemon (the panel starts without one, but
cannot deploy; the executor tests skip themselves).

## First run (native)

```sh
make deps      # go mod tidy + npm install
make dev       # starts Laravel Go server, queue worker, and Vite dev server
```

Open the app URL, complete `/setup` to create the owner, and you are in.

## Development with Docker (live reload)

```sh
make dev-docker   # builds two dev images and starts them with `docker compose up --build --watch`
```

Or in the background, once the `dokyr` network exists (`docker network create dokyr`):

```sh
docker compose up -d --build
docker compose watch   # live reload, for as long as it runs
```

Open http://localhost:10000. While `watch` runs, edits show up on their own:

- `resources/js` and `resources/css` are synced into the Vite container (`web`, port 5173) and
  hot-swapped in the browser. Set `VITE_PORT=5174` when a Vite on the host already has 5173.
- The Go folders and `resources/views` are synced into the panel container (`api`), which
  restarts and recompiles. If the code does not compile, the error is in
  `docker compose logs api` and the container waits for the next edit.
- `go.mod`, `package.json`, the lockfiles and the scripts in `dev/` rebuild the images. So does
  `docker compose up -d --build`, which picks up every edit made while `watch` was not running.

A new top-level Go folder needs a line in `dev/api.Dockerfile` and one in `compose.yaml`.

Stop it with Ctrl-C, or `make dev-down` from another terminal. Caddy (`dokyr-proxy`, on :8880
and :8443) and deployed apps keep running, as they would during a panel update; the next start
adopts them.

Panel data (database, keys, certificates, deployment logs) lives in the Docker volume
`dokyr-data`. The panel is told so (`DOKYR_DATA_VOLUME`) and mounts Caddy's folders from that
volume. It survives `make dev-down`; `docker compose down -v` deletes it. Pending migrations
run at each start, after a copy of the database to `backups/pre-migrate-<time>.db` in the
volume.

The native `make dev` keeps its own data in `storage/` and its own containers (`dokyr-proxy-local`
on :8881 and :8444, and the other `-local` ones).

## CLI in development

See [CLI → In development](cli.md#in-development).

## Build

```sh
make build              # builds public/build + bin/dokyr binary
make test               # go vet, go test, frontend typecheck
make lint               # golangci-lint (.golangci.yml) and Vite Plus check, as CI runs them
make sqlc               # regenerate internal/store/sqlcgen from internal/store/queries
make image VERSION=0.1.0
```

Tests that need a Docker daemon (`TestReal…`: a full deploy, builders, databases, the
proxy) are skipped by `go test -short`, which is what CI runs; run them without `-short`
on a machine with Docker. `make installer-e2e` installs the panel from a local image and
checks the result; it installs for real, so it only runs in CI or with `E2E_FRESH_VM=1`
on a throwaway VM.

Messages the server writes for people (API errors, deployment log lines) are written in
English in the code and translated where they are shown, from the catalogs in
`internal/i18n/messages_*.go`. A new message needs an entry in each: `go test ./internal/i18n`
lists the ones that are missing.

Typed queries: stores move to [sqlc](https://sqlc.dev) one at a time. A query goes in
`internal/store/queries/*.sql`; `make sqlc` generates its Go in `internal/store/sqlcgen`
against `internal/store/schema.sql`, a snapshot of the migrated database that
`UPDATE_SCHEMA=1 go test ./internal/store -run TestSchemaSnapshot` renews after a migration.

## Releases

Push a tag `vX.Y.Z`: the Release workflow publishes `ghcr.io/brahimoulhaj/paas:X.Y.Z` (and
`:latest`) for amd64 and arm64 and attaches the matching `install.sh` to a GitHub release.
Installed panels see the new tag in Settings → Updates.

To build an image and installer locally, see [Install on a server](install.md#install-on-a-server-custom-image).

## Layout

```
main.go, bootstrap/   the Laravel for Go application: routes, middleware, commands
handlers/, routes/    pages and forms, one package per resource
internal/brand/       product name and slug — the only place they live
internal/config/      environment configuration
internal/startup/     what runs before Laravel boots in production: settings, database migration
internal/store/       SQLite queries and embedded migrations
internal/secret/      AES-GCM encryption with a key file in the data dir
internal/auth/        password hashing, opaque tokens
internal/account/     owner setup, login, recovery (shared by API and CLI)
internal/executor/    container host seam; local Docker implementation
internal/proxy/       Caddy container, admin API client, config builder
internal/deploy/      deploy pipeline: pull, start, switch route, remove old; start/stop/restart
internal/hostcron/    cron jobs: schedule and runs of commands on the host
internal/database/    project-scoped Postgres/MariaDB provisioning, lifecycle, connection references
internal/agent/       AI agent containers, their LLM proxy and operations
internal/mcpapi/      JSON API behind MCP, API tokens and /settings/data
resources/js/         Inertia + React + TypeScript + Tailwind
```

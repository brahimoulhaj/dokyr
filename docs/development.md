# Development

Back to the [docs index](README.md).

A lightweight, single-node PaaS panel: one Go binary with an embedded React app, SQLite for
state, Docker for workloads and Caddy in front. The name lives in `internal/brand/brand.go`;
nothing else hard-codes it.

## Requirements

Go 1.26+, Node 22+, npm, and a running Docker daemon (the panel starts without one, but
cannot deploy; the executor tests skip themselves).

## First run (native)

```sh
make deps      # go mod tidy + npm install
make dev       # starts Laravel Go server, queue worker, and Vite dev server
```

Open the app URL, complete `/setup` to create the owner, and you are in.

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
cmd/panel/            main: serve, owner, setup-token
internal/brand/       product name and slug — the only place they live
internal/config/      environment configuration
internal/store/       SQLite queries and embedded migrations
internal/secret/      AES-GCM encryption with a key file in the data dir
internal/auth/        password hashing, opaque tokens
internal/account/     owner setup, login, recovery (shared by API and CLI)
internal/executor/    container host seam; local Docker implementation
internal/proxy/       Caddy container, admin API client, config builder
internal/deploy/      deploy pipeline: pull, start, switch route, remove old; start/stop/restart
internal/hostcron/    cron jobs: schedule and runs of commands on the host
internal/database/    project-scoped Postgres/MariaDB provisioning, lifecycle, connection references
internal/api/         HTTP handlers, middleware, embedded SPA
internal/webui/       go:embed target for the built web app
web/                  React + TypeScript + Vite + Tailwind
```

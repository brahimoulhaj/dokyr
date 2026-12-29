# Dokyr

Dokyr is a lightweight PaaS panel with optional Swarm workers. One Go binary serves
the embedded React app. SQLite stores panel state, Docker runs workloads and Caddy
handles web traffic. Deploy apps from images or Git, put domains
and HTTPS in front of them, run databases, and manage it all from one web panel.

Progress is tracked in [Roadmap.md](Roadmap.md). Detailed guides live in [docs/](docs/README.md).

## Use Dokyr

### Install

On a fresh Ubuntu or Debian server (amd64 or arm64) with ports 80 and 443 open:

```sh
curl -fsSL https://github.com/brahimoulhaj/paas/releases/latest/download/install.sh | sudo sh
```

It installs Docker if needed, starts the panel and prints a one-time setup link
(`http://<server-ip>/setup?token=…`). Options, specific versions and custom images:
[Install and update](docs/install.md).

Fresh installations can opt into [single-node Docker Swarm](docs/install.md#single-node-swarm-opt-in). Existing installations keep standalone Docker.

Each project has its own [private network](docs/architecture.md#project-boundaries): its apps and databases reach each other, and other projects do not. An app or a database can be isolated, or share a named network across projects.



### First steps

1. Open the setup link and create the owner account.
2. Give the panel a domain that points at the server, so it and passkeys run over HTTPS
   ([Sign-in methods](docs/sign-in.md)), or skip this and do it later in Settings → General.
3. Deploy a first app ([First deploy](docs/first-deploy.md)), and add
   [databases](docs/databases.md) to its project.
4. Follow the checklist on the Overview, the [panel backup](docs/backups.md) first.
5. Invite your team from Settings → Users ([Users and roles](docs/users-and-roles.md)).
6. Optionally connect an AI agent (Claude, ChatGPT, Cursor…) to `https://<panel-domain>/mcp`
   ([AI access](docs/mcp.md)).

Lost the setup link or the owner password? Use the `dokyr` host command
([server commands](docs/cli.md)).

### Update

Later versions install from the panel (Settings → General) or over SSH with `dokyr update`
(`--check` only reports, `--yes` skips the prompt).

### Guides

| Guide | What it covers |
|---|---|
| [Architecture](docs/architecture.md) | Docker, Swarm, VM workers, private networking, routing and project boundaries |
| [Install and update](docs/install.md) | installer options, custom images, updates |
| [First deploy](docs/first-deploy.md) | project, app, variables, domain and HTTPS |
| [Configuration](docs/configuration.md) | `DOKYR_*` environment variables, builds, proxy |
| [Server commands](docs/cli.md) | `dokyr` on the server: setup link, password, update, restore |
| [AI access (MCP)](docs/mcp.md) | Claude, ChatGPT, Cursor, VS Code: OAuth or API token, tools |
| [Users and roles](docs/users-and-roles.md) | invites, permissions, host terminal |
| [Sign-in methods](docs/sign-in.md) | passkeys, GitHub, active sessions |
| [Cron jobs](docs/cron-jobs.md) | scheduled commands on the host |
| [Databases](docs/databases.md) | database servers, Adminer, backups, references, API |
| [Monitoring](docs/monitoring.md) | host and Docker metrics, app problems |
| [Backups and restore](docs/backups.md) | panel backup, restore, what is not covered |
| [Recovery](docs/recovery.md) | lost link or password, unreachable panel, lost server |
| [Security](docs/security.md) | security model and hardening |

## Develop Dokyr

Requirements: Go 1.26+, Node 22+, pnpm 10+, and a running Docker daemon.

```sh
make deps      # go mod tidy + pnpm install
make dev       # everything in Docker with live reload; open http://localhost:5173
```

Build and test:

```sh
make build              # bin/dokyr, web app embedded
make test               # go vet, go test, web typecheck
make image VERSION=0.1.0
```

Releases: push a tag `vX.Y.Z`; the Release workflow publishes the image and `install.sh`.

The [development guide](docs/development.md) covers the dev loop, running without Docker images,
the data volume, releases and the code layout.

# Dokyr docs

Detailed guides behind the [main README](../README.md). Progress is tracked in
[Roadmap.md](../Roadmap.md).

## Which `dokyr`?

| Where | What to use | Guide |
|---|---|---|
| On your server | `sudo dokyr update`, `setup-token`, `owner`, `restore`: the installer adds this command | [Server commands](cli.md) |
| On your computer | the panel in a browser; scripts use the [HTTP API](api.md) with an API token | [First deploy](first-deploy.md) |
| To develop Dokyr | `make dev`, then http://localhost:5173 | [Development](development.md) |

## Using Dokyr

- [Architecture and VM walkthrough](architecture.md) explains how the panel, Docker, WireGuard and Caddy work together.
- [Install and update](install.md): requirements, one-line install, what it leaves on the server, updates, custom images.
- [First deploy](first-deploy.md): project, app from an image or Git, variables, domain and HTTPS.
- [Configuration](configuration.md): `DOKYR_*` environment variables, builds, proxy settings.
- [Server commands](cli.md): the `dokyr` command on the server, setup links, owner password recovery.
- [HTTP API](api.md): API tokens, the API version and what counts as a breaking change, errors.
- [AI access (MCP)](mcp.md): connect Claude, ChatGPT, Cursor or VS Code with OAuth or a token; tools and permissions.
- [Users and roles](users-and-roles.md): invites, the roles table, several owners, access to some projects, host terminal confirmation.
- [Sign-in methods](sign-in.md): passkeys, GitHub sign-in, active sessions.
- [Cron jobs](cron-jobs.md): scheduled commands on the host.
- [Deploy on push](deploy-on-push.md): following the branch, the deploy webhook, the GitHub App's and GitLab webhooks, watch paths.
- [Databases](databases.md): PostgreSQL (with pgvector), MySQL, MariaDB and Redis servers, Adminer, backups, retention, `${db.*}` references, API.
- [Monitoring](monitoring.md): host and Docker metrics, app problems on the dashboard.
- [Backups and restore](backups.md): what to back up, the panel backup, volume backups, restoring on the same or a new server.
- [Import from Dokploy](migrate-from-dokploy.md): staged same-VPS switch from Dokploy (API import, in-place volumes, Traefik-to-Caddy cutover).
- [Recovery](recovery.md): lost setup link or password, unreachable panel, failed start, lost server.
- [Security](security.md): how the panel protects the host, secrets and sessions; what stays your job.

## Working on Dokyr

- [Development](development.md): requirements, the dev loop, build, releases, code layout.
- [Remote CLI](remote-cli.md): a client for the HTTP API, also called `dokyr`. Not released yet; built from a checkout.

# Design: many customers on one server

Status: proposal. Scope: phase 1 of the commercial offer, one server shared by many
customers; phase 2 (more servers) is sketched at the end so phase 1 does not block it.

## Goal

Sell hosting on our own infrastructure. A customer signs up, picks a plan (RAM, CPU,
storage, number of apps…), and deploys apps and databases from the panel, its API or an
AI agent (MCP). We, the platform, see and manage every customer.

Phase 1 runs every customer on **one server**. It must already be safe between strangers:
a customer cannot see, reach, slow down or take over another customer or the server.

Non-goals for phase 1: several servers, high availability, live migration, customers
bringing their own servers.

## What changes, in one table

| Today (one company) | Phase 1 |
|---|---|
| One owner, roles for one team | **Platform admins** (us) above **organisations** (customers); owner/admin/maintainer/viewer become roles inside an organisation |
| Everything global | Projects, apps, databases, routes, registries, Git connections, storage, notifications, tokens: each belongs to one organisation |
| Every container on one bridge network, with the proxy and the panel | One network per organisation; the proxy joins each; the panel and other organisations unreachable |
| Containers run with runc | Customer containers run under **gVisor** (`runsc`): a kernel of their own in user space |
| Builds in a privileged BuildKit container | Builds in a rootless, sandboxed builder per organisation, with limits |
| Limits per container, optional | **Plan limits** per organisation, checked by the API and enforced by the runtime |
| No storage limit | Disk quota per organisation |
| Any hostname on any app | Custom domains proven by DNS; a free `<app>.<org>.<platform-domain>` name |
| Host terminal, cron jobs, host paths | Platform admins only |
| No money | Plans, metering, invoices, suspension |

## 1. Tenancy model

```
platform_admins ── super admins: see and manage everything, run the server
organizations   ── one customer: name, slug, plan, status, created_by
org_members     ── (org, user, role): owner | admin | maintainer | viewer, the original owner, all projects or some (member_projects)
users           ── a person; may belong to several organisations
```

- Sign-up creates a user and an organisation, with that user as owner.
- A request acts in one organisation: the web app keeps the current one, and API calls
  name it (`X-Org` header, or the token's own organisation; see below).
- Every **API token, OAuth grant (MCP) and session** acts in one organisation. A token
  is created inside an organisation and cannot leave it. An MCP agent therefore only
  ever sees its customer's resources, without any change to the MCP layer: it calls the
  same API.
- Today's role rules (`allowed`, `adminOnly`, `ownerOnly` in `internal/api/middleware.go`)
  stay, applied to the role **in the current organisation**. `ownerOnly` for users
  becomes "owner of this organisation" for its members and invites.
- New `platformOnly` guard for what reaches the server: host terminal, cron jobs, panel
  domain, panel backups and restore, updates, built-in storage and registry settings,
  orphan containers, the list of all organisations.

### Tables that get an `org_id`

Owned by an organisation (`org_id NOT NULL`, indexed, every query filtered by it):
`projects`, `registries`, `registry_tokens`, `git_sources`, `s3_connections`,
`s3_access_keys`, `notification_channels`, `alert_rules`, `api_tokens`, `oauth_grants`,
`events`, `volume_backups` (via the app), `db_backups` of deleted instances.

Reached through a parent, no column needed but every lookup checked through it: `apps`,
`deployments`, `app_health_checks`, `db_instances` (has `project_id`), `db_databases`,
`db_users`, `db_user_grants`, `db_operations`, `backup_policies`, `routes`, `redirects`.

Platform only: `settings` (split: platform settings stay here, organisation settings go
to `org_settings`), `cron_jobs`, `cron_job_runs`, `oauth_clients`, `users`, `sessions`,
`passkeys`, `login_identities`.

### As built (milestone 2)

The organisation travels in the request context instead of a parameter on every store
function (`store.WithOrg`, set once by `requireAuth`):

- **Lists and creates** read it: lists return the organisation's rows, creates stamp it.
  A context without one is the system's (deployer, proxy, scheduler): it sees everything.
- **IDs a request names** are checked before any handler runs (`internal/api/scope.go`):
  path wildcards by a rule per path prefix (404 when outside the organisation), IDs in a
  JSON body by field name, case-insensitively (422, as for one that does not exist), and
  a hostname another organisation routes is refused (409). A wildcard no rule names
  answers 500, and `TestEveryRouteIsScoped` fails on it.
- **Role** comes from `org_members`. Tokens, OAuth grants (MCP) and CLI tokens act in the
  organisation they were approved in. Browsers pick theirs with a cookie (`X-Org` for
  other clients). Platform admins act as owners anywhere.
- **Alerts** only reach the event's organisation; usage rules only watch its resources.
- `DOKYR_MULTI_TENANT=1` makes the server's own routes (scope.go `platformPrefixes`)
  platform-admin only. Off, a panel works as before with its one organisation.
- `TestOrganizationsAreIsolated` covers paths, bodies, lists, search, events, tokens,
  cookies, platform routes and suspension.

Not yet: project and notification channel names are unique across organisations,
per-organisation networks and runtime (milestone 4), sign-up (milestone 3).

### The one rule that keeps it safe

**A store function that reads or writes something an organisation owns takes the
organisation ID and filters by it.** Never "get by ID, then check": an unfiltered
lookup is how one customer reads another's app by guessing its ID.

- `store.GetApp(ctx, id)` becomes `store.GetApp(ctx, orgID, id)`, the query joins
  `apps → projects` and checks `projects.org_id`.
- A handler gets the organisation from the request context (`orgFrom(ctx)`), set by
  `requireAuth` next to the user and role, as the user is today.
- **Test**: one table-driven test creates two organisations, and for every API route
  calls it as organisation B with organisation A's IDs, expecting 404. A new route that
  forgets the filter fails it. (Same spirit as `allowed`: safe by default.)

## 2. Isolation on one server

Defence in depth: the API refuses, the runtime enforces, the kernel boundary contains.

### Containers

Every customer container (apps, their extra processes, databases, builds):

| Setting | Value | Why |
|---|---|---|
| Runtime | `runsc` (gVisor) | A container escape lands in gVisor's user-space kernel, not the host's |
| Network | `dokyr-org-<id>` | No route to other organisations |
| Capabilities | drop all, add back the few images need | Today only `NET_RAW` is dropped |
| `no-new-privileges` | on | No setuid escalation |
| CPU / memory | from the plan, required (never 0 = unlimited) | One customer cannot starve the rest |
| PIDs limit | e.g. 512 | No fork bomb |
| Disk | volumes on an XFS project quota per organisation (or a fixed-size loop device per organisation) | No customer fills the disk |
| Logs | json-file, rotated (as today) | |
| Ports on the host | none; public database ports go through the existing TLS gate | |
| Bind mounts, Docker socket | refused for customers | Already admin-only; becomes platform-only |

`ContainerSpec` (`internal/executor/executor.go`) gains `Runtime`, `Network`, `PidsLimit`,
`CapAdd`, `ReadOnlyRootfs` (optional), set by the deploy service from the organisation
and plan. `docker.go` passes them to `HostConfig`. Docker supports `runsc` as a runtime
once gVisor is installed on the server (`runsc install` + daemon restart): no change to
how the panel talks to Docker.

gVisor costs some speed on system calls and I/O (expect a noticeable slowdown on heavy
disk or network work). Databases are the most affected: measure PostgreSQL and MariaDB
under `runsc` before deciding; fallback is runc for databases with the other settings
kept, since database images are ours, not customer code.

### Networks

- One bridge network per organisation, created with the organisation.
- The proxy (Caddy) joins every organisation network, so it reaches every app.
- The panel does **not** join organisation networks. Today apps reach the panel on the
  shared network (`clientIP` in `middleware.go` documents it); after the change they
  cannot. Health checks that the panel runs against containers go through the proxy's
  network or `docker exec`.
- Egress: customer containers reach the internet, not the server's private ranges,
  the cloud metadata address (169.254.169.254) or other organisations' networks.
  Enforced with iptables rules in the `DOCKER-USER` chain, set at panel start.
- The stable hostname `app-<id>` and `${app.NAME.HOST}` keep working inside an
  organisation network.

### Builds (the biggest risk)

A Dockerfile is arbitrary code that runs during the build. Today BuildKit runs in a
container from the `docker-container` buildx driver, which is privileged: a malicious
Dockerfile there is close to root on the server.

Phase 1:
- One BuildKit builder per organisation, **rootless** (`moby/buildkit:*-rootless`), not
  privileged, on the organisation's network, with the plan's build limits (CPU, memory,
  time, cache size).
- Run it under gVisor if rootless BuildKit works there (to verify early: this is the
  first technical spike).
- If it does not: builds go to a separate small **build server** (a throwaway VM)
  that pushes to the registry. That also keeps build load off the customer server.

Railpack, Nixpacks, Static and Buildpacks all end in a BuildKit build, so they follow.
Buildpacks with a custom builder image stays off for customers.

### Registry and storage

- Built-in registry: repositories under `<org-slug>/…`; registry tokens are issued per
  organisation and scoped to its namespace (the token server is already the panel's).
- Built-in object storage: buckets named `<org-slug>-…`, access keys per bucket (already
  supported), bucket count and size counted in the plan.

### Domains

- Every app can get `<app>.<org-slug>.<platform-domain>` without DNS work, under one
  wildcard certificate.
- A custom domain is first added to the organisation and proven with a DNS TXT record
  (`_dokyr-verify.example.com`). Only then can a route use it. Two organisations can
  never route the same hostname; today's uniqueness check stays, the proof is new.
- Hostnames the platform uses (panel, registry, storage, `*.platform-domain` outside
  `<org-slug>`) are reserved, as the panel domain already is.

### Terminals and logs

- The container terminal stays (customers expect it) and opens in their own container,
  which runs under gVisor.
- The host terminal and cron jobs are platform-only.

## 3. Managed databases and app components (like DigitalOcean App Platform)

What a customer sees: **an app made of components** (web service, worker, static site,
job), each with a size (512 MB, 1 GB, 2 GB…), and **databases they attach** (PostgreSQL,
MySQL/MariaDB, Redis), either a slice of a shared cluster (cheap) or an instance of
their own (bigger plans). Variables like `DATABASE_URL=${db.main.URL}` wire them
together, as Dokyr already does.

### What already exists and what is new

| Wanted | Today in Dokyr | To add |
|---|---|---|
| Web service with a size | App with CPU/memory limits, routes, HTTPS | Sizes as a menu from the plan instead of free numbers |
| Worker | App processes (`processes`, same image) | Show as a component of its own |
| Static frontend | Static builder (Caddy serves the output) | Show as a component; cheap size |
| Job before deploy (migrations) | none | `pre_deploy` command run in a one-off container, deploy stops if it fails |
| Several replicas | one container per app (rolling deploy) | `replicas` behind the proxy; later on several servers |
| Own database instance | PostgreSQL / MariaDB instance, several databases and users, backups, Adminer | Count it in the plan |
| Database in a shared cluster | none | **New: shared clusters** (below) |
| Redis | none (template only) | **New engine: Redis (Valkey)** |
| Connection variables | `${db.NAME.URL}`, `${app.NAME.HOST}` | Same for shared databases and Redis |

### Shared clusters (the cheap tier)

The platform runs one cluster per engine (one PostgreSQL, one MariaDB), owned by the
platform, not by any organisation. A customer "creates a database" there and gets:

- **PostgreSQL**: a database and a role that owns only it; `REVOKE CONNECT ... FROM
  PUBLIC` on every database so no role connects to another's; `CONNECTION LIMIT` on the
  role and `statement_timeout` from the plan; no superuser, no `CREATEROLE`, no
  extensions outside an allowed list. Connections go through PgBouncer so many small
  customers do not exhaust the server's connections.
- **MariaDB/MySQL**: a database and a user with privileges on it only;
  `MAX_USER_CONNECTIONS` and query limits from the plan.
- **Size**: neither engine limits a database's disk. The panel measures each database
  (`pg_database_size`, `information_schema`) every few minutes; over the plan it warns,
  then switches the database to read-only (`default_transaction_read_only` for
  PostgreSQL, revoking write grants for MariaDB) until the customer upgrades or deletes.
- **Backups**: per database, as today (dumps per database already exist).
- **Network**: the cluster sits on a platform data network and joins each organisation
  network only through a TCP gate (the public-port gate already exists) that lets an
  organisation reach the cluster port and nothing else. Authentication separates
  customers; the gate separates networks.
- **Limits of the model**: a heavy query from one customer slows the others (noisy
  neighbour). That is why the shared tier is for small and development databases, and
  why plans move a customer to an instance of their own with one click (dump and
  restore, which the backup code already does).

### Redis

Redis has users and key prefixes (ACL `~org123:*`) but no memory limit per user, so one
customer could fill the shared memory and evict everyone's keys. Redis is also tiny to
run. So: **one small Redis (Valkey) container per customer database**, `maxmemory` from
the plan (64 MB, 256 MB, 1 GB…), `maxmemory-policy` chosen by the customer, a password,
dangerous commands renamed (`FLUSHALL` stays theirs to run, `CONFIG`, `DEBUG`,
`MODULE` off), persistence optional (AOF). It is a new database engine next to
PostgreSQL and MariaDB in `internal/database`, with `${db.NAME.URL}` giving
`redis://:password@host:6379`.

### Sizes

The plan sells a pool (e.g. 4 GB RAM, 2 CPU, 20 GB disk). Each component and database
picks a size from a fixed list, and the API checks the pool (next section). Fixed sizes
make capacity planning, pricing and the UI simple, like App Platform's instance sizes.

| Size | Memory | CPU |
|---|---|---|
| xs | 256 MB | 0.25 |
| s | 512 MB | 0.5 |
| m | 1 GB | 1 |
| l | 2 GB | 1 |
| xl | 4 GB | 2 |

## 4. Plans and limits

```
plans: id, name, price_month, currency,
       memory_mb, cpu, storage_gb, build_minutes_month,
       max_apps, max_databases, max_domains, max_members,
       backups (bool), retention_days, public_db_ports (bool),
       shared_db_count, shared_db_storage_mb, shared_db_connections,
       redis_count, redis_memory_mb, own_db_instances (bool),
       sizes (JSON list of allowed sizes), max_replicas
organizations.plan_id
```

Checked twice:

1. **API (clear message)**. Before creating or changing an app, process, database,
   domain, member or bucket, sum what the organisation reserves and refuse with
   `422 plan_limit` ("your plan allows 2 GB of memory; this app would bring it to 2.5 GB").
   Every app and database must have a memory and CPU limit: the sum of limits is what
   the plan sells. Defaults fill them in from the plan.
2. **Runtime (hard stop)**. Container limits as above; disk quota on the organisation's
   volume directory; build time and cache limits on its builder.

Overselling: phase 1 sells reservations (the sum of limits), not usage, so the server's
capacity is the sum of all plans plus a margin. A platform setting caps how much of the
server can be sold; the sign-up page stops offering plans that no longer fit.

## 5. Metering, billing, suspension

- Metering already exists (`internal/metrics`, per app and database). Add the
  organisation to each sample, and a daily roll-up per organisation: reserved memory and
  CPU, peak usage, disk used, build minutes, egress.
- Billing: a subscription per organisation with the payment provider (Stripe, or a local
  one: open question). The panel keeps the plan; the provider's webhooks set
  `organizations.status`.
- Unpaid: `past_due` (banner, nothing stops) → `suspended` after N days (apps and
  databases stopped, data kept, read-only panel) → `deleted` after M more days
  (containers, volumes, backups removed; a final export offered before).
- Platform admin can suspend, resume, change plan and impersonate (read-only, logged).

## 6. The platform admin

A `/platform` area, platform admins only:
- organisations: plan, status, usage against plan, members, created, revenue;
- server: capacity sold vs physical, disk, load (today's host metrics);
- actions: suspend, resume, change plan, delete, read-only view of an organisation;
- everything in an audit log of its own.

Self-hosted installs keep working: an install with one organisation and no billing is
today's Dokyr. The commercial parts sit behind a `DOKYR_MULTI_TENANT=1` setting.

## 7. Migration of an existing install

One migration creates a default organisation, moves every existing row into it and
makes today's owner its owner and a platform admin. Nothing changes for them.

## 8. Phase 2: more servers, later

Keep phase 1 from blocking it:
- The organisation, not the server, is the unit: every container, network, volume and
  quota is already per organisation, so an organisation moves to another server as a
  whole.
- Add `cells` (a server, later a k3s cluster) and `organizations.cell_id`. The panel
  becomes the control plane; each cell runs an agent (or is driven over the Docker API /
  Kubernetes API through the existing `executor.Executor` interface).
- A Kubernetes executor maps one-to-one: organisation → namespace, plan → ResourceQuota
  and LimitRange, organisation network → NetworkPolicy (deny between namespaces),
  `runsc` → RuntimeClass, disk quota → storage quota, proxy → ingress.

## 9. Milestones

Each one ends with tests that prove it, like the rest of the code base.

1. **Spike (1 week)**: gVisor on the target server: an app, PostgreSQL and MariaDB
   under `runsc` (speed), rootless BuildKit under gVisor (works or not), egress rules.
   Decides the build design.
   Script and first results: [`dev/spike`](../../dev/spike/README.md).
2. **Organisations**: tables, migration, `orgFrom(ctx)`, org-filtered store, per-org
   roles, tokens and MCP grants in an organisation. The cross-organisation test over
   every route.
3. **Platform admin**: `platformOnly`, the `/platform` area, sign-up.
4. **Isolation**: per-organisation networks, runtime and container settings, egress
   rules, builders, registry and storage namespaces, domain verification.
5. **Plans and limits**: plan table, sizes, API checks, disk quotas, capacity cap.
6. **Managed databases**: Redis engine, shared PostgreSQL and MariaDB clusters with
   per-database limits and size checks, move from shared to own instance.
7. **App components**: workers and static sites as components, pre-deploy jobs, replicas.
8. **Billing**: provider, webhooks, statuses, suspension, invoices.
9. **Beta**: 5–10 friendly customers, plus an outside security test (try to reach
   another organisation, the panel, the host).

## Open questions

1. Who are the customers: developers deploying their own code, or people using templates?
   (How much build freedom, how simple the UI.)
2. Server: which provider and size for phase 1? (Capacity to sell, cost per GB.)
3. Payment provider: Stripe, or local?
4. gVisor speed for databases: acceptable, or databases on runc?
5. Builds on the customer server, or a separate build server from day one?
6. Relationship with the upstream project (MIT): private fork, or contribute the
   organisation layer back?

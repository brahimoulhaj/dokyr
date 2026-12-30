# Databases

A **database server** is one PostgreSQL, MySQL, MariaDB or Redis container with its own data volume.
It holds one or more **databases**. The API calls it an instance (`instance_id`).

Back to the [docs index](README.md).

## Database servers

Databases → **New database server** creates one in a project, with
an initial database and application user, separate generated administrator credentials,
a persistent Docker volume, and optional CPU/memory caps. Credentials are encrypted with
the panel key. Database servers have no published host ports; applications on the same Docker
network connect internally. PostgreSQL's application user is not a superuser; MySQL's and
MariaDB's application user has privileges on its initial database only.

### Names

An app names a database in `${db.<name>.URL}`, so a name is used once:

- in a project,
- in a named network, whatever the projects,
- among the database servers of the team that are
  [accessible from all projects](#access-from-all-projects).

The panel refuses a second one wherever it could appear: when a database server is created, copied or
restored, renamed, moved to another project, put on a named network or opened to all projects. The same name
in two projects is fine while no app sees both, for example a `main` for staging and one for
production, each on the network of its project. Another team's names never count.

**Settings → Name** renames a database server (`PATCH /api/databases/{id}` with `{"name":"cache"}`, or
`dokyr databases rename`). Its data, container, internal host and passwords do not change, and it
keeps running. Give the apps that use `${db.<old name>.…}` the new reference before their next
deployment, which fails otherwise.

Instances that shared a name before the panel checked this keep running. A reference that could
mean either fails the deployment, and the database server's **Connection** tab says so: rename one of
the two.

### pgvector

PostgreSQL 16, 17 and 18 are also offered **with pgvector** (versions `18-pgvector`,
`17-pgvector` and `16-pgvector`, from the `pgvector/pgvector` image). The `vector` extension is
created in the initial database and in every database added later, since only a superuser may
create it. Everything else, backups included, works as for plain PostgreSQL. An existing
database server does not change version: copy its data into a new one.

### MySQL

MySQL 9.7 and 8.4, the two long-term lines, run without a binary log (there is no replica to
feed, and with one the application user could not create triggers or functions) and without the
performance schema, which alone takes 200 MB. Give a database server 256 MB or more. A user name has
at most 32 characters. The reference is `mysql://<user>:<password>@<host>:3306/<database>`.
Accounts use `caching_sha2_password`: a client that connects without TLS must be allowed to
fetch the server's public key (`allowPublicKeyRetrieval=true` in JDBC).

### Redis

Redis 8 and 7 keep their data in the volume, in an append-only file. A database server has one
generated password, for the user `default`, and its reference is
`redis://default:<password>@<host>:6379/0`. It has no databases or users to manage, and
**backups, Adminer and a public port are not available for Redis**: back up its volume from
the server if you need its data. Without a memory limit in Redis itself, one that outgrows
the database server's memory cap is stopped by the system and started again.

## Adminer

**Open Adminer** on a running database server opens a new tab, automatically signed in as
its initial application user. Existing SQL grants apply; this is not a server root login.
The panel starts one shared `adminer:5.5.1-standalone` gateway on first use and
checks the browser's panel session on every request. Database passwords stay on
the backend. The gateway has no public port when the panel runs in Docker;
native development publishes it only on `127.0.0.1:18081`, behind a random
internal gateway key. API tokens cannot open Adminer.

## Backups and restore

The [Backup page](backups.md#the-backup-page) shows the last backup of every database
server, with its schedule. The rest is on the server's own page.

The database server **Backups** tab creates manual, per-database gzip SQL dumps in an
existing S3 connection and lists status, compressed size and failures. Restore
creates a **new database on the same database server** and grants its initial application
user access; it never overwrites an existing database. PostgreSQL dumps omit
ownership and ACLs; database users, passwords and their grants are not backed up.
MySQL and MariaDB use a single-transaction dump (transactional tables should use InnoDB;
avoid schema changes during a backup). S3 connections with backup records cannot
be removed. Daily and weekly backup schedules are configurable per database in the Backups
tab, using an explicit UTC time and (for weekly schedules) day of week. Pause a
schedule by clearing Enabled. Schedules survive panel restarts; one missed run is
queued when the database server becomes available, then the next future slot is used.
Busy or stopped database servers keep their due slot for retry. The next slot and its
backup job are saved atomically. A failed backup is shown on the policy and is
retried at the next scheduled slot.

## Copying a database into Databases

`POST /api/projects/{id}/import/dokploy/database` creates a database server and fills it from a
PostgreSQL, MySQL, MariaDB or Redis that Dokploy runs on the same server (admins, browser session only). It takes
`url`, `api_key`, `insecure_tls`, the `source` a dry-run import returned, `name`, `version`,
`database_name`, `username`, `cpu_limit` and `memory_mb`, and answers `202` with the database server
and its `create` operation. The source is dumped in full before anything loads, and the load
is one transaction, so a failed copy leaves an empty database (MySQL and MariaDB have no such
transaction: a failed load can leave some tables). An interrupted copy is not
resumed: delete the database server and copy again. The source's password is removed from the
operation when the copy starts. See [Migrate from Dokploy](migrate-from-dokploy.md).

An app that runs the official `postgres`, `pgvector/pgvector`, `mysql`, `mariadb` or `redis`
image has a **Move to Databases** button, which makes the same copy from the app: into its project, and on its
network. The app must be running on the panel's server. Its login is read from its container
(`POSTGRES_USER`, `POSTGRES_PASSWORD`, `POSTGRES_DB`, `REDIS_PASSWORD`, or the `MYSQL_*` and
`MARIADB_*` variables: the root password when there is one that works, else the user's). The app is only read, and
nothing is deleted. When the copy has succeeded, give your apps `${db.<name>.URL}`, deploy
them, then stop and delete the old app. What was written to it after the copy started is not
in the new database, so stop the apps that use it first.

`GET /api/apps/{id}/managed-copy` tells how the app would be copied, and `POST` with `name`,
`version`, `database_name`, `username`, `cpu_limit` and `memory_mb` starts it (browser session
only).

## Retention

Retention keeps the latest 1–365 successful backups belonging to that policy.
After each successful scheduled backup, older successful copies are permanently
removed from S3 before their backup rows are removed. Manual backups and failed
backup rows are retained. Cleanup failures are shown separately from backup
success and retried after the next successful scheduled backup. Paused policies
are not pruned. S3 connections referenced by a policy cannot be removed. Arbitrary
cron expressions, age-based retention and manual backup deletion are not available
yet. Jobs have a ten-minute timeout. Restore verifies gzip integrity using a 0600
temporary SQL file, limited to 20 GiB uncompressed, and removes it afterward;
allow sufficient free temporary disk. Interrupted restores are marked failed and
may leave a partial **new** database for inspection. Restore again under a new name.

## Instances in projects

Each project's **Databases** tab lists only its own database servers, with engine/version,
current status and panel-managed database names. Open a database server to manage its databases,
users and permissions, or use **New database server** to create one in that project.
`GET /api/projects/{id}/databases` provides the same scoped list without credentials.
Use **Settings → Project** to regroup a database server. A named or
isolated network stays the same. A database server on the project network changes network
with its project: stop it before moving it, and start it afterwards.
Dokyr replaces the stopped container on the destination network and reuses
its volume and credentials. Existing clients lose their connections. It cannot move to
a project that is still on the [server's shared network](architecture.md#upgrading-a-populated-installation).
Moving between two projects on that shared network remains a metadata change and can be
done while running. Active operations and duplicate names block moves.
Update app references before redeploying. The API returns HTTP 409 with
`network_change` for a live move between networks.

## Changing the network or runtime

1. Verify a recent backup, then stop the database server. This disconnects clients.
2. Open **Database → Settings → Network and runtime**. Select **Project network**,
   **Isolated** or a named network, or leave the current one unchanged.
3. With Swarm enabled, the server owner can check **Swarm** for a database
   stored on the manager. Leave it unchecked for a standalone container.
   Databases on workers stay on their existing host.
4. Save, then select **Start**. Check the status and test a query from an app
   on the same network. Saving alone leaves the database stopped.

The engine is recreated with the original local volume, hostname and
credentials. Swarm runs one replica pinned to the manager. This provides
neither data replication nor failover to another node. To return to a
standalone container, stop the service, uncheck Swarm, save and start it.

## Access from all projects

A database server is reached only by the apps on its own network: those of its project by default, those
of the same named network, or none when it is isolated. To keep the databases of several projects in one database server, turn on **Settings →
Network and runtime → Accessible from all projects**. It is off by default.

- **What it opens.** Apps in every project of the same team can connect to the database server and use
  `${db.main.URL}` and its other references. Anyone who can edit an app in the team can then read
  and change what its application user can. For apps that must not read each other's data, create a
  database and a user per app under **Databases & users**, and give each app its own user's
  connection details in place of the reference.
- **What stays closed.** Apps are not moved: the database server's container joins the network of each
  app, next to its own, and the apps still cannot reach each other. Other teams never get access,
  and no port is published on the server. The database itself can open connections to the apps
  whose network it joins.
- **Who.** Admins and the owner, in a browser session. Both changes are in the activity log.
- **When.** At once, without a restart. Apps deployed later, moved to another network or project, and
  a database that is recreated are connected as part of that operation. Turning it off closes the
  connections of apps outside the database server's own network, and their next deployment fails while they
  use its reference.

A database on the app's own network wins over a shared one of the same name. Two shared
database servers cannot have the same name (see [Names](#names)).

It is refused, with the reason, for:

| Database server or app | What to do |
| --- | --- |
| Database server on a worker | Not available |
| Database server running on Swarm | Run it as a container first. A shared database server cannot move to Swarm either |
| Database server on the server's shared network (project from before private networks) | Choose another network for it first (see above), or give the project a private network |
| Database server whose project got its private network while it ran | Restart it once: its container is made again on that network |
| App on the server's shared network | Choose **Isolated** or a named network for the app, or give its project a private network: that network holds the apps of every team |

Apps that themselves run on Swarm or on a worker can use a shared database server: it joins their
overlay networks. A running database server that could not be connected to every network says so on its
page, and in the log of the deployment that needed it; restart it, or deploy again, to retry.
If turning the option on fails and the database cannot be taken off the networks it already
joined, the option stays on, so that it never shows closed what is still open. Turn it off once
Docker answers again.

## Connecting an app

On the app, **Environment → Connect database** lists the databases of the team, those
the app can use first. Choose one, or create one there, and choose where its connection is
written: one variable with the full address (`DATABASE_URL`, or `REDIS_URL` for Redis), or separate
variables with a prefix (`DB_HOST`, `DB_PORT`, …). A variable that already has a value is replaced
only after you confirm. **Connect and redeploy** applies it at once; **Connect only** leaves it for
the next deployment.

A database out of the app's reach is listed with the reason and what would open it. Each of these
changes who reaches what, so each asks first:

- **Put the app on the network** of the database, applied by the app's next deployment. The app
  leaves the network it is on, and what is only there.
- **Open to all projects**, for admins and the owner: see
  [Access from all projects](#access-from-all-projects).

An isolated database, or one on the private network of another project, has no network the app can
join: open it to all projects, or choose another network for it in its settings.

By default the variables hold references, read at each deployment. To write them yourself, set
`DATABASE_URL=${db.main.URL}` (for a database server named `main`),
or use `${db.main.HOST}`, `${db.main.PORT}`, `${db.main.DATABASE}`,
`${db.main.USERNAME}` and `${db.main.PASSWORD}`. References look on the app's network, then among the database servers
[accessible from all projects](#access-from-all-projects),
and apply on its next deployment; a missing or stopped database server fails the deploy.

These mean the database created with the server. For another database of the same server, put
its name before the field: `${db.main.shop.URL}` is the database `shop` of the database server `main`,
and `${db.main.shop.HOST}`, `.PORT`, `.DATABASE`, `.USERNAME` and `.PASSWORD` work too. The name
is written as **Databases & users** lists it, dots and dashes included. The **Connection** tab has
the reference of each database, ready to copy.

Every reference is for the database server's application user, the one it was created with. **Create
database** under **Databases & users** asks who uses it:

- **The application user**, the default: the reference works at once, and every app that can use
  the database server can read and change this database.
- **A new user**, for this database alone. No reference reaches it: choose the user in **Connect
  database**, which writes its connection details into the app's variables, the address and the
  password as secrets. Connect again after changing that password.

A database added earlier, or through the API without a user, is closed to the application user: open
it with **Give full access** in the **Connection** tab, or choose a permission under **Databases &
users**. Without access, the deployment fails and says so.

Connection → Reveal shows only the application credentials and requires a browser session.

The connection screen is framework-neutral. Use the environment variable names and URL
format expected by your app, composing a client-specific URL from the individual
connection references when needed. Save and redeploy to apply changes. Client-specific
prefixes and options belong in the app's environment, alongside generic database references.

## Lifecycle operations

Creation, Start, Stop, Restart and Remove run in the background, appear in the navbar's
queue and the existing toast stack, and keep their progress when the user navigates away.
Success toasts appear only on completion; failed operations stay visible until dismissed.
Creation and Start/Restart report ready only after SQL readiness and user initialization.
Operations resume after a panel restart with the same operation ID; intentionally stopped
database servers stay stopped. Remove requires the name of the database server and retains the named data
volume (shown in the UI); it removes the panel record and credentials, so retain connection
details separately if needed. Public ports, backups and restore are
not implemented yet. **Database data has no automatic backup in this increment.**

## Database server API

The API is authenticated: `GET/POST /api/databases`, `GET/DELETE /api/databases/{id}`,
`POST /api/databases/{id}/start|stop|restart`, `GET /api/databases/{id}/connection`,
`GET /api/databases/{id}/logs`, and `GET /api/database-engines`. Mutations return 202 with
an `operation` record. Poll `GET /api/database-operations/{operation-id}` for its result or
`GET /api/database-operations/active` for ongoing work. The final result remains available
after database server removal. Poll the database server for its `status` and observed container `runtime`. Delete takes
`{"name":"main"}`. The logs endpoint returns the last 200 container lines.

## Databases, users and grants

The database server's **Databases & users** tab lists panel-managed databases, users and grants,
including the initial application database and user. It creates additional databases and
users and assigns each user **No access**, **Read only**, **Read & write** (SELECT, INSERT,
UPDATE, DELETE), or **Full access** (also table creation) on each database. Administrator
accounts are excluded. User passwords are generated, stored encrypted and revealed only
through a browser session; creation/grant inputs in operation records are encrypted too.
These operations use the shared queue/toasts and the same lifecycle lock of each database server.
An SQL management failure does not change the healthy database server's Running status.

PostgreSQL presets cover `public`, existing tables/sequences and future objects created by
managed users. Full access permits creation in `public`, without server administration or
arbitrary schema creation. A user owning objects must transfer ownership before access can
be reduced. Initial application access to its original database is protected. MySQL and MariaDB
grants are scoped to one database, with underscore wildcards escaped.

**Sync with server** reads the database server and makes these lists say what is there: databases,
users and permissions made outside the panel (in Adminer, over SQL) are added, the ones
dropped there are forgotten, and each permission is set to the level the server grants
(a level is read from what the user can do: connect, read tables, write them, create in
the database). It runs as a queued operation, only reads, and never changes the server.
A user found this way is marked **Made outside the panel**: the panel has no password for
it, so its connection details are unavailable until its password is rotated here. The
database server's initial database, initial user and that user's access are never touched. Names
the panel cannot handle safely (unusual characters) and administrator accounts are left out.

## Databases, users and grants API

Endpoints: `GET /api/databases/{id}/catalog`, `POST /api/databases/{id}/databases` and
`POST /api/databases/{id}/users` (body `{"name":"analytics"}`; for a database, add
`"user_id"` to give full access to a user of the database server, or `"new_user":"reporter"` to one made
with it), and
`PUT /api/databases/{id}/grants` (body `{"database_id":"…","user_id":"…","access":"read_only"}`).
Writes require a browser session and return a tracked operation (202). User credentials:
`GET /api/databases/{id}/users/{user-id}/connection?database_id={database-id}`, session only,
with a no-store response (409 `external_user` for a user made outside the panel whose
password was not rotated yet). `POST /api/databases/{id}/catalog/sync` starts a sync.

## Testing against real engines

Real SQL permissions, restart and volume persistence can be checked with an isolated
Docker network and temporary volumes (removed by the tests):

```sh
go test ./internal/database -run TestRealDatabaseInstances -v
```

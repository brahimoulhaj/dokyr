# Migrate from Dokploy

Back to the [docs index](README.md).

This guide moves an existing Dokploy server to Dokyr on the **same VPS** in two stages:

1. **Import while Dokploy keeps serving (zero downtime):** Dokyr pulls your projects,
   applications, databases, environment variables, volumes, bind mounts, ports, domains
   and redirects from Dokploy's REST API and creates everything in Dokyr **stopped**,
   reusing Dokploy's Docker volumes and internal service names (`appName`) in place.
2. **Staged cutover (short window):** stop Dokploy's Traefik and workloads, move
   Dokyr's Caddy proxy to ports 80 and 443, apply the imported routes and redirects, and
   start your workloads in Dokyr.

Dokploy's database, volumes and `/etc/dokploy` files are never deleted, so you can roll
back. The volumes are shared, not copied: what your apps write after the cutover stays in
them, and a volume must never be used by Dokploy and Dokyr at the same time.

## What migrates

| Dokploy resource | How Dokyr imports it |
|---|---|
| Applications (Docker image) | Image app (`source_type: image`), matching any registry already added in Dokyr |
| Applications (Git / GitHub / GitLab / Bitbucket) | Git app (`source_type: git`) preserving branch, builder (`dockerfile`, `nixpacks`, `railpack`, `buildpacks`, `static`), build path, Dockerfile path, watch paths |
| Managed Databases (Postgres, MySQL, MariaDB, MongoDB, Redis) | Image app reusing Dokploy's existing `<appName>-data` Docker volume in place, preserving `appName` as a network alias and `externalPort` as a published port |
| Compose stacks | One image app for each service, on the stack's existing volumes. See [Compose stacks](#compose-stacks) |
| Environment variables | Multi-line `.env` parsed; `${{project.*}}` and `${{environment.*}}` references expanded |
| Mounts | Named Docker volumes, bind mounts and inline file mounts |
| Domains & redirects | Routes (hostname, path, `strip_prefix`, HTTPS/HTTP) and host-level redirects (`www.example.com` → `example.com`) applied at cutover |

Anything Dokyr cannot represent directly (such as path-level regex redirects or private
Git/registry credentials that Dokploy does not expose via API) is returned in the `notes`
array.

An app Dokyr cannot accept is left out, with a `skipped` note that says why; the others are
still imported. The usual reason is its Git address: Dokyr takes `https://` addresses without
a login or token in them, and SSH ones (`git@host:org/app.git`). Correct it in Dokploy and
import again. A variable whose name Dokyr does not accept (one with a space, a slash or a digit
in front, for example) is left out the same way, without its app. Settle every `skipped` note
before the cutover: once Dokploy's Traefik stops, a skipped app's domains no longer answer.

### Compose stacks

Dokyr does not run Compose. Each service of a stack becomes an app named after the stack and
the service (`wordpress-db`), or after the stack alone when it has one service or the service
has the stack's name. Dokyr reads the file as Dokploy deploys it. For a stack from a Git
repository, that is the copy Dokploy made when it last deployed the stack.

What is kept:

- **Volumes**, under the names Docker gave them (`<appName>_<volume>`). Nothing is copied.
- **Variables**: the stack's own are filled in where the file uses them, also through
  `env_file: .env`.
- **Files and folders**: a file added in Dokploy becomes a mounted file. Any other relative path
  becomes a bind mount of the stack's folder in `/etc/dokploy/compose`, so keep that folder.
- **Published ports, limits and domains.**
- **`user` and `group_add`.** A group ID is the server's: after moving to another server, check it
  there (`stat -c %g /var/run/docker.sock` for the Docker socket).
- **Connections between the services.** The project's network knows a service as
  `<appName>-<service>`, and variables and start commands are changed to this name. A service
  outside the stack that used the plain name, such as `redis`, must be changed by hand.

What to check in the notes:

- A service built from source uses the image last built on this server, and is not built
  again. To keep building it, create a Git app instead.
- A `command` with arguments only, such as `--requirepass …`, is left out. Write the full start
  command (`redis-server --requirepass …`) in the app **before you deploy it**.
- Health checks, replicas, secrets, configs, extra capabilities and domains written as Traefik
  labels are not converted.
- The names of services inside mounted files are not changed.

Import all services of a stack into the same project, so that they can reach each other. The
API key's user needs the right to create services in Dokploy to read a stack from Git.

## Before you start

1. Take a backup of your VPS or critical databases.
2. In Dokploy, create an API key under **Settings → Profile → API/CLI Keys**.
3. If you use private container registries or private Git repositories, add them in Dokyr
   (**Registry** and **Git connections** in the menu) before deploying.

## Stage 1 — Install Dokyr alongside Dokploy (zero downtime)

Dokploy's Traefik holds ports `80` and `443`, so give Dokyr's proxy two other free ports
for now. Dokploy keeps serving live traffic:

```sh
curl -fsSL https://github.com/brahimoulhaj/paas/releases/latest/download/install.sh \
  | sudo DOKYR_PROXY_HTTP_PORT=8880 DOKYR_PROXY_HTTPS_PORT=8443 sh
```

Forward port `8080` over SSH from your local machine to complete the initial owner setup
and create an API token (or sign in):

```sh
ssh -L 8080:127.0.0.1:8080 root@<your-vps-ip>
```

Open the printed setup link at `http://127.0.0.1:8080/setup?token=…`, create the owner
account, create a Dokyr project, and create a personal API token in
**API tokens** in the menu.

Then, on the server, set the values the commands below use. Keep this shell open, or set
them again in a new one. The commands need `jq`:

```sh
PROJECT_ID=...        # the Dokyr project's ID, from its address in the panel
DOKYR_TOKEN=...       # the Dokyr API token
DOKPLOY_API_KEY=...   # the Dokploy API key
```

### Let Dokyr reach Dokploy

The Dokyr panel fetches Dokploy's data from inside its own container, where `127.0.0.1` is
the panel itself, not the server. Connect the panel to Dokploy's network, where Dokploy
answers at `http://dokploy:3000`:

```sh
docker network connect dokploy-network dokyr
```

Recreating the panel's container, as an update or the cutover does, drops this
connection: run the command again then.

### Import from the panel, service by service

Owners and admins can do the import on the **Migrations** page instead of with the commands
of steps 1 and 2 below. Choose the project, enter `http://dokploy:3000` and the Dokploy API
key, and the page lists every service with its notes. The key stays in the memory of the
browser tab, until you reload it or sign out: it is sent with each request and never stored. Open the panel over HTTPS or the SSH tunnel for this:
over plain HTTP the key crosses the network unencrypted.

- **Import** creates that one service, stopped, as the commands below do for all of them. It
  asks which project it goes into. A service already imported into any project of the team
  shows as imported; to change its project later, select the app in its project and use
  **Move to project**.
- **Several at once:** check the services, then **Import** in the bar at the bottom. They all go
  into the one project you choose. A selection is kept while you search.
- **Only not imported** hides what is already imported or copied. Clear it to see those again.
- **Add domains** adds an imported app's domains. Use it at step 4 of the cutover, with **Only
  not imported** cleared.
- **Copy to Databases** is for PostgreSQL, pgvector, MySQL, MariaDB and Redis. See below.

### Copy a PostgreSQL, MySQL, MariaDB or Redis database into a managed one

An imported database is an app that runs on Dokploy's own volume. A copy is a new
[managed database](databases.md) instead, with backups, users and Adminer (not for Redis),
filled with a dump of Dokploy's. Dokploy's database is only read and keeps running.

- The source must run on the same server, from the official `postgres`,
  `pgvector/pgvector`, `mysql`, `mariadb` or `redis` image. For another image (PostGIS, Redis Stack), import the database as an app.
- The new version is the source's or a newer one. PostgreSQL 15 and older go to 16 or newer,
  MySQL 8.0 and older to 8.4 or newer, Redis 6 to 7 or newer. MySQL stays MySQL and MariaDB
  stays MariaDB. A database that uses pgvector goes to a version with pgvector.
- All of Redis is copied, with its expiry times. The points below are about the others.
- One database is copied, the one Dokploy created. The page names any other on the server.
- MySQL and MariaDB: views, triggers, routines and events are copied, and run as the new
  database's user. Other users and their grants are not copied.
- PostgreSQL: roles, their grants, publications and subscriptions are not copied: everything belongs to
  the new database's user. A database whose row-level security policies name other roles
  fails to load, and stays in Dokploy as it was.
- The dump may be at most 20 GiB, for Redis too, and is held compressed in the panel's
  temporary storage while it loads.

**What is written to Dokploy's database after the copy starts is not in the copy.** Make one
early to test with. At the cutover, stop the apps that write to the database, copy again
under another name, and use that one. Leave the source running until its copy has succeeded:
scale it to zero only after that.

The copy has its own host, user and password, so change the app's connection to
`${db.<name>.URL}` before you deploy it. Do not import the same database as an app too. The
commands below import everything, so use the page for the other services if you copy one. A
rollback to Dokploy loses what was written to the copy since the cutover.

If you already imported the database as an app, use **Move to Databases** on that app: it
makes the same copy from the running app. The app is only read, and stays until you delete it.

### 1. Dry-run preview

Run the importer with `"dry_run": true` first. Nothing is created; review `apps` and
`notes`:

```sh
curl -sS -X POST "http://127.0.0.1:8080/api/projects/${PROJECT_ID}/import/dokploy" \
  -H "Authorization: Bearer ${DOKYR_TOKEN}" \
  -H "Content-Type: application/json" \
  -d '{
    "url": "http://dokploy:3000",
    "api_key": "'"${DOKPLOY_API_KEY}"'",
    "dry_run": true
  }' | jq .
```

To import only specific Dokploy projects, pass `"project_ids": ["<projectId-or-name>"]`.
Pass the same list in every later import call too, the one for the routes included: a call
without it imports the missing projects.
To import single services, pass their `source` values from the dry run as `"sources": [...]`.
Leave `sources` out to import them all; an empty list is refused.
If Dokploy is behind a self-signed HTTPS certificate, add `"insecure_tls": true`. A public
`http://` address needs it too, since it sends the API key unencrypted. Only an owner or
admin can use a `url` inside the server's own network, such as `http://dokploy:3000`.
Redirects are not followed, so give the final address.

### 2. Import workloads (stopped, no routes yet)

Re-run without `dry_run`. Every app and database is created **stopped** with its
existing Docker volumes and `appName` network aliases:

```sh
curl -sS -X POST "http://127.0.0.1:8080/api/projects/${PROJECT_ID}/import/dokploy" \
  -H "Authorization: Bearer ${DOKYR_TOKEN}" \
  -H "Content-Type: application/json" \
  -d '{
    "url": "http://dokploy:3000",
    "api_key": "'"${DOKPLOY_API_KEY}"'"
  }' | tee dokyr-import.json | jq .
```

Keep `dokyr-import.json`: it has the ID of each app in Dokyr, needed for a rollback, and
its `service`, what to stop at cutover: the Docker Swarm service, or for an app of kind
`compose` the Compose project (`<appName>_<service>` is a service of a Swarm stack).

Dokyr remembers which Dokploy resource each app came from. Importing again finds the same
app, also when you renamed it, and never takes another app that only has the same name. For
this, each application, database and Compose stack of an exported `snapshot` needs its Dokploy ID or its
`appName`; a snapshot without them is refused.

## Stage 2 — Cutover from Traefik to Caddy

1. **Record how many replicas each Dokploy service runs**, for a rollback. Do this once,
   before you stop anything. Use the `service` names from the import output, without the Compose
   projects:

   ```sh
   for s in <service-1> <service-2>; do
     docker service inspect "$s" --format \
       '{{.Spec.Name}} {{if .Spec.Mode.Replicated}}{{.Spec.Mode.Replicated.Replicas}}{{else}}global{{end}}'
   done | tee dokploy-replicas.txt
   ```

   Also list the ports they publish:

   ```sh
   for s in <service-1> <service-2>; do
     docker service inspect "$s" --format '{{.Spec.Name}} {{json .Endpoint.Spec.Ports}}'
   done | tee dokploy-ports.txt
   ```

2. **Stop Dokploy's workloads and Traefik**, so that their volumes and ports are free:

   ```sh
   docker service scale <service-1>=0 <service-2>=0
   docker stop dokploy-traefik
   ```

   Before you go on, check that no container of theirs is left. This must print nothing
   for each service:

   ```sh
   docker ps -q --filter label=com.docker.swarm.service.name=<service-1>
   ```

   - A service recorded as `global` cannot be scaled. Stop it with
     `docker service update --constraint-add 'node.labels.dokyr-cutover==1' <service>`.
   - A port published in `ingress` mode (see `PublishMode` in `dokploy-ports.txt`) stays
     taken with no replica running. Release it with
     `docker service update --publish-rm <TargetPort> <service>`.

   - A Compose stack is not a Swarm service. Stop each Compose project with
     `docker compose -p <service> stop`, and check that
     `docker ps -q --filter label=com.docker.compose.project=<service>` prints nothing.

   Leave the `dokploy` service itself running: the next import call reads your domains
   from it. Or pass an exported `snapshot` JSON instead.

3. **Move Dokyr's proxy to ports 80 and 443**, then connect the panel to Dokploy's network
   again:

   ```sh
   sed -i -e 's/^DOKYR_PROXY_HTTP_PORT=.*/DOKYR_PROXY_HTTP_PORT=80/' \
     -e 's/^DOKYR_PROXY_HTTPS_PORT=.*/DOKYR_PROXY_HTTPS_PORT=443/' /var/lib/dokyr/panel.env
   docker compose -f /var/lib/dokyr/compose.yaml up -d --force-recreate
   docker network connect dokploy-network dokyr
   ```

4. **Apply routes and redirects** (idempotent — existing apps are untouched). If you
   imported only some projects, add the same `project_ids` here:

   ```sh
   curl -sS -X POST "http://127.0.0.1:8080/api/projects/${PROJECT_ID}/import/dokploy" \
     -H "Authorization: Bearer ${DOKYR_TOKEN}" \
     -H "Content-Type: application/json" \
     -d '{
       "url": "http://dokploy:3000",
       "api_key": "'"${DOKPLOY_API_KEY}"'",
       "routes": true
     }' | jq .
   ```

5. **Deploy databases first, then applications** from the Dokyr panel (or via
   `POST /api/apps/{id}/deploy`). Because each database mounts its existing
   `<appName>-data` volume and answers to `<appName>` on the project network, your
   existing data and connection strings work immediately.

6. **Verify** your sites over HTTPS and set Dokyr's panel domain in
   **Settings → General**. Once everything is healthy, disconnect the panel from
   Dokploy's network (`docker network disconnect dokploy-network dokyr`) and stop the
   remaining Dokploy control plane (`docker service scale dokploy=0`).

## Rollback

If anything goes wrong during cutover, stop Dokyr's side completely before you start
Dokploy's. Two databases running on one volume can destroy its data. Your apps and Dokyr's
proxy are containers of their own: `docker compose down` stops only the panel.

1. **Wait for running deployments, then stop the imported apps in Dokyr.** An app cannot
   be stopped while it deploys. Cancel its deployment in the panel, or wait; run this until
   it prints nothing, and start no other deployment (a Git push can start one too):

   ```sh
   curl -sS -H "Authorization: Bearer ${DOKYR_TOKEN}" \
     "http://127.0.0.1:8080/api/deployments/active" | jq -r '.[] | "\(.app_name) \(.status)"'
   ```

   Then stop the apps:

   ```sh
   for id in $(jq -r '.apps[].id' dokyr-import.json); do
     curl -sS -X POST -H "Authorization: Bearer ${DOKYR_TOKEN}" \
       "http://127.0.0.1:8080/api/apps/$id/stop"; echo
   done
   ```

   An app you never deployed answers with an error; that is fine.

2. **Stop the panel, then its proxy**, in this order: a running panel starts its proxy
   again. The `sed` command puts the proxy back on its first ports for the next time you
   start the panel:

   ```sh
   docker compose -f /var/lib/dokyr/compose.yaml down
   docker stop dokyr-proxy
   sed -i -e 's/^DOKYR_PROXY_HTTP_PORT=.*/DOKYR_PROXY_HTTP_PORT=8880/' \
     -e 's/^DOKYR_PROXY_HTTPS_PORT=.*/DOKYR_PROXY_HTTPS_PORT=8443/' /var/lib/dokyr/panel.env
   ```

3. **Check that nothing of the imported apps still runs.** Do this now that the panel is
   stopped, since no deployment can start any more. It lists every container of each app,
   extra processes included, and the Swarm services of apps that run as one:

   ```sh
   for id in $(jq -r '.apps[].id' dokyr-import.json); do
     docker ps --filter "label=dokyr.resource=$id" --format 'container {{.Names}} {{.Status}}'
     docker service ls --filter "label=dokyr.resource=$id" --format '{{.Name}} {{.Replicas}}' |
       while read -r service replicas; do
         case "$replicas" in 0/0*) ;; *) echo "service $service $replicas" ;; esac
         docker ps --filter "label=com.docker.swarm.service.name=$service" --format 'container {{.Names}} {{.Status}}'
       done
   done
   ```

   This must print nothing. Stop what it lists with `docker stop <container>` or
   `docker service scale <service>=0`, then run it again. Do not go on while it prints
   anything.

4. **Start Dokploy's Traefik and services** with the replicas you recorded:

   ```sh
   docker start dokploy-traefik
   grep -v ' global$' dokploy-replicas.txt | while read -r service replicas; do
     docker service scale "$service=$replicas" </dev/null
   done
   ```

   Start each Compose project again with `docker compose -p <service> start`.

   For a service recorded as `global`, run
   `docker service update --constraint-rm 'node.labels.dokyr-cutover==1' <service>`.
   Publish each port you removed again, with the values in `dokploy-ports.txt`:
   `docker service update --publish-add published=<PublishedPort>,target=<TargetPort>,protocol=<Protocol>,mode=ingress <service>`.

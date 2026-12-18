# Install and update

Back to the [docs index](README.md).

## Requirements

- Linux, amd64 or arm64. Ubuntu and Debian are what the installer is tried on.
- Root access, and ports 80 and 443 free and open to the internet (the proxy needs them
  for HTTP and for certificates).
- Docker with the Compose plugin; the installer installs Docker when it is missing.
- One panel per server.

## Quick install

On a fresh Ubuntu or Debian server (amd64 or arm64) with ports 80 and 443 open:

```sh
curl -fsSL https://github.com/brahimoulhaj/paas/releases/latest/download/install.sh | sudo sh
```

It installs Docker if needed, starts the panel and prints a one-time setup link
(`http://<server-ip>/setup?token=…`). Options go between `sudo` and `sh`, e.g.
`… | sudo DOKYR_PUBLIC_URL=http://203.0.113.10 sh`. A specific version:
`https://github.com/brahimoulhaj/paas/releases/download/v0.1.1/install.sh`.

The link is valid for 15 minutes and works once; `dokyr setup-token` prints a new one.
Next: [First deploy](first-deploy.md).

What the installer leaves on the server:

| Path | What |
|---|---|
| `/var/lib/dokyr/` | all panel data: `dokyr.db`, `secret.key`, certificates, deployment logs (mode 700) |
| `/var/lib/dokyr/compose.yaml` | the panel's Compose project; rewritten by the installer and by updates |
| `/var/lib/dokyr/panel.env` | `DOKYR_*` settings ([Configuration](configuration.md)); kept across runs |
| `/usr/local/bin/dokyr` | host command that runs the CLI inside the panel container |
| `127.0.0.1:8080` | the panel without the proxy, from the server itself ([Recovery](recovery.md)) |

## Single-node Swarm (opt-in)

Standalone Docker remains the default, even if Docker already belongs to a Swarm.
The installer keeps the selected mode on subsequent runs and refuses in-place
conversion. Use a fresh Linux host to try Swarm with an installer and image built
from the same revision. From the repository on that host, run

```sh
make image installer VERSION=swarm-dev
sudo env DOKYR_PULL=never DOKYR_SWARM=true DOKYR_SWARM_REPLICAS=2 sh bin/install.sh
```

The installer initializes an inactive daemon or reuses a single manager. On a host
with multiple interfaces, pass `DOKYR_SWARM_ADVERTISE_ADDR` with the private host IP.
Keep Swarm management and overlay traffic off the public internet. Dokyr uses an
attachable overlay named `dokyr`. An existing bridge with that name is left intact
and installation stops. Keep v0.50.0 installations single-node. Builds with
[worker management](#managing-swarm-workers) can also accept worker nodes.

An app without mounts, published ports or extra processes runs as a replicated
service. Make sure the app can run multiple instances before raising the global
default of one replica. Change `DOKYR_SWARM_REPLICAS` in `panel.env`, recreate the
panel with `cd /var/lib/dokyr && docker compose up -d`, then redeploy the apps.
Existing services keep their replica count across stop and start.

Each deployment creates a new service alongside the old one. Allow capacity for
both sets of replicas. CPU and memory limits apply per replica. Dokyr waits for
all replicas to run and checks each replica when HTTP or TCP probes are configured.
Caddy then switches to the new service and Dokyr drains the old one. A failed
candidate leaves the previous route in place. Use `docker service ls` and
`docker service ps SERVICE` to check placement and replica counts.

The panel, SQLite, Caddy, databases and other apps stay on the host. Service logs
combine replicas. Terminals, commands and resource samples use one running task.
This mode provides no redundancy against loss of the VPS.

## Upgrade a standalone host to hybrid mode

Use a Phase 2 panel build. Version 0.50.0 has no migration wizard.
**Overview → Docker** shows the runtime selected by Dokyr. Docker can be
a Swarm member while Dokyr still uses the standalone runtime.

1. Finish pending deployments. Save and verify off-host backups of your panel,
   databases and volumes. Keep the panel encryption key safe. Use a trusted
   private network, restrict Swarm traffic to cluster peers and allow capacity
   for the extra network and overlapping deployments.
2. As server owner open **Settings → Servers → Check migration**. Review
   the container count and overlay name. Dokyr checks the original bridge,
   panel, running proxy, Docker membership and network conflicts.
3. Enter the manager's private IPv4 address, confirm backups and select
   **Enable Swarm**. Dokyr takes a local SQLite snapshot in
   `before-swarm-*/panel.sqlite` under the panel data directory, initializes
   a single manager and connects running managed containers and the panel
   to the attachable `dokyr-swarm` overlay. The snapshot contains sensitive
   data and excludes the encryption key and workload data.
4. Check **Overview → Docker** for **Hybrid** and verify existing routes
   and database connections. The original `dokyr` bridge stays in use.
   Leave `DOKYR_SWARM` unchanged. The host-specific `swarm-overlay` file in
   the panel data directory records the overlay ID across panel upgrades.
5. In **Settings → Servers → App runtimes**, select **Swarm** for an eligible
   app's next deployment. Deploy it from the app page. Verify its route and
   `docker service ls`. Hybrid uses one replica on the manager. To move it
   back, select **Standalone** and redeploy. Databases, apps with mounts,
   published ports or extra processes stay standalone.

Activation changes the Docker daemon. If interrupted, check the error and
rerun the check to resume with the same address. Dokyr recognizes its own
manager and overlay by the original bridge ID and skips existing attachments.
It does not automatically remove networks or leave the swarm. Switching apps
back leaves the manager active. Avoid downgrading to a build without hybrid
support while services are active.

## Managing Swarm workers

This feature is in development after v0.50.0. Install the matching panel and
installer on the manager before adding workers. Earlier versions refuse to
start when more than one node is present.

1. Sign in as the server owner and open **Settings → Servers**. The manager
   appears first. The list refreshes every 15 seconds and shows the resources
   Docker reports as capacity, including CPU count and total memory.
2. On the manager over SSH, run `sudo docker swarm join-token worker`. Keep
   the returned command private. Check that it uses the manager's private address.
3. Run that command on a trusted VPS with Docker Engine and private connectivity
   to the manager. The worker only needs Docker. Keep exactly one manager.
4. Check that the new server appears as `ready`. If it does not, check
   `sudo docker node ls` on the manager before retrying.

**Pause** prevents new tasks from being scheduled on a worker while existing
tasks continue running. **Drain** also removes running Swarm tasks from that
worker. Confirm that another eligible node has capacity before draining.
**Activate** allows new tasks again. These actions apply to all Swarm services
on the worker. Dokyr records changes in Activity.

Dokyr deployments remain pinned to the manager in this build. Joining a worker
does not move applications, volumes, databases, Caddy or the panel. The manager
has no maintenance controls in the panel.

## Updating

Two ways, same mechanism:

- **In the panel**: Settings → Updates shows the running version and whether a newer one
  exists (**Check now**), and installs it with **Update now**. **Update automatically**
  checks every hour and installs what it finds; an update waits while a deployment runs.
- **Over SSH**: `dokyr update` (`--check` only reports, `--yes` skips the prompt).

What happens: the new image is pulled, then a short-lived helper container
(`dokyr-updater`) replaces the panel container with one from the new image and the same
configuration (mounts, environment, networks, ports). The panel is away for a few
seconds; the proxy, apps and databases keep running and serving traffic. If the new panel
does not answer its health check within 90 seconds, it is removed and the previous one
comes back; Settings → Updates and the activity log say why.

The installer's `/var/lib/dokyr/compose.yaml` is rewritten to the new image, so running
the installer again later keeps the updated version.

Database migrations run when the new version starts and are not undone by going back to
an older image. Before an update that matters, take a panel backup
([Backups and restore](backups.md)).

When an update seems stuck:

```sh
docker logs -f dokyr-updater   # the helper's own log
docker logs dokyr              # the panel
dokyr version
```

More in [Recovery](recovery.md).

## Install on a server (custom image)

To install a build of your own instead of a published release:

```sh
make image VERSION=0.1.0                       # local build, tagged ghcr.io/brahimoulhaj/paas:0.1.0
make installer VERSION=0.1.0 [IMAGE=...]       # writes bin/install.sh from install/install.sh.tmpl
```

On the server (Linux, amd64 or arm64), as root: `curl -fsSL <url>/install.sh | sh`. It checks
ports 80/443, installs Docker from get.docker.com when missing, creates `/var/lib/dokyr` and the
`dokyr` network, writes `/var/lib/dokyr/compose.yaml` and starts the panel, then prints the
setup link. It also installs a `dokyr` host command that runs the CLI inside the container
(`dokyr setup-token`, `dokyr owner reset-password`). Running it again keeps the data.

Overrides: `DOKYR_IMAGE`, `DOKYR_PUBLIC_URL`, and `DOKYR_PULL=never` to use an image already
loaded with `docker load` (no registry needed for testing).

Other environment variables are listed in [Configuration](configuration.md).

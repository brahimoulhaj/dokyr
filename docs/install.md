# Install and update

Back to the [docs index](README.md).

See [Architecture and VM walkthrough](architecture.md) to choose a runtime and connect a worker.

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
| `/var/lib/dokyr/` | all panel data: `dokyr.db`, `secret.key`, `app.key` (encrypts cookies), certificates, deployment logs (mode 700) |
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

Use Dokyr 0.51.0 or later. Updating alone keeps standalone Docker active.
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
   to their corresponding overlays. Private projects use dedicated overlays and legacy workloads use `dokyr-swarm`. The snapshot contains sensitive
   data and excludes the encryption key and workload data.
4. Check **Overview → Docker** for **Hybrid** and verify existing routes
   and database connections. The original `dokyr` bridge stays in use.
   Leave `DOKYR_SWARM` unchanged. The host-specific `swarm-overlay` file in
   the panel data directory records the overlay ID across panel upgrades.
5. In **Settings → Servers → App runtimes**, select **Swarm** for an eligible
   app's next deployment. Deploy it from the app page. Verify its route and
   `docker service ls`. Hybrid defaults to one replica on the manager. To move it
   back, select **Standalone** and redeploy. Databases, apps with mounts,
   published ports or extra processes stay standalone.

Activation changes the Docker daemon. If interrupted, check the error and
rerun the check to resume with the same address. Dokyr recognizes its own
manager and overlay by the original bridge ID and skips existing attachments.
It does not automatically remove networks or leave the swarm. Switching apps
back leaves the manager active. Avoid downgrading to a build without hybrid
support while services are active.

### Automatic private networking with WireGuard

For a standalone Linux host without a provider network, choose **Set up
WireGuard automatically** during migration. This option creates a new Swarm.
It cannot change the address of an existing Swarm. Leave the box unchecked
to keep using your own private network.

- Use Docker on systemd hosts with Bash, iptables, kernel WireGuard support
  and root access. Dokyr installs wireguard-tools and nftables with apt if
  missing. Reserve 192.168.231.0/24 on all hosts. Overlapping routes stop setup.
- Allow UDP 51820 to the manager from worker addresses. Keep the manager
  endpoint stable. Dokyr leaves provider firewalls unchanged. The dedicated
  dokyr-wg-guard systemd unit blocks incoming host traffic to TCP 2377,
  TCP/UDP 7946 and UDP 4789 outside dokyr-wg and loopback. Check for other
  uses of these ports first. Allow the Swarm ports inside the tunnel in any
  other host firewall and allow forwarding between trusted workers on the hub.
- The manager uses 192.168.231.1. Its public key is recorded in the panel data
  directory. Back up /etc/wireguard securely on each host. The panel snapshot
  excludes these files. A failed migration may leave installed packages,
  firewall rules and the tunnel in place. Fix the error and retry with the
  same mode. Check the wg-quick@dokyr-wg and dokyr-wg-guard units on the host.

In **Add worker**, run the preparation script on the new Docker host.
Verify and paste its **public** key and enter the manager IPv4 address
reachable from that host (usually its public address). Approval immediately
grants the peer private network access. Only authorize trusted hosts. The
same key receives the same address when retried. Obtain the worker token
on the manager over SSH and run the final script in an interactive worker
terminal. Enter the token at the hidden prompt. Never paste it into the panel.
The script checks the tunnel before joining with the private control and
data addresses. Configure separate SSH access below for stateful placement.

Draining a worker leaves its WireGuard permissions intact. After removing it
from Swarm, revoke its key on the manager with
`sudo wg set dokyr-wg peer PUBLIC_KEY remove` and remove that peer block from
`/etc/wireguard/dokyr-wg.conf` before rebooting. Preserve all other peer blocks.

## When Swarm is unavailable

If the manager or its overlay network cannot be used when the panel starts, the panel
starts anyway. **Settings → Servers** shows the reason. Running apps are left alone.
Deployments fail with that reason until Swarm is back. Dokyr checks every 30 seconds
and needs no restart once it is fixed. Then it reconnects the running containers and the
proxy to their networks, and opens the public ports of databases again. The page keeps a
warning until that is done, since some apps and databases can be unreachable meanwhile. It expects one manager and the original overlay
network. Dokyr never replaces a missing overlay itself.

Swarm services keep at most three log files of 10 MB per replica, like standalone
containers. A service created before this limit gets it on its next deployment, or when
it is stopped and started.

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
   to the manager. Docker alone is enough for stateless apps. Keep exactly one manager.
4. Check that the new server appears as `ready`. If it does not, check
   `sudo docker node ls` on the manager before retrying.

**Pause** prevents new tasks from being scheduled on a worker while existing
tasks continue running. **Drain** also removes running Swarm tasks from that
worker. Confirm that another eligible node has capacity before draining.
**Activate** allows new tasks again. These actions apply to all Swarm services
on the worker. Dokyr records changes in Activity.

### Place apps on workers

Joining a worker keeps existing placements intact. In **Settings → Servers →
App runtimes**, choose a target for the next deployment and then deploy from
the app page. **Current deployment** lists the hosts of running Swarm tasks.

- **Swarm · Manager** keeps replicas on the manager.
- **Worker** pins every replica to the selected worker ID. Pausing that worker
  blocks redeployment. Draining or losing it can take the app offline.
- **Spread across hosts** schedules at most one replica per node. Hybrid uses
  two replicas. A Swarm installation uses at least two and honors a higher
  configured count. You need that many ready, active nodes. With only two
  hosts, losing one leaves one replica and one pending task.
- **Standalone** is available in hybrid mode. Apps with published host ports,
  bind mounts or extra processes stay on the original host.

Choose registry images for workers. Each node needs access to
the registry and a compatible image. Dokyr pins the digest after pulling and
passes any configured registry login to Swarm. Use a dedicated read-only login.
The panel's built-in system credential and manager-local Git builds cannot
be used for remote placements. Workers must be trusted with app secrets and
network access to internal services.

Caddy stays on the manager. Dokyr checks every task over the overlay before
switching traffic, adding a TCP probe for running-only checks. Service logs
include remote replicas. Terminal, command and resource sampling need a local
task on the manager. This setup does not replicate the panel or databases.

### Place WordPress and MariaDB on different servers

In a Swarm with an attachable overlay, sign in as the owner. Go to **New app →
Template → WordPress**, choose the worker for **Application server**, enable
database creation and choose the manager for **Database server**. Create the
app, wait for MariaDB to be ready, then deploy. Dokyr sets WordPress database
references using the internal database hostname and port 3306. Leave the
database port unpublished. You can also connect an existing compatible
database in the project.

A worker hosting a named volume or a database needs Docker access over SSH
from the panel. Configure this before selecting it.

1. On the manager, create a directory under the panel data directory at
   `workers/<swarm-node-id>/` (mode 0700). Use `docker node ls --no-trunc`
   to find the ID. Generate a dedicated Ed25519 key pair there with
   `ssh-keygen -t ed25519 -N '' -f key`. Keep `key` private (0600).
2. Save the worker login name in `user`. Copy the worker's
   `/etc/ssh/ssh_host_ed25519_key.pub` through a trusted channel to
   `host.pub`. The panel pins this key when connecting to the node address.
3. In the worker login's `authorized_keys`, prefix the contents of `key.pub`
   with the following options and a space, on the same line. Substitute
   the manager's actual source address and adjust the Docker path if needed.

   ```text
   from="<manager-private-IP>",restrict,command="sudo -n /usr/bin/docker system dial-stdio"
   ```

   The command must run without prompting. Docker access grants root-equivalent
   control of the worker. Protect the key and any backups containing it.

A persistent app runs one replica pinned to its volume's server. A database
runs as a local container on its chosen host, outside Swarm scheduling.
Draining a worker cannot relocate its data. Keep backups off the worker and
restore to a new instance to move a database. A missing worker or volume
requires recovery before the app can resume on that server.

## Updating

Two ways, same mechanism:

- **In the panel**: Settings → Updates shows the running version and whether a newer one
  exists (**Check now**), and installs it with **Update now**. **Update automatically**
  checks every hour and installs what it finds; an update waits while a deployment runs,
  and a version that did not start is tried again on its own only after a day.
- **Over SSH**: `dokyr update` (`--check` only reports, `--yes` skips the prompt; without a
  terminal it updates only with `--yes`).

What happens: the new image is pulled, then a short-lived helper container
(`dokyr-updater`) replaces the panel container with one from the new image and the same
configuration (mounts, environment, networks, ports). The panel is away for a few
seconds; the proxy, apps and databases keep running and serving traffic. If the new panel
does not answer its health check within 90 seconds, it is removed and the previous one
comes back; Settings → Updates and the activity log say why.

The installer's `/var/lib/dokyr/compose.yaml` is rewritten to the new image.

Running a newer release's installer again updates the panel too. It keeps the image when
the panel already runs that release or a later one, a moving tag such as `latest`, or a
build of your own; set `DOKYR_IMAGE` to choose one. If the new panel is not healthy within
two minutes, the installer puts the previous one back.

Database migrations run when the new version starts, before it answers its health check.
They run on a copy that replaces the database only when all of them succeeded, so after a
failed migration the previous panel finds its database unchanged. The database from before
is kept as `/var/lib/dokyr/backups/pre-migrate-v<schema>-<time>.db`; the disk needs room
for that second copy. These files are not deleted automatically: remove the old ones when
you no longer need them. A migration that succeeded is not undone by going back to an older
image. Before an update that matters, take a panel backup
([Backups and restore](backups.md)).

### From v0.57 or older

The panel was rebuilt on Laravel for Go after v0.57. Update as usual, from Settings →
Updates or with the installer. Accounts, passwords, projects and settings are kept, and
`panel.env` needs no change: the panel derives its new settings from it. Everyone signs in
again once, because browser sessions are stored differently.

The new panel only answers at the address in `DOKYR_PUBLIC_URL`, at the panel domain from
Settings → General and, for [recovery](recovery.md) over SSH, at `localhost`. v0.57 answered at any address. If you open the panel at another
one (a public IP when `panel.env` holds a private one, for example), do one of these before
you update: set a panel domain, or correct `DOKYR_PUBLIC_URL` in `/var/lib/dokyr/panel.env`
and apply it with `cd /var/lib/dokyr && docker compose up -d`.

When an update seems stuck:

```sh
docker logs -f dokyr-updater   # the helper's own log
docker logs dokyr              # the panel
dokyr panel:version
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

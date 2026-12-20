# How Dokyr runs and connects applications

[Docs index](README.md) · [Install](install.md) · [First deployment](first-deploy.md)

Start with one Linux server. It runs the panel, stores configuration in SQLite,
and accepts web requests through Caddy. You can keep existing containers there
and run selected apps as Docker Swarm services. Adding a VM gives Swarm another
place to run work. Public DNS and the panel can stay where they are.

**Private project networking (VPC) is optional and on by default.** Projects that already
contain apps or databases at upgrade keep their shared network. Check
**Project → Settings** before relying on isolation. See [Project boundaries](#project-boundaries).

## Who does what

![Caddy routes operator requests to Dokyr and visitor traffic to local or remote apps. The Swarm manager assigns tasks to workers.](diagrams/manager.svg)

Green arrows trace visitor traffic. Both paths use the same Caddy instance. An ordinary app request goes directly
from Caddy to the workload. The panel configures that path during deployment.

| Component | Responsibility |
| --- | --- |
| VM provider or local hypervisor | Creates Linux machines, disks and network interfaces. Dokyr joins existing machines. |
| Dokyr panel | Stores settings and deployment history, resolves variables, builds or pulls images, checks readiness and configures Caddy. Uses the local Docker socket. |
| Docker Engine | Runs containers, attaches networks and mounts volumes on each host. |
| Swarm manager | Assigns tasks to eligible nodes and tries to maintain the requested replica count. Dokyr supports one manager, which can also run tasks. |
| Worker | Pulls the image, runs assigned tasks and reports their state. A task is one scheduled instance of a service. |
| Caddy | Accepts HTTP and HTTPS on the manager, handles certificates and selects the upstream by hostname and path. |

## Choose a runtime

Check **Overview → Docker** first. Docker's own Swarm status alone cannot tell
you which runtime Dokyr uses. These are the default network names.

| Mode | Infrastructure and legacy network | What happens on deploy |
| --- | --- | --- |
| Standalone (installer default) | Local `dokyr` bridge | Docker starts containers on the panel host. |
| Hybrid (existing installation) | Original bridge plus `dokyr-swarm` overlay | Existing apps stay standalone. Choose Swarm per eligible app and redeploy. |
| Swarm (fresh install with `DOKYR_SWARM=true`) | `dokyr` overlay | Eligible apps become services by default. The panel and proxy stay on the manager. |

A bridge connects containers on one machine. An [attachable overlay](https://docs.docker.com/engine/network/drivers/overlay/)
lets standalone containers and Swarm services share a network across machines.
Hybrid migration connects running containers to the corresponding project or
legacy overlay while retaining their original bridge. That lets a new service reach an existing
database without moving its data.

## Create a cluster and add a VM

### 1. Prepare the manager

- **Fresh server with a private network** — Follow the [Swarm installer steps](install.md#single-node-swarm-opt-in).
  Set `DOKYR_SWARM_ADVERTISE_ADDR` to the private IPv4 address reachable from
  future workers. Use a release that supports worker management.
- **Standalone server, including a fresh install that needs automatic WireGuard** —
  Follow the [hybrid migration checklist](install.md#upgrade-a-standalone-host-to-hybrid-mode).
  Verify off-host backups first. As owner, open **Settings → Servers → Check migration**.
  Supply the private manager address or select **Set up WireGuard automatically**
  before enabling Swarm. Confirm existing sites and database connections still work.
- **Existing Swarm** — Use the existing private network if the VM can reach it.
  Dokyr's automatic WireGuard setup only runs when creating a Swarm. If the
  advertised addresses are unreachable, plan private connectivity before joining.
  Do not reinitialize a production cluster to follow this example.

### 2. Create the worker

Create a Linux VM in your hypervisor or cloud account. Install Docker Engine,
start it and check `sudo docker info`. Use a machine outside any existing Swarm.
Check available RAM, disk space and image support for its CPU architecture.
Install Dokyr only on the manager. For the automated tunnel, use a systemd host
with root access and the [WireGuard prerequisites](install.md#automatic-private-networking-with-wireguard).

### 3. Connect the hosts and join

Choose one of the following paths. The private host network carries Swarm
traffic. Docker creates the workload overlay on top of it.

**Existing private network.** Allow TCP 2377 to the manager, TCP and UDP 7946
between nodes, and UDP 4789 between nodes on the trusted network. Keep these
ports off the public internet, especially [Docker's VXLAN data port](https://docs.docker.com/engine/swarm/swarm-tutorial/).
On the manager over SSH, run `sudo docker swarm join-token worker`. Check the
private destination and run the generated command on the VM. On a multi-interface
VM ensure Docker advertises the private address and uses it for the data path.

**Dokyr-managed WireGuard, including a home VM behind NAT.**

![The home VM initiates UDP traffic to the VPS on port 51820. Both nodes exchange Swarm traffic over WireGuard.](diagrams/wireguard.svg)

1. Reserve `192.168.231.0/24` across the hosts. Allow UDP 51820 to the manager
   from the worker's public source in the provider firewall. The VM initiates
   the tunnel and sends [keepalives](https://www.wireguard.com/quickstart/#nat-and-firewall-traversal-persistence).
   Home port forwarding is usually unnecessary. A changing home IP may require
   updating the firewall allowlist.
2. In **Settings → Servers → Add worker**, run the preparation script on the VM.
   Verify its public key and enter that key and the manager's reachable public
   IPv4 address in Dokyr. Approving the key grants network access.
3. On the manager over SSH run `sudo docker swarm join-token worker`. Run the
   final generated script on the VM and enter only the worker token at the
   hidden prompt. Keep the token and private keys out of the panel and logs.
4. The script checks the manager through the tunnel and joins with private
   addresses. The manager acts as the hub. With several workers, allow forwarding
   between trusted peers on the hub. The tunnel covers the cluster subnet,
   leaving ordinary internet traffic on the VM's usual connection.

### 4. Verify and place a test app

On the manager run `sudo docker node ls`. Expect one manager and the VM
listed as **Ready** and **Active**. Check **Settings → Servers** as well.
Adding a worker leaves existing app placements unchanged.

1. Create a test project and an image-based app using a registry image such
   as `nginx:alpine` with container port `80`. Leave host ports and mounts empty.
2. Under **Settings → Servers → App runtimes**, choose the VM as **Worker**.
   Deploy from the app page. Confirm the VM under **Current deployment**.
3. Add a test hostname as described below. Load it over HTTPS. This checks
   the full path from public DNS through the manager to the VM.
4. To test two hosts, choose **Spread across hosts** and redeploy. Verify
   placement with `sudo docker service ls` and `sudo docker service ps SERVICE`,
   replacing `SERVICE` with the deployed service name.

## Placement and deployment

| Selection | Behavior |
| --- | --- |
| Swarm · Manager | All replicas stay on the manager. Hybrid starts with one by default. |
| Worker | Pins the app to one worker. If that VM sleeps, the app can go offline. |
| Spread across hosts | At least two replicas, at most one per node. With two nodes and one down, one task stays pending. |
| Standalone in hybrid mode | Redeploy on the original host as a container. |

Ordinary replicated services require no mounts, published host ports or extra
processes. Remote placements require an image each node can pull. For a Git
app built locally on the manager, publish the image to a registry and use
that image as the deployment source before selecting a worker. For private
images, configure a dedicated registry login with pull access.

For a stateless service, Dokyr creates the candidate service alongside the
current one. Swarm schedules its tasks. Dokyr checks the replicas, switches
Caddy to the new service name and container port, then drains the old version.
A failed readiness check leaves the old route in place. Budget for both
versions during deployment. Docker can replace failed tasks subject to
placement constraints. It cannot create more VMs.

**Stateful workloads** need a separate plan. A named volume belongs to a host.
A pinned worker can host supported volume-backed apps or databases with
[dedicated SSH access](install.md#place-wordpress-and-mariadb-on-different-servers).
Volume-backed apps use recreate deployments with a gap in availability.
Adding replicas does not copy disks, databases or SQLite.

## Domains and routing

For a site with a frontend, API and database, point the DNS A record for
`shop.example.com` at the manager's public IPv4. Add AAAA only if IPv6 reaches
the same proxy. Allow inbound TCP 80 and 443. In each app's **Routing → Add route**,
save the appropriate hostname and path.

![Caddy routes the site root to the frontend and /api to the backend. Only the backend connects to the database in this example.](diagrams/routing.svg)

For example, a request to `/api/orders` goes to the API on port 8080. The longest matching path wins. Caddy
handles HTTPS by default. Dokyr derives its configuration from stored routes
and updates Caddy through its admin API. Moving the API to a worker changes
the internal destination while public DNS still points to the manager.
Set the panel's own domain separately in **Settings → General**.

For a server-side caller in the same project, set
`API_URL=http://${app.api.HOST}:${app.api.PORT}` and redeploy. Use
`DATABASE_URL=${db.main.URL}` for a compatible client. These references resolve
at deployment. The caller uses Docker networking directly. Browser JavaScript
needs a public route such as `/api` because visitors cannot resolve Docker names.
There is no need to publish a database port for this connection.

## Project boundaries

![Caddy routes traffic to apps on two dedicated networks. Each app reaches its own database.](diagrams/project-networks.svg)

**Project → Settings** shows the network policy. The project API returns
`private_network`. The first workload creates the network, so an empty private
project may have no Docker network yet. Renaming a project keeps its network.

| Runtime | Private network | Members |
| --- | --- | --- |
| Standalone | `dokyr-project-<lowercase-project-id>` | Local apps, extra processes and databases |
| Swarm or hybrid | Same name with `-swarm` appended | Services and standalone containers on the project's attachable overlay |

During a hybrid upgrade, running private containers keep their project bridge
and join only their own project overlay. Containers stopped during migration
join that overlay when started. The project ID stays the same across hosts.

Caddy and the containerized panel join project networks for routing and health
checks. Adminer joins on demand. An explicitly enabled database TLS gateway
can reach its database. These are trusted components. Ordinary private workloads
do not join the shared infrastructure network. Dokyr checks network ownership
and fails deployment if it cannot provision the right network.

### Upgrading a populated installation

Existing populated projects remain shared until you choose to migrate them.
Platform admins can also choose shared networking when creating a project.
Any project on the shared network can potentially reach listening services
on other shared projects. Review access before disabling a VPC.

1. As server owner, open **Project → Settings → Check migration**. Review the
   destination and workload counts. Start stopped workloads and let deployments
   and database operations finish. An empty project can switch immediately.
2. Check backups, DNS aliases, published ports and dependencies on other
   projects. Replace cross-project Docker names with appropriate authenticated
   endpoints before enabling isolation. On OrbStack, private standalone bridges
   block outbound internet and host port publishing.
3. Confirm the direction. Dokyr snapshots panel data before starting a populated
   migration. Back up database contents and volumes separately. Running standalone
   containers join the destination without restarting. Their original connections
   remain available during testing. Both networks can reach attached workloads.
4. For Swarm, follow the listed app links and deploy, then check again.
   Review the image or Git revision first. With several services, deploy once
   on both networks, select **Switch new deployments**, then deploy again on
   the destination. A single service needs only the destination deployment.
   Normal deployment strategies apply, including potential downtime for
   stateful workloads.
5. Test public routes, internal DNS and database reads and writes on the new
   network. Select **Finish migration** to disconnect remaining old endpoints.
   Connections using old IPs can drop. Repeat the checks after the switch.
   Until you finish, **Reverse direction** starts the return path. Complete
   any requested redeployments and check again. Reversing the network change
   does not roll back application code or data.

The panel saves the migration phase across restarts. If a step fails, check
Docker membership and rerun the check. Finish project migrations before
upgrading the server to Swarm or moving databases between projects.

### Check connectivity

On the manager, run `docker network ls --filter label=dokyr.project`. Inspect
a local container with `docker inspect --format '{{json .NetworkSettings.Networks}}' CONTAINER`.
For a Swarm service use `docker service inspect --format '{{json .Spec.TaskTemplate.Networks}}' SERVICE`.
Compare the network ID with `docker network inspect NETWORK`. A worker may
only show an overlay while it has local endpoints.

- Check a known listening port from another app in the same project using its
  internal name. From a different private project, verify the same connection
  fails using both the name and the private IP.
- Keep Docker's firewall and inter-network isolation enabled. Published ports
  and public Caddy routes are separate entry points. Require authentication
  and restrict those explicitly. WireGuard secures host traffic between VMs.
- Standard Linux bridges retain outbound access. On OrbStack, ordinary bridges
  allow cross-project IP routing in local tests. Dokyr uses an internal bridge
  with [isolated gateway mode](https://docs.docker.com/engine/network/port-publishing/#gateway-modes)
  there. Private app containers on that bridge lack internet egress and cannot
  publish raw host ports. Use Caddy for inbound web requests. A public database
  gateway also joins the infrastructure network to publish its TLS port.
- Docker needs an available subnet for each project. If network creation
  fails, check the daemon address pools and subnet conflicts. Deleting an
  empty project triggers network cleanup. After disabling VPC, leave the
  former network in place. Docker still resolves the original network name
  when restarting a container, even after it disconnects. Check the panel logs if
  another endpoint keeps the network in use.

Project networks do not change user permissions, provide dedicated hosts or
isolate privileged operators. See [Security](security.md) and [Users and roles](users-and-roles.md).

## Operations and failure checks

| Symptom or task | Check |
| --- | --- |
| VM does not join | Check the manager's advertised address and firewall. For WireGuard, inspect the latest handshake with `sudo wg show dokyr-wg` on the VM. |
| Worker is ready but deployment stalls | Inspect service tasks for registry errors, architecture mismatch or placement constraints. Check overlay connectivity and the app's listening port. |
| Site fails after adding a route | Verify DNS, the matching path and certificate reachability. For upstream errors check that the process listens on the configured container port on all interfaces. |
| Worker maintenance | Pause blocks new assignments. Drain also removes existing Swarm tasks. Move pinned workloads first. Activate after maintenance. Removing a node requires [separate WireGuard revocation](install.md#automatic-private-networking-with-wireguard). |
| Manager outage | Existing worker tasks may continue, but public routing through Caddy, the panel and scheduling depend on the manager. Keep [off-host backups](backups.md) and a [recovery plan](recovery.md). Back up WireGuard configuration separately. |

For implementation details see [deployment](../internal/deploy/deploy.go),
[Swarm scheduling](../internal/executor/swarm.go), [worker join](../internal/wireguard/join.sh)
and [Caddy configuration](../internal/proxy/build.go).

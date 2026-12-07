# Multi-tenant spike

Milestone 1 of [the multi-tenant design](../../docs/design/multi-tenant.md): measure, on the
server we would sell from, what the design assumes.

```sh
# as root, on a throwaway Linux server with Docker
sh dev/spike/multi-tenant.sh --install-gvisor --firewall
```

It writes `spike-<host>-<date>.md` with three sections:

1. **Isolation**: from one organisation's network, can a container reach its own app,
   another organisation's app, a port on the host (the panel), cloud metadata, the
   internet and DNS; and can the shared proxy reach both. First with Docker's defaults,
   then (`--firewall`) with the proposed `DOCKER-USER`/`INPUT` rules.
2. **Speed**: container start, HTTP (nginx, `ab`), PostgreSQL 17 (`pgbench`), MariaDB 11.8
   (`mariadb-slap`) and 4k fsync writes (`fio`), each server limited to 1 CPU and 1 GB,
   under `runc` and, if installed, `runsc`.
3. **Builds**: rootless BuildKit building a small Dockerfile without `--privileged`,
   under each runtime.

Everything it creates is labelled `dokyr.spike=1` and removed at exit, firewall rules
included. `--quick` runs short benchmarks to check the script itself.

## First results: Docker Desktop VM (arm64, runc only, `--quick`)

Not the target server, and no gVisor, so the speed numbers mean nothing yet. What it
already shows:

| Finding | |
|---|---|
| Organisations on separate networks cannot reach each other | Docker's default, holds |
| **A container reaches ports on the host (the panel) through its gateway** | hole with Docker's defaults |
| The proposed rules close it; own app, proxy, internet and DNS still work | confirmed |
| Rootless BuildKit builds without `--privileged` under runc | works (seccomp and AppArmor unconfined) |
| Cloud metadata | blocked here only because Docker Desktop has none; to check on the real server |

Still to run on the target server: everything under `runsc`, metadata, and full-length
benchmarks.

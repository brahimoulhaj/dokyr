# Migrate from Dokploy

Back to the [docs index](README.md).

This guide moves an existing Dokploy server to Dokyr on the **same VPS** in two stages:

1. **Import while Dokploy keeps serving (zero downtime):** Dokyr pulls your projects,
   applications, databases, environment variables, volumes, bind mounts, ports, domains
   and redirects from Dokploy's REST API and creates everything in Dokyr **stopped**,
   reusing Dokploy's Docker volumes and internal service names (`appName`) in place.
2. **Staged cutover (short window):** stop Dokploy's Traefik and workloads, enable
   Dokyr's Caddy proxy on ports 80 and 443, apply the imported routes and redirects, and
   start your workloads in Dokyr.

Dokploy's database, volumes and `/etc/dokploy` files are never deleted, so you can roll
back at any point.

## What migrates

| Dokploy resource | How Dokyr imports it |
|---|---|
| Applications (Docker image) | Image app (`source_type: image`), matching any registry already added in Dokyr |
| Applications (Git / GitHub / GitLab / Bitbucket) | Git app (`source_type: git`) preserving branch, builder (`dockerfile`, `nixpacks`, `railpack`, `buildpacks`, `static`), build path, Dockerfile path, watch paths |
| Managed Databases (Postgres, MySQL, MariaDB, MongoDB, Redis) | Image app reusing Dokploy's existing `<appName>-data` Docker volume in place, preserving `appName` as a network alias and `externalPort` as a published port |
| Environment variables | Multi-line `.env` parsed; `${{project.*}}` and `${{environment.*}}` references expanded |
| Mounts | Named Docker volumes, bind mounts and inline file mounts |
| Domains & redirects | Routes (hostname, path, `strip_prefix`, HTTPS/HTTP) and host-level redirects (`www.example.com` → `example.com`) applied at cutover |

Anything Dokyr cannot represent directly (such as path-level regex redirects or private
Git/registry credentials that Dokploy does not expose via API) is returned in the `notes`
array.

## Before you start

1. Take a backup of your VPS or critical databases.
2. In Dokploy, create an API key under **Settings → Profile → API/CLI Keys**.
3. If you use private container registries or private Git repositories, add them in Dokyr
   (**Settings → Registries** / **Settings → Git**) before deploying.

## Stage 1 — Install Dokyr alongside Dokploy (zero downtime)

Dokploy's Traefik holds ports `80` and `443`, so install Dokyr with its proxy disabled
first. Dokyr listens on `127.0.0.1:8080` while Dokploy keeps serving live traffic:

```sh
curl -fsSL https://github.com/brahimoulhaj/paas/releases/latest/download/install.sh \
  | sudo DOKYR_PROXY_ENABLED=false sh
```

Forward port `8080` over SSH from your local machine to complete the initial owner setup
and create an API token (or sign in):

```sh
ssh -L 8080:127.0.0.1:8080 root@<your-vps-ip>
```

Open the printed setup link at `http://127.0.0.1:8080/setup?token=…`, create the owner
account, create a Dokyr project (note its `PROJECT_ID`), and create a personal API token
in **Settings → API tokens**.

### 1. Dry-run preview

Run the importer with `"dry_run": true` first. Nothing is created; review `apps` and
`notes`:

```sh
curl -sS -X POST "http://127.0.0.1:8080/api/projects/${PROJECT_ID}/import/dokploy" \
  -H "Authorization: Bearer ${DOKYR_TOKEN}" \
  -H "Content-Type: application/json" \
  -d '{
    "url": "http://127.0.0.1:3000",
    "api_key": "'"${DOKPLOY_API_KEY}"'",
    "dry_run": true
  }' | jq .
```

To import only specific Dokploy projects, pass `"project_ids": ["<projectId-or-name>"]`.
If Dokploy is behind a self-signed HTTPS certificate, add `"insecure_tls": true`.
Only an owner or admin can use a `url` inside the server's own network, such as
`127.0.0.1`. Redirects are not followed, so give the final address.

### 2. Import workloads (stopped, no routes yet)

Re-run without `dry_run`. Every app and database is created **stopped** with its
existing Docker volumes and `appName` network aliases:

```sh
curl -sS -X POST "http://127.0.0.1:8080/api/projects/${PROJECT_ID}/import/dokploy" \
  -H "Authorization: Bearer ${DOKYR_TOKEN}" \
  -H "Content-Type: application/json" \
  -d '{
    "url": "http://127.0.0.1:3000",
    "api_key": "'"${DOKPLOY_API_KEY}"'"
  }' | jq .
```

Save the list of `service` names from the response — those are the Dokploy Docker Swarm
services/containers to stop at cutover.

## Stage 2 — Cutover from Traefik to Caddy

1. **Stop Dokploy's workloads and Traefik** (so volumes and ports 80/443 are free):

   ```sh
   # Scale down your Dokploy services (use the `service` names from the import output)
   docker service scale <service-1>=0 <service-2>=0

   # Stop Dokploy's Traefik proxy to release ports 80 and 443
   docker stop dokploy-traefik
   ```

   Keep Dokploy itself running on port `3000` for one more minute so the route cutover
   call can read your domains, or pass an exported `snapshot` JSON.

2. **Enable Dokyr's Caddy proxy** in `/var/lib/dokyr/panel.env`:

   ```sh
   sed -i 's/^DOKYR_PROXY_ENABLED=false/DOKYR_PROXY_ENABLED=true/' /var/lib/dokyr/panel.env
   cd /var/lib/dokyr && docker compose up -d
   ```

3. **Apply routes and redirects** (idempotent — existing apps are untouched):

   ```sh
   curl -sS -X POST "http://127.0.0.1:8080/api/projects/${PROJECT_ID}/import/dokploy" \
     -H "Authorization: Bearer ${DOKYR_TOKEN}" \
     -H "Content-Type: application/json" \
     -d '{
       "url": "http://127.0.0.1:3000",
       "api_key": "'"${DOKPLOY_API_KEY}"'",
       "routes": true
     }' | jq .
   ```

4. **Deploy databases first, then applications** from the Dokyr panel (or via
   `POST /api/apps/{id}/deploy`). Because each database mounts its existing
   `<appName>-data` volume and answers to `<appName>` on the project network, your
   existing data and connection strings work immediately.

5. **Verify** your sites over HTTPS and set Dokyr's panel domain in
   **Settings → General**. Once everything is healthy, you can stop the remaining
   Dokploy control plane (`docker service scale dokploy=0`).

## Rollback

If anything goes wrong during cutover:

```sh
# 1. Stop Dokyr's proxy and panel
cd /var/lib/dokyr && docker compose down

# 2. Start Dokploy's Traefik and scale your Dokploy services back up
docker start dokploy-traefik
docker service scale <service-1>=1 <service-2>=1
```

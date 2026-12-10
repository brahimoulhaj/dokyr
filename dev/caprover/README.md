# Moving from CapRover

`migrate.sh` moves the apps of a CapRover server into Dokyr on the **same server**,
reusing CapRover's Docker volumes in place (nothing is copied), and can move them back.

## 1. Install Dokyr next to CapRover

CapRover holds ports 80 and 443, so Dokyr's proxy starts on other ports:

```sh
curl -fsSL <panel-url>/install.sh | sudo DOKYR_PROXY_HTTP_PORT=8880 DOKYR_PROXY_HTTPS_PORT=8443 sh
```

Open the panel at `http://<server>:8880`, sign in, and create an API token
(Settings → API tokens). Add your private registries (ghcr.io, Docker Hub) under
Registries if you want Dokyr to pull: until then, it deploys the copy of each image
already on the server.

## 2. Import

```sh
export DOKYR_TOKEN=dk_...
sudo -E sh migrate.sh plan     # what would be created
sudo -E sh migrate.sh import   # creates the apps, stopped, in the project "CapRover"
```

Each app keeps its image, variables, port, published ports and volumes
(`captain--<name>`), and answers to `srv-captain--<name>`, so variables like
`DATABASE_URL=postgres://…@srv-captain--db:5432/…` keep working. Domains are routed at
cutover: `<app>.<root domain>` and the app's custom domains. CapRover keeps serving
everything meanwhile.

## 3. Cutover

```sh
sudo -E sh migrate.sh cutover
```

Stops CapRover's proxy (captain-nginx) and the imported apps' services (their published
ports removed), moves Dokyr's proxy to 80/443, routes the domains and deploys the apps,
databases first. Expect a few minutes of downtime. CapRover itself keeps running.

## 4. Roll back, if needed

```sh
sudo -E sh migrate.sh rollback
```

Stops the apps in Dokyr, moves its proxy back to 8880/8443, and restores each CapRover
service's replicas and ports as the cutover recorded them
(`/var/lib/dokyr/caprover-cutover.state`).

The API behind it is `POST /api/projects/{id}/import/caprover` with
`{"config": <config-captain.json>, "dry_run": bool, "routes": bool}`.
Publishing ports and adding network aliases needs an admin (a platform admin on a
multi-tenant panel).

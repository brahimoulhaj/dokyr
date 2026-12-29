# First deploy

Back to the [docs index](README.md).

From a fresh install to an app answering on its own domain over HTTPS. It assumes the
panel is installed ([Install and update](install.md)) and the owner account exists.

## Before you start

- **A domain for the panel (recommended).** Settings → General → panel domain. Until then
  the panel stays on `http://<server-ip>`: fine to look around, but sign-in travels in
  clear text and passkeys need HTTPS ([Sign-in methods](sign-in.md)).
- **DNS for the app.** An `A` record (and `AAAA` if the server has IPv6) for the app's
  domain pointing at the server. The certificate is requested when the domain is first
  used, so the record has to resolve by then.
- **Ports 80 and 443** open to the internet: Let's Encrypt checks the domain through them.

After the owner account is created, the panel asks for its domain, which can be skipped, and
then for the first app. What is left (the panel backup, notifications, a registry) is a
checklist on the Overview. **Dismiss** hides it, and **Settings → Setup checklist** shows it again.

## 1. Create a project

Projects → **Create a project**. A project is a folder for related apps: it holds their
domains, shared variables and databases.

The apps and databases of a project reach each other privately, and other projects do not.
To connect services of different projects, or to keep one apart, open **Network** in its form.
See [Project boundaries](architecture.md#project-boundaries).

## 2. Add an app

In the project, add an app and pick its source. An image or a repository is all it needs: the
name follows from it, and the rest is under **Advanced**, where the defaults suit most apps.

- **Domain** (optional): the domain the app answers on, when you know it already.
- **Container port** (under Advanced): the port the app listens on inside its container. Left
  empty, the first deployment reads it from the image (`EXPOSE`): the only TCP port besides 22
  and 443, or 80 when that is one of several. When the image does not say, the panel tries 80 and
  the deployment log says so; type the port in **App → Settings → General** then.

### From an image

- **Image**: a reference like `nginx:1.27` or `ghcr.io/org/app:tag`. It is pulled on every
  deploy.
- **Registry access**, once a registry is added on the Registry page: *Public image*, or that
  registry for private images.

### From a Git repository

- **Repository access**, once there is a Git connection: *Public repository, by URL* (an https URL), or one
  from Git connections (GitHub App, GitLab token, or a deploy key with an SSH
  URL).
- **Branch**, and under Advanced a **build context** when the app lives in a sub-folder.
- **Builder** (under Advanced): *Automatic* uses the repository's Dockerfile when there is one and Railpack
  otherwise. Nixpacks, Buildpacks and Static (a folder served by Caddy, after an optional
  build command) can be chosen explicitly. Images built without a Dockerfile listen on
  `$PORT`, which the panel sets to the app's container port.

Builds run on the server, two at a time by default; see `DOKYR_MAX_BUILDS` and the build
limits in [Configuration](configuration.md).

### From a template or a Compose file

Templates create a ready-made app (and its database when it needs one). A pasted Compose
file is converted into one app per service; the panel does not run Compose itself. All the apps
made are deployed with **Create and deploy**. The database a template needs is created with it, on
the same network, and the deployment waits for it to start. With **Use an existing one**, the app
is only created: its page then asks which database to connect.

## 3. Set variables and storage

**Create and deploy** starts the app at once. With **Create only** it waits, to set these on
the app page before the first deploy:

- **Environment** (its own tab): runtime variables. **Save and redeploy** puts a change in place
  at once, **Save** keeps it for the next deployment. `${project.NAME}` uses a shared variable of the
  project, `${db.main.URL}` the connection string of a database of the project.
  **Connect database** writes it for you ([Databases](databases.md#connecting-an-app)). A value marked *Secret* is never shown again (type a new
  one to replace it); *Build time* makes it available to the build.
  A name starts with a letter or an underscore and may have dots and dashes, as in
  `discovery.type`. Shells cannot use such a name, which matters in two places:
  - *At build time* only a Dockerfile of your own gets it: `RUN --mount=type=secret,id=a.b`
    reads a secret, and `ARG a.b` sets it for a `RUN ["program"]` without a shell. Railpack,
    Nixpacks, Buildpacks and Static builds leave it out, and the build log names it.
  - *With a start command or a process*, `/bin/sh` starts the program. In Debian and Ubuntu
    images that shell drops these variables, and the deployment log warns about it. Set them
    in the command instead: `exec env discovery.type=single-node program`.
- **Mounts**: a named volume for data that must survive a deploy. An app with a volume
  deploys with *recreate* (the old container stops before the new one starts, a gap of a
  few seconds) instead of *rolling*.
- **Health check**: HTTP (a request answers), TCP (the port accepts a connection) or
  Running (the container stays up). A new version only receives traffic once the check
  passes; if it fails, the new container is removed and the current one keeps serving.

## 4. Deploy

**Create and deploy** has started it already; after **Create only**, or for a change, press
**Deploy** on the app page. The deployment page shows each step with its log: pull or build, start,
health check, switch. If a step fails, the previous version keeps serving and the log
says why.

Settings changed afterwards are flagged as **Changes not deployed** until the next deploy.

## 5. Give it a domain

The panel sends visitors to the app; DNS stays with your DNS provider. Point the record of the
domain at the server, then tell the panel which app answers on it:

1. On the app, **Domains** → **Add domain**.
2. Type it: `example.com` for the whole domain, `example.com/api` for one path
   of it, `*.example.com` for every other name under `example.com`. There is nothing to
   prepare in the panel first.
3. Save. The card of the domain shows whether its DNS record points at this server.

The longest matching path wins, so `/` can go to a frontend and `/api` to a backend, in
the same project or not. **Domains** in the main menu lists every domain of the panel.

The certificate is issued on the first request; plain HTTP is redirected to HTTPS. Behind
a CDN that terminates TLS itself, switch the domain to **HTTP only** from its Actions.

To send `www.example.com` to `example.com` (or an old name to a new one), add a
**redirect** on the domain's page, under Domains: a domain that serves nothing itself and answers every
request with a permanent redirect (308) to `https://<target>`, path and query kept. Point
its DNS record at this server too; it gets its own certificate. A domain has either
apps or a redirect, never both, and a redirect cannot point at another redirect.

## 6. Keep it deployed

- **Deploy on push**: on for a new app. The panel follows the branch, or the tag on its
  built-in registry; a webhook makes it immediate, and watch paths narrow it ([Deploy on push](deploy-on-push.md)).
- **Roll back**: Deployments → **Roll back to this** deploys an earlier image again without
  a build. For a Git app the next deploy or push builds the branch again.
- **Alerts**: Settings → Notifications sends failed deploys, apps that go down, failed
  backups and resource thresholds to a channel ([Monitoring](monitoring.md)).

## When the deploy fails

The app's **Overview** says why, with a button that leads to the setting to change when the
cause is a common one. **Details** holds the raw error, and **Open its log** the whole log.

| Symptom | Usual cause |
|---|---|
| Health check never passes | wrong container port, or the app listens on `127.0.0.1` instead of `0.0.0.0` |
| Build is killed | over the build memory cap (Settings → Builds) |
| Private image or repository refused | no registry or Git connection chosen for the app |
| The domain answers 404 | no app matches the path: the domain has some, but none on `/` |
| Certificate error in the browser | the DNS record does not point at the server yet, or port 80/443 is closed |

The app's **Logs** tab shows the running container's output; a container that keeps
restarting is reported on the dashboard as an app problem.

# Remote CLI

Back to the [docs index](README.md).

> **Not released yet.** This page is for people who work on Dokyr. To run a panel, use the
> [server commands](cli.md) and the web app.

The remote CLI manages a panel from your own machine. It only speaks the panel's HTTP API,
as you, with your role. It is not the [server CLI](cli.md) (`setup-token`, `owner`,
`update`, `restore`), which works on the data directory and runs on the server.

It is a first slice: sign-in and sign-out, who is signed in, projects (list, create), apps (list, show, create, delete), deploying them, database instances, and the images of the built-in registry. The rest (deploy, logs, contexts,
releases for each platform) is planned under M7 in the [Roadmap](../Roadmap.md).

## Build

There are no released binaries yet. From a checkout:

```
make cli          # writes bin/cli/dokyr
```

## In a terminal and in a script

In a terminal the CLI shows frames, colours, a spinner while it waits, and asks for what
is missing: `dokyr login` without a URL asks for the panel, `dokyr projects create`
without a name asks for the name and the description.

In a pipe or a script (no terminal on standard input and output) it never asks and prints
plain text: columns separated by spaces, no frame, no colour. `--json` gives the API's own
JSON. `NO_COLOR=1` turns colours off in a terminal.

`dokyr help`, `dokyr COMMAND --help` and `dokyr completion bash|zsh|fish|powershell`
(the script to load for tab completion) come with every command.

## Sign in

```
dokyr login https://panel.example.com
```

The command prints a short code and opens the panel in your browser. Sign in there as
usual (password, passkey or GitHub), check that the page shows the same code and device,
and approve. The terminal then says who you are signed in as. The CLI never sees your
password.

- `--no-open` prints the link instead of opening a browser. The browser must still run on
  the same machine as the CLI: the approval comes back to a port on `127.0.0.1`.
- A panel on plain HTTP (`http://<server-ip>`) is refused unless you add `--insecure`,
  because the token would travel unencrypted. A panel on this machine
  (`http://localhost:5173` in development) needs no flag.

What you get is an API token of your account, named `CLI on <device>`. It is listed under
**API tokens** with its last use, and revoking it there signs the CLI out. Like every API
token, it cannot create or revoke tokens.

The sign-in is kept in `~/.config/dokyr/config.json` (`$XDG_CONFIG_HOME/dokyr` when set;
the AppData folder on Windows), readable by your user only. Signing in to another panel
adds it and makes it the current one.

## Who am I, and signing out

```
dokyr status          # or: dokyr whoami
dokyr status --json
dokyr logout
```

`status` shows the panel, the user, the role, whether the sign-in still holds, and the
versions of the panel and of the CLI. It asks the panel, so a token revoked there shows as
no longer accepted, and a role changed there shows as it is now. It ends with a failing
exit code when you are not signed in, which makes it usable as a check in a script. The
token is never printed.

`logout` revokes the token on the panel and forgets it on this machine. The token is
forgotten here even when the panel cannot be reached; the command then says to revoke
`CLI on <device>` under API tokens. A panel older than the one that brought this command
cannot revoke for the CLI either, and gets the same message.

## Projects

```
dokyr projects list           # a table: name, apps, running, databases, domains, last deploy, id
dokyr projects list --json    # the list as the API returns it
```

```
dokyr projects create blog --description "The company blog"
dokyr projects create "My wiki" --json     # the new project as the API returns it
dokyr projects create                      # in a terminal: asks for the name and the description
```

A project's name is unique on the panel; the panel's refusal (a taken name, a name too
long) is printed as it comes. Every role but viewer can create a project, unless the
user is limited to [some projects](users-and-roles.md#access-to-some-projects-only).

## Apps

```
dokyr apps list                    # every app, with its project, state and source
dokyr apps list --project Demo     # the apps of one project (name or id)
dokyr apps show api                # one app: state, health, source, addresses, limits
dokyr apps show api --project Demo # when two projects have an app of that name
```

An app is named by its name or its id. The state is the container's: `running`, `stopped`
(you stopped it), `exited` (it stopped by itself), `not deployed`. `show` adds the health
check's verdict, the addresses the app answers at, its extra processes, how many
variables it has (their values are not shown) and whether changes wait for a deploy.
Both take `--json`.

### Create an app

```
dokyr apps create web --project Demo --image nginx:1.27
dokyr apps create api -p Demo --git https://github.com/org/api.git --branch main --port 8080
dokyr apps create                  # in a terminal: asks for the project, name, source and port
```

An app comes from a ready image (`--image`) or is built from a Git repository (`--git`,
with `--branch`, `--builder` and, for a private repository, `--git-source` naming a Git
connection of the panel). Also: `--command`, `--cpu` (cores), `--memory` (MB), and
`-e KEY=VALUE` as often as needed for plain variables. Secrets and build-time variables
are set in the panel.

Without `--port` the first deployment reads the port from the image (its `EXPOSE`), or tries
80 when the image does not say.

In a script the name, `--project` (unless the panel has only one) and a source are required.
The panel validates and its refusal is printed as it comes.

Creating an app does not start it: it runs after its first deploy (`dokyr deploy`).

### Delete an app

```
dokyr apps delete web --project Demo
dokyr apps delete web --yes        # no prompt, for scripts
```

Deleting removes the app's containers, makes its addresses stop answering, and drops its
settings, variables and deployment history. It cannot be undone. In a terminal the
command shows what will go and asks you to type the app's name. In a script it refuses
without `--yes`. A maintainer is refused by the panel: deleting takes an admin or an owner.

## Deploy

```
dokyr deploy api                   # deploy, print the log as it is written, wait for the end
dokyr deploy api --project Demo
dokyr deploy api --no-wait         # start it and return
dokyr deploy api --attach          # follow the deployment in progress; never starts one
dokyr deploy api --json            # no log; the finished deployment as JSON
```

The panel does the work, as it does for the Deploy button: it pulls the image or builds
the repository, starts the new container, checks it answers and switches traffic to it.
The CLI prints the deployment's log while that happens and ends when the deployment
does. The command succeeds only if the deployment succeeded, so `dokyr deploy api &&
…` is safe in a script; a failure prints the panel's reason.

- **Ctrl+C stops following, not the deployment.** It goes on on the server; `--attach`
  follows it again. Cancelling a deployment is done in the panel.
- When the app is already deploying, the command follows that deployment instead of
  failing (with `--no-wait` it fails, since there is nothing to start).
- A connection that drops is taken up where it stopped; no line is lost or repeated.

### Deployments

```
dokyr deployments                  # what is queued or running now, on the whole panel
dokyr deployments api              # the app's latest deployments, newest first
dokyr deployments api --limit 30
```

For an app: the status, what was deployed (an image, or a commit with the first line of
its message), what triggered it, when, how long it took, and a `●` on the deployment that
runs now. Both forms take `--json`.

## Databases

```
dokyr databases list                         # every instance: engine, state, last backup
dokyr databases show main --project Demo     # one instance: where apps reach it, limits, backups
dokyr databases create main -p Demo --engine postgres
dokyr databases stop main                    # also: start, restart
dokyr databases rename main cache            # its data, host and passwords stay
dokyr databases delete main
```

`db` is a shorter name for `databases`. An instance is named by its name or its id, with
`--project` when two projects have one of that name.

**Create** makes the instance's container and data volume, a first database and a user with
a generated password, then waits until the instance is ready (`--no-wait` returns at once).
`--engine` is `postgres`, `mysql`, `mariadb` or `redis`; `--version` defaults to the newest the panel offers;
`--database` defaults to the instance's name with underscores (`main-db` gives `main_db`)
and `--user` to `app`; `--cpu` and `--memory` set limits. In a terminal, what is missing is
asked for. The first creation of an engine downloads its image and can take minutes.

**The password is never shown by the CLI.** Connection details need a signed-in browser:
read them on the instance's page in the panel, or connect the instance to an app there.
The same goes for creating databases and users inside an instance, backups and restores.

**Rename** changes the name in the instance's references: give the apps that use
`${db.main.URL}` the new one before their next deployment. A name is refused when an app
could not tell two databases apart, on **create** as well: see
[Names](databases.md#names).

**Delete** stops and removes the instance's container and takes the instance out of the
panel with its databases, users and backup schedules. **Its data volume stays on the
server**, and the command prints its name. Apps that use the instance's references fail
their next deployment. In a terminal you type the instance's name to confirm; in a script
`--yes` is required. A maintainer is refused by the panel.

## Registry

```
dokyr registry list             # every image in the built-in registry, one line per tag
dokyr registry list shop/api    # the tags of one repository
dokyr registry list --json      # the repositories as the API returns them
```

Each line is one tag: its size, its platforms and the start of its digest. In a script the
first column is the whole name to pull (`registry.example.com/shop/api:latest`). In a
terminal the repository and the tag are two columns, the registry's address is given once
below the table, and a table wider than the terminal is cut to fit, long cells ending in `…`
(use `--json` or a pipe for the full values). `ls` and `images` are other names for `list`.
When the built-in registry is off, the command says so.

## How the sign-in works

An authorization code with PKCE, between three parties:

1. The CLI listens on a free port on `127.0.0.1`, makes a random secret (the verifier) and
   opens `/cli/authorize` on the panel with the port, a state and the SHA-256 of the
   secret (the challenge).
2. You approve in a signed-in browser session. The panel makes a one-time code, valid
   5 minutes, and sends the browser to `http://127.0.0.1:<port>/callback`. The panel builds
   that address from the port alone: a code cannot be sent to another host.
3. The CLI checks the state, then exchanges the code and the verifier at
   `POST /api/cli/token` for the token. A code works once, and not without the verifier,
   so another program on the machine that sees the redirect gains nothing.

Signing out is `POST /api/cli/logout` with the token: it revokes that token and no other.
It is the one thing a token may do to a token; creating and revoking tokens otherwise
needs the browser session.

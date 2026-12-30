# HTTP API

Back to the [docs index](README.md).

Everything the web app does goes through the panel's HTTP API under `/api`, and the same
API is open to scripts with an API token (made on the API tokens page, sent as
`Authorization: Bearer <token>`). A token carries the role and the projects of its user. Some endpoints
answer a browser session only, because they ask for a password, a passkey or a
passphrase: restoring the panel, adding an owner, handing over the panel, the host terminal.

AI agents reach the same API through the MCP endpoint `/mcp`, with the same permissions:
see [AI access (MCP)](mcp.md).

## App and database networking

Set `vpc` on app, database, template, Compose and all-databases restore requests:

| `vpc` | Network |
| --- | --- |
| `"@project"` | The private network of the project. Refused (422) when the project has none |
| `""` | Isolated |
| `"shop"` | The named network `shop`, created on first use. `GET /api/vpcs` lists the names in use |
| left out | The network of the project: its private one, or the server's shared one in a project from before private networks |

Names start with a lowercase letter and contain up to 48 lowercase letters, digits or
hyphens. In responses `vpc: null` is the network of the project; the project's
`private_network` tells which of the two that is.

Use `PUT /api/apps/{id}/vpc` with `{"vpc":"shop"}`, `{"vpc":""}` or `{"vpc":"@project"}`.
For deployed apps, `vpc` stays current while `pending_vpc` holds the next
choice. Send `{"cancel":true}` to discard it. Never-deployed apps change
immediately.

A browser session can use `PUT /api/databases/{id}/placement` on a stopped
database server with `vpc`, `swarm_service` or both. Omitted fields stay unchanged.
Only the server owner can change the runtime. Start the database separately.

`PUT /api/databases/{id}/sharing` with `{"shared":true}` or `{"shared":false}` makes a
database server [accessible from all projects](databases.md#access-from-all-projects) of its team, or
closes it (admins and the owner, browser session only). It answers the database server, whose
`shared` field says which. The change applies at once to a running database server.

`GET /api/apps/{id}/databases` lists the databases of the team as the app will see them after its next
deployment. `problem` is empty when its variables can refer to the database, else `network`, `name`
(another database of that name is in the way) or `shared_network`. `join` is the network that would
bring the app within reach, for `PUT /api/apps/{id}/vpc`; `can_share` says that opening the database
to all projects would do.

A browser session can use `POST /api/apps/{id}/database` to write a connection into the app's
variables:

```json
{"instance_id":"…","variables":{"DATABASE_URL":"URL"},"replace":false}
```

`variables` gives each variable its field: `HOST`, `PORT`, `DATABASE`, `USERNAME`, `PASSWORD` or
`URL`. An app made from a template that uses a database can leave it out: the template's own variables
are filled. `database_id` and `user_id` choose another database or user of the same server; the user must
already have access to the database. It answers `409` with the code `variable_exists` when a variable
has another value and `replace` is not `true`, and `422` when the database is out of the app's reach.
Nothing is deployed.

`PATCH /api/databases/{id}` with `{"name":"cache"}` renames a database server, and with
`{"project_id":"…"}` moves it to another project, one at a time. Like creating, sharing or placing
one, it answers `409` with the code `conflict` when an app could not tell two databases of that
name apart (see [Names](databases.md#names)).

The project's `private_network` tells whether it has its own network, and `network_phase` whether
a migration to or from it is underway. The server's owner runs one with
`/api/projects/{id}/network`. It moves only the workloads whose `vpc` is null.
See [networking](architecture.md#project-boundaries).

## Favorite projects

`PUT /api/projects/{id}/favorite` makes a project a favorite of the calling user, and `DELETE`
undoes it. Both answer 204. `GET /api/projects` reports it as `favorite`. Nobody else sees it.

## The port of an app

`port` may be left out when an app is created. The app then has `port_auto` true and `port` 80,
until its next deployment reads the port its image declares, stores it and turns `port_auto` off.
When the image does not say, it stays true and the deployment tries 80. `PATCH /api/apps/{id}`
with a `port` sets one, and with `"port": 0` asks for the image's again.

## Moving an app to another project

`PUT /api/apps/{id}/project` with `{"project_id":"…"}` puts the app in another project of the
same team. Its routes, volumes and deployments follow, and a running container is left as it
is. The answer's `needs_redeploy` is true when the app takes values from its project
(`${project.X}`, `${app.X}`, `${db.X}`) or is on the project's private network: both change with
the next deployment. The API answers 409 when that project already has an app of this name,
while the app is being deployed, or when an app on its project's private network would land on the
server's shared network.

## API version

`GET /api/meta` needs no sign-in and reports, beside the release (`version`), an
`api_version`:

```json
{ "name": "Dokyr", "version": "1.0.0", "api_version": 1, "setup_required": false }
```

`api_version` is a number of its own, so a client can check that a panel speaks the API
it was written for without knowing which release changed what.

It is raised only by a breaking change:

- an endpoint removed or moved,
- a field removed or renamed, or its type or meaning changed,
- a request that was accepted now refused,
- a permission tightened for API tokens.

It is not raised when an endpoint, an optional request field or a response field is
added. Write clients to ignore fields they do not know.

`1` is the API as of v1.0.0. While releases are numbered 0.x, a breaking change may still
land without raising it. From 1.0.0 on, a breaking change raises the number and the
release notes say what changed.

## Errors

A refused request answers JSON with a stable `code` and a message for people, in the
language of the `Accept-Language` header when the panel has it:

```json
{ "error": { "code": "conflict", "message": "this domain already has an app or a redirect" } }
```

Branch on the status and the `code`, never on the message.

What fails later is stored with its raw text, as Git, the registry or Docker wrote it. When
the panel knows the cause, it answers a `cause` beside it:

```json
{
  "error": "git clone: exit status 128: fatal: could not read Username for 'https://github.com'",
  "cause": { "code": "git_private", "message": "This repository is private, or does not exist." }
}
```

A deployment, the mail server and PowerDNS have `cause` next to their error; an app has
`last_deploy_cause` next to `last_deploy_error`. It is left out when the cause is not known.
Its message follows the language like the ones above. The codes:

| `code` | Cause |
| --- | --- |
| `git_private`, `git_access` | The repository is private or does not exist; the token or deploy key was refused |
| `git_branch`, `git_host`, `build_path` | No such branch, host name, or file or folder to build |
| `image_missing`, `image_access`, `image_limit` | No such image or tag; private image; the registry's download limit |
| `platform` | The image is for another type of processor |
| `database_reach`, `database_access`, `database_missing`, `database_stopped` | A `${db.…}` variable names a database the app cannot reach, a user without access, a database that does not exist, or one that is not running |
| `app_reach`, `variable` | An `${app.…}` or `${project.…}` variable names nothing the app can use |
| `port`, `health` | Nothing answers on the app's port; the health check got a wrong answer or none |
| `exited`, `memory` | The app stopped right after its start; it went over its memory limit |
| `docker`, `addresses`, `disk` | Docker does not answer; the server has no address range left, or no disk space |

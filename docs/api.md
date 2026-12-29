# HTTP API

Back to the [docs index](README.md).

Everything the web app does goes through the panel's HTTP API under `/api`, and the same
API is open to scripts with an API token (made on the API tokens page, sent as
`Authorization: Bearer <token>`). A token carries the role of its user. Some endpoints
answer a browser session only, because they ask for a password, a passkey or a
passphrase: restoring the panel, handing over ownership, the host terminal.

AI agents reach the same API through the MCP endpoint `/mcp`, with the same permissions:
see [AI agents (MCP)](mcp.md).

## App and database networking

`GET /api/vpcs` lists available network names. Set `vpc` on app, database,
template, Compose and whole-instance restore requests. A value of `"shop"`
joins or creates that VPC. Use `""` to isolate the workload. Names start
with a lowercase letter and contain up to 48 lowercase letters, digits or
hyphens. The UI sends an explicit choice. Older clients that omit the field
retain legacy behavior. Responses identify those workloads with `vpc: null`.

Use `PUT /api/apps/{id}/vpc` with `{"vpc":"shop"}` or `{"vpc":""}`.
For deployed apps, `vpc` stays current while `pending_vpc` holds the next
choice. Send `{"cancel":true}` to discard it. Never-deployed apps change
immediately.

A browser session can use `PUT /api/databases/{id}/placement` on a stopped
instance with `vpc`, `swarm_service` or both. Omitted fields stay unchanged.
Only the server owner can change the runtime. Start the database separately.

`PUT /api/databases/{id}/sharing` with `{"shared":true}` or `{"shared":false}` makes an
instance [accessible from all projects](databases.md#access-from-all-projects) of its team, or
closes it (admins and the owner, browser session only). It answers the instance, whose
`shared` field says which. The change applies at once to a running instance.

`PATCH /api/databases/{id}` with `{"name":"cache"}` renames an instance, and with
`{"project_id":"…"}` moves it to another project, one at a time. Like creating, sharing or placing
one, it answers `409` with the code `conflict` when an app could not tell two databases of that
name apart (see [Names](databases.md#names)).

The project `private_network` and `network_phase` fields and the
`/api/projects/{id}/network` migration endpoint concern legacy workloads only.
See [networking](architecture.md#project-boundaries).

## Favorite projects

`PUT /api/projects/{id}/favorite` makes a project a favorite of the calling user, and `DELETE`
undoes it. Both answer 204. `GET /api/projects` reports it as `favorite`. Nobody else sees it.

## Moving an app to another project

`PUT /api/apps/{id}/project` with `{"project_id":"…"}` puts the app in another project of the
same team. Its routes, volumes and deployments follow, and a running container is left as it
is. The answer's `needs_redeploy` is true when the app takes values from its project
(`${project.X}`, `${app.X}`, `${db.X}`) or is on the project's private network: both change with
the next deployment. The API answers 409 when that project already has an app of this name, or
while the app is being deployed.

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
{ "error": { "code": "conflict", "message": "this hostname already has routes or a redirect" } }
```

Branch on the status and the `code`, never on the message.

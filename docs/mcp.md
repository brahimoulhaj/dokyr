# AI access (MCP)

Back to the [docs index](README.md).

The panel is a [Model Context Protocol](https://modelcontextprotocol.io) server. Claude
(claude.ai, Desktop, Claude Code), ChatGPT, VS Code, Cursor and any other MCP client can
list projects, read logs, deploy, create apps, databases and routes, as you.

The endpoint is `https://<panel-domain>/mcp` (Streamable HTTP, stateless). API tokens →
**AI access** shows the address and ready-made commands for this panel.

## What an agent may do

Exactly what its user may do with an [API token](api.md), no more:

- **The role applies.** A maintainer's agent cannot delete; an admin's can; a viewer's only
  reads. An agent of a member limited to some projects sees only these. A role change
  or a removed user applies to the agent's next request.
- **Browser-only stays browser-only.** Endpoints that need a signed-in browser session
  answer `session_required`: API tokens, users and invites, the host terminal, cron jobs,
  database credentials and backups, panel backups, sign-in settings.
- **Everything is in Activity**, under the user's name with the agent's: `you@example.com
  (token Claude via MCP)`.

This is not a second set of rules. Each tool is a call to the HTTP API made in-process as
the agent's user, through the same handlers the web app uses (`internal/mcpserver`,
`internal/api/mcp.go`). A permission added to the API applies to agents too. The tool
list only hides what the user's access would refuse anyway: delete tools for a
maintainer, every write tool for a read-only connection.

## Connect with OAuth (recommended)

Needs the panel on its HTTPS domain (Settings → General). Then the client only needs the
URL:

- **Claude** (claude.ai, Desktop): Settings → Connectors → Add custom connector, URL
  `https://<panel-domain>/mcp`.
- **Claude Code**:

  ```sh
  claude mcp add --transport http dokyr https://<panel-domain>/mcp
  ```

  then `/mcp` in Claude Code to sign in.
- **ChatGPT** (developer mode), **VS Code**, **Cursor**: add a remote MCP server with the
  same URL.

The client opens the panel in your browser. Sign in if needed; the page shows the
application's name, where it sends you back and your account. Choose **everything your
role allows** or **read only**, then Approve.

Connected applications are listed under API tokens → **Connected applications**, with
their access and when they were last used. **Disconnect** ends one at once.

### How it works

The panel is its own OAuth 2.1 authorization server, following the MCP authorization
specification:

| | |
|---|---|
| Discovery | `401` with `WWW-Authenticate: Bearer resource_metadata=…`; `/.well-known/oauth-protected-resource/mcp` (RFC 9728) and `/.well-known/oauth-authorization-server` (RFC 8414) |
| Clients | Client ID Metadata Documents (the client ID is an https URL of the client's own; fetched from public addresses only, cached a day) and dynamic registration (RFC 7591) for clients that still use it. Public clients only: no secrets |
| Flow | authorization code with PKCE (S256 required), `iss` in the redirect (RFC 9207) |
| Redirects | exact match; https, http on a loopback address (any port, RFC 8252) or a private-use scheme |
| Tokens | access token 1 hour, refresh token 30 days, rotated on every use. A refresh token used twice revokes the whole grant. Stored as SHA-256 hashes only |
| Audience | tokens are issued for `https://<panel-domain>/mcp` (RFC 8707) and accepted there only, not on `/api` |
| Scopes | `mcp:read` (GET requests only), `mcp:write` (everything the role allows). A client asking for none gets both, unless the user picks read only |
| Revocation | `POST /oauth/revoke` (RFC 7009), or Disconnect in the panel |

Codes live 5 minutes in memory and work once; a panel restart only means approving again.
Approving needs the browser session: an API token or an agent cannot approve another
agent.

## Connect with an API token

Works everywhere, including a panel on `http://<server-ip>` where OAuth is not offered.
Create a token under API tokens and send it as a header:

```sh
claude mcp add --transport http dokyr https://<panel-domain>/mcp --header "Authorization: Bearer <token>"
```

Clients configured with JSON (Cursor, Windsurf…):

```json
{
  "mcpServers": {
    "dokyr": {
      "url": "https://<panel-domain>/mcp",
      "headers": { "Authorization": "Bearer <token>" }
    }
  }
}
```

The token has your role and full write access; revoke it under API tokens.

## Tools

| Area | Read | Write | Delete (owner, admin) |
|---|---|---|---|
| Account | `whoami`, `search` | | |
| Projects | `list_projects`, `get_project`, `get_project_environment` | `create_project`, `update_project`, `set_project_environment` | `delete_project` |
| Apps | `list_apps`, `get_app`, `list_app_problems`, `get_app_logs`, `get_app_metrics`, `list_templates` | `create_app`, `create_app_from_template`, `update_app`, `deploy_app`, `app_action` (start, stop, restart) | `delete_app` |
| Deployments | `list_deployments`, `get_deployment`, `get_deployment_log` | `cancel_deployment`, `rollback_deployment` | |
| Databases | `list_databases`, `list_database_engines`, `get_database`, `get_database_logs`, `list_database_backups` | `create_database`, `database_action` | `delete_database` |
| Routes | `list_routes`, `get_app_routes` | `create_route`, `update_route` | `delete_route` |
| Server | `list_activity`, `get_host_metrics`, `get_docker_metrics` | | |
| Anything else | `api_request`: any `/api/` endpoint, with the same rules (GET only on a read-only connection) | | |

Tools carry MCP annotations (`readOnlyHint`, `destructiveHint`, `idempotentHint`), so
clients can ask before a write or a delete. Inputs use the HTTP API's field names. A
refused request comes back as a tool error with the API's status and code (`403
forbidden: …`), which the agent reads and can explain.

## Security notes

- An agent acts with your role. Prefer **read only** for an agent that only needs to
  look, a maintainer account for one that must not delete, and an account limited to
  [some projects](users-and-roles.md#access-to-some-projects-only) for one that has no business in the others.
- What an agent reads (logs, variables that are not secret, deployment output) goes to
  the AI provider behind it.
- `/mcp` refuses an `Origin` other than the panel's own or a local development tool.
  OAuth endpoints answer any origin (CORS): they never read the session cookie.
- Registration is open, as the protocol requires, but rate limited and capped at 500
  clients; a registered client can do nothing until a user approves it.

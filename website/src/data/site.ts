export const repo = 'https://github.com/brahimoulhaj/paas';
export const sitePath = (path: string) => import.meta.env.BASE_URL.replace(/\/$/, '') + path;
export const releases = `${repo}/releases`;
export const installCmd =
  'curl -fsSL https://github.com/brahimoulhaj/paas/releases/latest/download/install.sh | sudo sh';

// Deploy logs are written by the server in English in every language, so they stay here.
export const sourceLogs = {
  git: [
    ['$', 'git push origin main'],
    ['>', 'push received, commit 4f2a91c'],
    ['>', 'builder auto picked railpack (no Dockerfile)'],
    ['>', 'image app-shop:4f2a91c built in 41s'],
    ['>', 'health check GET /up passed (200, 3/3)'],
    ['ok', 'live at https://shop.example.com'],
  ],
  image: [
    ['image', 'ghcr.io/example/api:1.8.2'],
    ['port', '8080'],
    ['limits', '1 CPU, 512 MB'],
    ['>', 'pulled from a private registry'],
    ['>', 'health check TCP :8080 passed'],
    ['ok', 'live at https://api.example.com'],
  ],
  compose: [
    ['services:', ''],
    ['  web:', 'image: ghost:5'],
    ['  db:', 'image: mysql:8'],
    ['>', 'converted into 2 apps and 1 shared volume'],
    ['>', 'database__connection__host = ${app.db.HOST}'],
    ['ok', '2 apps ready to deploy'],
  ],
  template: [
    ['search', 'n8n'],
    ['>', 'volumes, variables and generated secrets'],
    ['>', 'needs PostgreSQL, connect instance "main"'],
    ['>', 'DB_POSTGRESDB_HOST = ${db.main.HOST}'],
    ['>', 'N8N_ENCRYPTION_KEY = (secret)'],
    ['ok', 'ready to deploy'],
  ],
} as const;

export const builders = ['Automatic', 'Dockerfile', 'Railpack', 'Nixpacks', 'Buildpacks', 'Static'];

export const mcpLogs = {
  oauth: [
    ['$', 'claude mcp add --transport http dokyr https://panel.example.com/mcp'],
    ['>', 'GET /.well-known/oauth-protected-resource/mcp'],
    ['>', 'OAuth 2.1 + PKCE (S256) in your browser'],
    ['>', 'scope: mcp:read or everything your role allows'],
    ['>', 'refresh token rotated on every use'],
    ['ok', 'connected as you@example.com (Claude via MCP)'],
  ],
  tools: [
    ['read', 'get_app_logs, get_app_metrics, list_deployments'],
    ['write', 'deploy_app, create_app, create_database, create_route'],
    ['delete', 'owner and admin only (hidden for maintainers)'],
    ['guard', 'users, backups and host terminal stay browser only'],
    ['audit', 'logged in Activity under your account and client'],
    ['ok', 'same HTTP API handlers and permissions as the panel'],
  ],
  token: [
    ['$', 'claude mcp add --transport http dokyr https://panel.example.com/mcp \\'],
    ['', '  --header "Authorization: Bearer dkr_..."'],
    ['>', 'works on any panel, including plain http://<ip>'],
    ['>', 'inherits your role, revocable under API tokens'],
    ['>', 'supports Cursor, VS Code and JSON MCP configs'],
    ['ok', 'stateless Streamable HTTP at /mcp'],
  ],
} as const;

export const mcpClients = ['Claude', 'Claude Code', 'ChatGPT', 'VS Code', 'Cursor'];

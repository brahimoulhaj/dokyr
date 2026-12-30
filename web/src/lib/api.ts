import { metricsPoll, poll } from './live'
export class ApiError extends Error {
  constructor(
    public status: number,
    public code: string,
    message: string,
  ) {
    super(message)
  }
}

export async function api<T>(path: string, init?: { method?: string; body?: unknown }): Promise<T> {
  return (await request<T>(path, init)).data
}

/** A page of a list, and how many items the list has in all (the X-Total-Count header). */
export type Page<T> = { items: T[]; total: number }

export async function apiPage<T>(path: string): Promise<Page<T>> {
  const { data, res } = await request<T[]>(path)
  const total = Number(res.headers.get('X-Total-Count'))
  return { items: data ?? [], total: Number.isFinite(total) ? total : (data?.length ?? 0) }
}

async function request<T>(path: string, init?: { method?: string; body?: unknown }): Promise<{ data: T; res: Response }> {
  let res: Response
  try {
    res = await fetch('/api' + path, {
      method: init?.method ?? 'GET',
      credentials: 'same-origin',
      headers: init?.body === undefined ? undefined : { 'Content-Type': 'application/json' },
      body: init?.body === undefined ? undefined : JSON.stringify(init.body),
    })
  } catch {
    throw new ApiError(0, 'network', 'Cannot reach the server.')
  }
  if (res.status === 204) return { data: undefined as T, res }
  const data = await res.json().catch(() => null)
  if (!res.ok) {
    throw new ApiError(
      res.status,
      data?.error?.code ?? 'error',
      data?.error?.message ?? `Request failed (${res.status}).`,
    )
  }
  return { data: data as T, res }
}

export type Meta = { name: string; slug: string; version: string; api_version?: number; setup_required: boolean; weak_passwords?: boolean }
export type HostMemory = { total: number; used: number; available: number; percent: number }
export type HostInterface = { name: string; received: number; sent: number; receive_rate: number | null; send_rate: number | null; errors: number; drops: number }
export type HostMetrics = {
  collected_at: string
  hostname: string
  os: string
  arch: string
  uptime_seconds: number | null
  cpu: { cores: number; model: string; percent: number | null; load: number[] | null }
  memory: HostMemory | null
  swap: HostMemory | null
  disk: (HostMemory & { path: string; inodes_percent: number | null }) | null
  network: { received: number; sent: number; receive_rate: number | null; send_rate: number | null; interfaces: HostInterface[] } | null
  history: { at: string; cpu: number | null; memory: number | null; receive_rate: number | null; send_rate: number | null }[]
  unavailable: string[]
}

export const hostMetricsQuery = {
  queryKey: ['host', 'metrics'] as const,
  queryFn: () => api<HostMetrics>('/host/metrics'),
  refetchInterval: metricsPoll('host', 5_000), // pushed while the metrics stream is up
  staleTime: 4_000,
  retry: 1,
}

export type DockerUsage = { count: number; active: number; size: number | null; reclaimable: number | null }
export type DockerMetrics = {
  mode?: 'standalone' | 'hybrid' | 'swarm'
  checked_at: string
  collected_at: string | null
  online: boolean
  engine: {
    name: string; version: string; api_version: string; os: string; architecture: string; kernel: string
    storage_driver: string; logging_driver: string; cgroup_driver: string; cgroup_version: string
    root_dir: string; runtime: string; cpus: number; memory: number; live_restore: boolean
  } | null
  containers: { total: number; running: number; paused: number; stopped: number } | null
  images: number | null
  networks: number | null
  storage: { containers: DockerUsage; images: DockerUsage; volumes: DockerUsage; build_cache: DockerUsage } | null
  storage_at: string | null
  unavailable: string[]
}

export const dockerMetricsQuery = {
  queryKey: ['docker', 'metrics'] as const,
  queryFn: () => api<DockerMetrics>('/docker/metrics'),
  refetchInterval: metricsPoll('docker', 15_000), // pushed while the metrics stream is up
  staleTime: 10_000,
  retry: 1,
}
export type Role = 'owner' | 'admin' | 'maintainer' | 'viewer'
/** The projects a member sees: all of them, or only `project_ids`. Owners and admins see all. */
export type ProjectAccess = { all_projects: boolean; project_ids: string[] }
/** `original_owner`: the owner no other owner can change or remove. */
export type User = ProjectAccess & { id: string; email: string; role: Role; original_owner: boolean; created_at: string }
/** An organisation: one customer of the panel. `role` is the signed-in user's in it. */
export type Org = { id: string; name: string; slug: string; status: 'active' | 'suspended'; role?: Role; created_at: string }
/** Who is signed in: their role in `org`, where the panel acts, and their other organisations. */
export type Me = User & { platform_admin: boolean; org: Org; orgs: Org[] }
/** A pending invitation; `token` (the secret of its link) only in the response that creates it. */
export type Invite = ProjectAccess & { id: string; email: string; role: Role; expires_at: string; created_at: string; expired: boolean; token?: string; emailed?: boolean; email_error?: string }
export const inviteMailQuery = { queryKey: ['invites', 'mail'] as const, queryFn: () => api<{ available: boolean; channel: string }>('/invites/mail') }
export const usersQuery = { queryKey: ['users'] as const, queryFn: () => api<User[]>('/users') }
export const invitesQuery = { queryKey: ['invites'] as const, queryFn: () => api<Invite[]>('/invites') }

export const metaQuery = {
  queryKey: ['meta'] as const,
  queryFn: () => api<Meta>('/meta'),
  staleTime: Infinity,
}

export type HostTerminalSettings = { enabled: boolean; user: string; idle_minutes: number; available: boolean; unlocked: boolean; passkey: boolean }
export const hostTerminalQuery = { queryKey: ['host-terminal'] as const, queryFn: () => api<HostTerminalSettings>('/host/terminal/settings') }

export type CronRun = {
  id: string; source: 'schedule' | 'manual'; actor: string; status: 'running' | 'ok' | 'failed'
  started_at: string; finished_at: string | null; exit_code: number; error: string; output: string
}
export type CronJob = {
  id: string; name: string; schedule: string; command: string; user: string; enabled: boolean
  next_run_at: string | null; last_run: CronRun | null; created_at: string; updated_at: string
}
/** `enabled` is the host access switch of Settings; `default_user` its run-as user ('' when none is set). */
export type CronJobList = { jobs: CronJob[]; enabled: boolean; default_user: string; unlocked: boolean; passkey: boolean }
export const cronJobsQuery = { queryKey: ['cron-jobs'] as const, queryFn: () => api<CronJobList>('/cron-jobs') }
export const cronRunsQuery = (id: string) => ({ queryKey: ['cron-jobs', id, 'runs'] as const, queryFn: () => api<CronRun[]>(`/cron-jobs/${id}/runs`) })

// Resolves to null when signed out, so "no session" is data rather than an error.
export const meQuery = {
  queryKey: ['me'] as const,
  queryFn: async (): Promise<Me | null> => {
    try {
      return await api<Me>('/auth/me')
    } catch (e) {
      if (e instanceof ApiError && e.status === 401) return null
      throw e
    }
  },
  staleTime: 60_000,
}

export type Project = {
  private_network: boolean
  network_phase: '' | 'prepare' | 'switch'
  id: string
  name: string
  description: string
  app_count: number
  created_at: string
  updated_at: string
  // On the list only: whether it is a favorite of the signed-in user, then its summary.
  favorite?: boolean
  apps_running?: number
  apps_stopped?: number
  apps_not_deployed?: number
  /** Apps whose newest deployment failed, whether or not an older one runs. */
  apps_failed?: number
  databases?: number
  domains?: number
  last_deploy_at?: string | null
  last_deploy_status?: string
  last_deploy_app?: string
}

export type AppProblem = { app_id: string; app_name: string; project_id: string; project_name: string; runtime_state: string }
export const appProblemsQuery = {
  queryKey: ['apps', 'problems'] as const,
  queryFn: () => api<AppProblem[]>('/apps/problems'),
  refetchInterval: poll(5_000),
}

export type AppMount = { type: 'bind' | 'volume' | 'file'; source: string; target: string; read_only: boolean; content: string }

/** An extra container of the app with its own command: a queue worker, a scheduler. */
export type AppProcess = { name: string; command: string }

/** Where an app variable is available: in the container, in the image build, or both. */
export type EnvScope = 'runtime' | 'build' | 'both'
export type EnvMeta = { scope: EnvScope; secret: boolean }

export type App = {
  /** The network the next deployment moves it to; '@project' is the project's own. */
  pending_vpc: string | null
  /** null is the network of its project, '' none but its own, anything else a named one. */
  vpc: string | null
  mounts: AppMount[]
  processes: AppProcess[]
  /** What each extra process is doing right now; only on a single app. */
  process_states?: { name: string; state: string }[]
  /** Without the secret values: the API never returns those. */
  environment: Record<string, string>
  /** Scope and secrecy of the variables that are not runtime and plain; a secret is listed here by name only. */
  environment_meta: Record<string, EnvMeta>
  /** Variable names in their owner's order, with "# comment" and "" (blank) lines between. */
  environment_order: string[]
  id: string
  project_id: string
  name: string
  source_type: 'image' | 'git'
  /** Image apps: the private registry pulled from with credentials; '' = public. */
  registry_id: string
  /** The deploy webhook is on. */
  deploy_hook: boolean
  /** Id of the template the app was created from; '' = none. */
  template: string
  /** Settings changed since the running deployment: a redeploy applies them. Only on the app's own request. */
  needs_redeploy?: boolean
  /** The engine of a database this app runs that can be copied into Databases; '' = none. */
  database: string
  /** Image apps only; empty for a Git app. */
  image: string
  /** Git connection used to fetch a private repository; empty = public. */
  git_source_id: string
  /** Git apps only; empty for an image app. */
  git_repository: string
  git_branch: string
  builder: string
  /** Folder inside the repository; empty = its root. */
  build_context: string
  /** Relative to the build context. */
  dockerfile_path: string
  build_options: BuildOptions
  /** Replaces the image's entrypoint and command, run by /bin/sh -c; empty = the image's own. */
  start_command: string
  /** User the container runs as (1000:1000, or a name in the image); empty = the image's own. */
  run_as: string
  /** More groups for that user, by ID or name. */
  groups: string[]
  /** rolling, or recreate (stop old first, short gap) for an app with a volume or a host path. */
  strategy: 'rolling' | 'recreate'
  /** Image apps on the built-in registry: deploy when the tag is pushed again. Git apps on a GitHub App connection: deploy when the branch is pushed. */
  push_deploy: boolean
  /** Git apps: a push deploys only when it touches one of these patterns; empty = every push. */
  watch_paths: string[]
  port: number
  /** The port was not given: the next deployment reads it from the image, 80 until then. */
  port_auto: boolean
  cpu_limit: number
  memory_limit_mb: number
  desired_state: 'running' | 'stopped'
  current_deployment_id: string
  /** What the container is doing right now, when the runtime is available. */
  runtime_state?: string
  /** How the newest deployment went, or that it is still going; not in the answer to a change. */
  last_deploy_status?: Deployment['status']
  last_deploy_error?: string
  last_deploy_cause?: Cause
  /** The health monitor's last view, for a running app (checked every 30 s). */
  health?: { status: 'unknown' | 'healthy' | 'unhealthy' | 'down'; reason: string; since: string; checked_at: string; probe: string; restarts: number }
  created_at: string
  updated_at: string
}

/** The steps of a running deployment, in order. A Git build is building, an image pull is pulling. */
export const deploymentPhases = ['pulling', 'building', 'stopping', 'starting', 'health_checking', 'switching', 'draining', 'rolling_back'] as const
export type DeploymentPhase = (typeof deploymentPhases)[number]

/** Why something failed, when the server knows it: the message is for people, the code picks a fix. */
export type Cause = { code: string; message: string }

export type Deployment = {
  id: string
  app_id: string
  status: 'queued' | 'running' | 'succeeded' | 'failed' | 'cancelled' | 'rolled_back'
  trigger: string
  /** For a Git app: the image built, empty until the build succeeds. */
  image: string
  /** For a Git app: the commit built, empty until it is fetched. */
  commit_sha: string
  /** For a Git app: that commit's message, '' until it is fetched (and for older deployments). */
  commit_message: string
  port: number
  container_name: string
  error: string
  cause?: Cause
  /** How many times it has started; above 1 when a panel restart interrupted it. */
  attempts: number
  /** A rollback: the deployment whose image it deploys again; '' otherwise. */
  rollback_of: string
  /** In an app's list: a rollback can return to this deployment. */
  can_roll_back?: boolean
  /** The step it is in, or ended in; '' before the first. */
  phase: DeploymentPhase | ''
  /** The timeline: each step entered and when, then the final status. A step lasts until the next entry. */
  phases: { phase: DeploymentPhase | Deployment['status']; at: string }[]
  started_at: string | null
  finished_at: string | null
  created_at: string
}

/** A path of a hostname sent to an app. The hostname is the route's own ("*.example.com"
 * for every other name under example.com); tls_mode is the same for all routes of a hostname. */
export type Route = {
  id: string
  hostname: string
  path: string
  app_id: string
  app_name: string
  project_id: string
  project_name: string
  strip_prefix: boolean
  tls_mode: 'auto' | 'http_only'
  url: string
}

export type DnsHint = {
  hostname: string
  resolves: boolean
  addresses: string[]
  server_addresses: string[]
  /** null when the server cannot tell (no public address of its own, e.g. behind NAT). */
  points_here: boolean | null
  /** The proxy all its addresses belong to; '' when none is recognised (and from an older panel, absent). */
  cdn?: 'cloudflare' | ''
}

export type ApiToken = {
  id: string
  name: string
  last_used_at: string | null
  created_at: string
  /** The secret; only in the response that creates the token. */
  token?: string
}

export type PanelSettings = { domain: string; acme_email: string; tls_mode?: 'auto' | 'http_only'; ip_access?: boolean }

export type PanelEvent = {
  id: string
  actor: string
  action: string
  target_type: string
  target_id: string
  target_name: string
  detail: string
  created_at: string
}

/** Settings of the Nixpacks, Buildpacks and Static builders; empty fields take the defaults. */
export type BuildOptions = {
  /** Nixpacks: replaces the detected build step. Static: builds the site; empty = served as it is. */
  build_command?: string
  /** Static: the folder served, relative to the build context; empty = its root. */
  output_dir?: string
  /** Static: unknown paths answer index.html. */
  spa?: boolean
  /** Buildpacks: the builder image. Static: the image the build command runs in. */
  image?: string
}

export type SourceInput =
  | { source_type: 'image'; image: string; registry_id: string }
  | {
      source_type: 'git'
      git_source_id: string
      git_repository: string
      git_branch: string
      builder: string
      build_context: string
      dockerfile_path: string
      build_options: BuildOptions
    }

export type AppInput = SourceInput & { environment?: Record<string, string>; environment_meta?: Record<string, EnvMeta>; environment_order?: string[]; name: string; start_command?: string; port: number; cpu_limit: number; memory_limit_mb: number }

export const isActive = (d: Deployment) => d.status === 'queued' || d.status === 'running'

export const projectsQuery = { queryKey: ['projects'] as const, queryFn: () => api<Project[]>('/projects') }

export const projectQuery = (id: string) => ({
  queryKey: ['projects', id] as const,
  queryFn: () => api<Project>(`/projects/${id}`),
})

export const appsQuery = (projectId: string) => ({
  queryKey: ['projects', projectId, 'apps'] as const,
  queryFn: () => api<App[]>(`/projects/${projectId}/apps`),
})

/** A ready-made app of the catalog: an image with the database and volumes it needs. */
export type Template = {
  id: string
  name: string
  description: string
  category: string
  website: string
  image: string
  port: number
  database?: { engine: string; version: string; name: string }
  volumes: { name: string; target: string }[]
  /** The other apps the template creates, each named after its own app with this name as a suffix. */
  services?: { name: string; image: string; port: number; volumes: { name: string; target: string }[] }[]
  /** Names of the variables the template sets. */
  variables: string[]
  /** The ones left empty until a database is connected to the app. */
  database_variables: string[]
}

export const templatesQuery = { queryKey: ['templates'] as const, queryFn: () => api<Template[]>('/templates'), staleTime: Infinity }

/** What a Compose file becomes: one app for each service, and what the conversion changed or left out. */
export type ComposeResult = {
  apps: { id?: string; name: string; image: string; /** 0 = the service declares none. */ port: number; variables: string[]; volumes: string[]; start_command: string }[]
  /** What differs from the file: a variable linked to another app, something to check, something not converted. app '' = the whole file. */
  notes: { app: string; kind: 'linked' | 'check' | 'skipped'; text: string }[]
}

export const appQuery = (id: string) => ({
  queryKey: ['apps', id] as const,
  queryFn: () => api<App>(`/apps/${id}`),
})

/** How many deployments a page of an app's list shows. */
export const deploymentsPerPage = 10

/** The key of every page of an app's deployments, to invalidate them all. */
export const deploymentsKey = (appId: string) => ['apps', appId, 'deployments'] as const

/** One page of an app's deployments, newest first; page 1 holds the latest. */
export const deploymentsQuery = (appId: string, page = 1) => ({
  queryKey: [...deploymentsKey(appId), page] as const,
  queryFn: () => apiPage<Deployment>(`/apps/${appId}/deployments?page=${page}&per_page=${deploymentsPerPage}`),
})

/** addDeployment puts a deployment just made on top of the first page. */
export const addDeployment = (d: Deployment) => (old: Page<Deployment> | undefined): Page<Deployment> => ({
  items: [d, ...(old?.items ?? [])].slice(0, deploymentsPerPage),
  total: (old?.total ?? 0) + 1,
})

/** A queued or running deployment, with what is needed to name it and link to its app. */
export type ActiveDeployment = Deployment & { app_name: string; project_id: string }

export const activeDeploymentsQuery = {
  queryKey: ['deployments', 'active'] as const,
  queryFn: () => api<ActiveDeployment[]>('/deployments/active'),
}

/** A wildcard hostname ("*.example.com") names many sites: there is no single page to open. */
export const isWildcard = (hostnameOrUrl: string) => hostnameOrUrl.includes('*')

/** The address of a hostname, or undefined for a wildcard (rendered as plain text). */
export const hostHref = (hostname: string, httpOnly: boolean) =>
  isWildcard(hostname) ? undefined : (httpOnly ? 'http://' : 'https://') + hostname

/** Every route of the panel, by hostname then path: the whole of what the proxy sends to apps. */
export const routesQuery = {
  queryKey: ['routes'] as const,
  queryFn: () => api<Route[]>('/routes'),
}

/** Routes grouped by the hostname they answer on, in the order they came. */
export function routesByHost(routes: Route[]): { hostname: string; routes: Route[] }[] {
  const hosts = new Map<string, Route[]>()
  for (const r of routes) hosts.set(r.hostname, [...(hosts.get(r.hostname) ?? []), r])
  return [...hosts].map(([hostname, list]) => ({ hostname, routes: list }))
}

/** Where an app is reachable: its routes, with their URLs. */
export const appRoutesQuery = (appId: string) => ({
  queryKey: ['apps', appId, 'routes'] as const,
  queryFn: () => api<Route[]>(`/apps/${appId}/routes`),
})

/** Where a routed hostname points, compared with this server's addresses. */
export const dnsQuery = (hostname: string) => ({
  queryKey: ['dns', hostname] as const,
  queryFn: () => api<DnsHint>(`/hosts/${encodeURIComponent(hostname)}/dns`),
  staleTime: 30_000,
})

export const eventsQuery = (limit: number) => ({
  queryKey: ['events', limit] as const,
  queryFn: () => api<PanelEvent[]>(`/events?limit=${limit}`),
})

export const panelSettingsQuery = {
  queryKey: ['settings', 'panel'] as const,
  queryFn: () => api<PanelSettings>('/settings/panel'),
}

export const panelDnsQuery = (domain: string) => ({
  queryKey: ['settings', 'panel', 'dns', domain] as const,
  queryFn: () => api<DnsHint>('/settings/panel/dns'),
})

/** A connection to a Git host, for private repositories. */
export type GitSource = {
  id: string
  type: 'github_app' | 'gitlab' | 'deploy_key'
  name: string
  /** Empty for a deploy key: it works with any host. */
  base_url: string
  /** GitHub: the app's page. */
  app_url?: string
  /** GitHub: where accounts and repositories are chosen for the app. */
  install_url?: string
  /** Deploy key: the line to add to a repository. */
  public_key?: string
  /** GitHub: the app's own webhook reports pushes, so its apps deploy on push without a webhook per repository. */
  push_events: boolean
  /** GitLab: the panel makes a push webhook in the repositories its apps use. */
  webhooks: boolean
  webhook_repos: { repository: string; installed: boolean; last_delivery_at: string | null; error?: string }[]
  created_at: string
}

export type GitRepo = { full_name: string; clone_url: string; default_branch: string; private: boolean }

/** What the browser posts to GitHub to create the app. */
export type GitHubManifest = { action_url: string; manifest: string; state: string }

/** A private image registry; the password never comes back from the API. */
export type Registry = { id: string; name: string; server: string; username: string; created_at: string }

export const registriesQuery = { queryKey: ['registries'] as const, queryFn: () => api<Registry[]>('/registries') }

/** An S3-compatible bucket the panel stores data in; the secret key is never returned. */
export type S3Connection = {
  id: string
  name: string
  endpoint: string
  region: string
  bucket: string
  prefix: string
  access_key: string
  use_ssl: boolean
  path_style: boolean
  created_at: string
}

export const s3ConnectionsQuery = { queryKey: ['s3-connections'] as const, queryFn: () => api<S3Connection[]>('/s3-connections') }

/** The built-in registry's settings; off by default. */
export type RegistrySettings = {
  enabled: boolean
  domain: string
  build_cache: boolean
  /** 'http_only' for a CDN that terminates TLS (Cloudflare "Flexible"). */
  tls_mode?: 'auto' | 'http_only'
  /** domain[:port] as docker sees it (a port when the proxy is not on 80/443). */
  address?: string
  /** '' = a Docker volume on this server. */
  s3_connection_id: string
  state?: string
  system_user?: string
}

export type RegistryToken = { id: string; name: string; scope: 'push' | 'pull'; token?: string; last_used_at: string | null; created_at: string }
/** A pushed tag: digest of its manifest, stored size (compressed), platforms it runs on. */
export type RepositoryTag = { name: string; digest?: string; size: number; platforms: string[] }
/** size: all its tags as stored, shared layers counted once. */
export type Repository = { name: string; size: number; tags: RepositoryTag[] }

export const registrySettingsQuery = { queryKey: ['registry', 'settings'] as const, queryFn: () => api<RegistrySettings>('/registry/settings') }
export const registryTokensQuery = { queryKey: ['registry', 'tokens'] as const, queryFn: () => api<RegistryToken[]>('/registry/tokens') }
export const repositoriesQuery = { queryKey: ['registry', 'repositories'] as const, queryFn: () => api<Repository[]>('/registry/repositories') }

export const gitSourcesQuery = { queryKey: ['git-sources'] as const, queryFn: () => api<GitSource[]>('/git-sources') }

export const gitReposQuery = (sourceId: string) => ({
  queryKey: ['git-sources', sourceId, 'repos'] as const,
  queryFn: () => api<GitRepo[]>(`/git-sources/${sourceId}/repos`),
  staleTime: 60_000,
  retry: false,
})

export const gitBranchesQuery = (sourceId: string, repo: string) => ({
  queryKey: ['git-sources', sourceId, 'branches', repo] as const,
  queryFn: () => api<string[]>(`/git-sources/${sourceId}/branches?repo=${encodeURIComponent(repo)}`),
  staleTime: 60_000,
  retry: false,
})

export const tokensQuery = { queryKey: ['tokens'] as const, queryFn: () => api<ApiToken[]>('/tokens') }

/** Where AI agents connect, and whether they can sign in with OAuth there. */
export type McpInfo = { url: string; oauth: boolean; name: string }
export const mcpInfoQuery = { queryKey: ['mcp-info'] as const, queryFn: () => api<McpInfo>('/mcp'), staleTime: 60_000 }

/** An application the user connected with OAuth. */
export type OAuthGrant = {
  id: string
  client_id: string
  client_name: string
  scope: 'read' | 'write'
  last_used_at: string | null
  created_at: string
  expires_at: string
}
export const oauthGrantsQuery = { queryKey: ['oauth-grants'] as const, queryFn: () => api<OAuthGrant[]>('/oauth/grants') }

export const onboardingQuery = {
  queryKey: ['onboarding'] as const,
  queryFn: () => api<{ completed: boolean; checklist: boolean }>('/onboarding'),
  staleTime: Infinity,
}

export type UpdateResult = { from: string; to: string; ok: boolean; error?: string; finished_at: string }

export type Updates = {
  supported: boolean
  reason?: string
  version: string
  image?: string
  mode?: 'semver' | 'digest'
  available: boolean
  latest?: string
  latest_image?: string
  checked_at?: string
  error?: string
  status: 'idle' | 'checking' | 'pulling' | 'applying'
  last_result?: UpdateResult
  auto: boolean
}

export const updatesQuery = {
  queryKey: ['updates'] as const,
  queryFn: () => api<Updates>('/updates'),
  refetchInterval: 5 * 60_000,
}

export type BuildLimits = { cpus: number; memory_mb: number; concurrent: number }
export type BuildSettings = BuildLimits & { defaults: BuildLimits; host_cpus: number }

export const buildSettingsQuery = {
  queryKey: ['settings', 'builds'] as const,
  queryFn: () => api<BuildSettings>('/settings/builds'),
}

/** The built-in S3 storage (RustFS): its settings and the container's state. */
export type ObjectStore = {
  enabled: boolean
  domain: string
  tls_mode: 'auto' | 'http_only'
  state: string
  endpoint: string
  connection_id: string
}
// Settings-table changes (turning it on, the connection id) refetch it over the change stream.
export const objectStoreQuery = { queryKey: ['settings', 'object-store'] as const, queryFn: () => api<ObjectStore>('/object-store') }

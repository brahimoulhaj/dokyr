import type { QueryClient } from '@tanstack/react-query'
import { createRootRouteWithContext, createRoute, createRouter, lazyRouteComponent, Outlet, redirect } from '@tanstack/react-router'
import { Shell } from './components/shell'
import { meQuery, metaQuery, onboardingQuery } from './lib/api'
import { ErrorPage, NotFoundPage, PageError } from './routes/errors'
import { appSearch } from './lib/app-sections'
import { holdCliRequest, parseCliRequest, takeCliRequest } from './lib/cli-request'
import { load } from './lib/load'
import { holdOAuthRequest, parseOAuthRequest, takeOAuthRequest } from './lib/oauth-request'
import { agentTabs, builtinTabs, databaseTabs, domainViews, mailTabs, projectTabs, settingsTabs, storageTabs, type AgentTab, type BuiltinTab, type DatabaseTab, type DomainView, type MailTab, type ProjectTab, type SettingsTab, type StorageTab } from './lib/tabs'

type Ctx = { queryClient: QueryClient }

/** A page, downloaded when it is first opened or pointed at. */
const page: typeof lazyRouteComponent = (part, name) => lazyRouteComponent(() => load(part), name)

// Routing rules: no owner yet -> /setup; signed out -> /login; otherwise the app.
const rootRoute = createRootRouteWithContext<Ctx>()({
  component: Outlet,
  errorComponent: ErrorPage,
})

const setupRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/setup',
  validateSearch: (s: Record<string, unknown>) => ({ token: typeof s.token === 'string' ? s.token : '' }),
  beforeLoad: async ({ context }) => {
    const meta = await context.queryClient.ensureQueryData(metaQuery)
    if (!meta.setup_required) throw redirect({ to: '/login' })
  },
  component: page(() => import('./routes/setup'), 'SetupPage'),
})

const loginRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/login',
  validateSearch: (s: Record<string, unknown>): { auth_error?: string } => typeof s.auth_error === 'string' ? { auth_error: s.auth_error } : {},
  beforeLoad: async ({ context }) => {
    const meta = await context.queryClient.ensureQueryData(metaQuery)
    if (meta.setup_required) throw redirect({ to: '/setup', search: { token: '' } })
    if (await context.queryClient.ensureQueryData(meQuery)) throw redirect({ to: '/' })
  },
  component: page(() => import('./routes/login'), 'LoginPage'),
})

// Where an invite link lands. Open to everyone: the token is the proof.
const inviteRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/invite',
  validateSearch: (s: Record<string, unknown>) => ({ token: typeof s.token === 'string' ? s.token : '' }),
  beforeLoad: async ({ context }) => {
    const meta = await context.queryClient.ensureQueryData(metaQuery)
    if (meta.setup_required) throw redirect({ to: '/setup', search: { token: '' } })
  },
  component: page(() => import('./routes/invite'), 'InvitePage'),
})

async function requireUser(queryClient: QueryClient) {
  const meta = await queryClient.ensureQueryData(metaQuery)
  if (meta.setup_required) throw redirect({ to: '/setup', search: { token: '' } })
  if (!(await queryClient.ensureQueryData(meQuery))) throw redirect({ to: '/login' })
}

/** Keeps the pages of owners and admins from the other roles; the server refuses them as well. */
async function requireAdmin(queryClient: QueryClient) {
  const role = (await queryClient.ensureQueryData(meQuery))?.role
  if (role !== 'owner' && role !== 'admin') throw redirect({ to: '/' })
}

// Where `dokyr login` sends the browser, outside the shell. Signed out, the request waits
// while the user signs in and the app route brings them back.
const cliAuthorizeRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/cli/authorize',
  validateSearch: parseCliRequest,
  beforeLoad: async ({ context, search }) => {
    const meta = await context.queryClient.ensureQueryData(metaQuery)
    if (meta.setup_required) throw redirect({ to: '/setup', search: { token: '' } })
    if (!(await context.queryClient.ensureQueryData(meQuery))) {
      holdCliRequest(search)
      throw redirect({ to: '/login' })
    }
  },
  component: page(() => import('./routes/cli-authorize'), 'CliAuthorizePage'),
})

// Where an AI application (MCP client) sends the browser to be approved, outside the
// shell. Signed out, the request waits like a CLI sign-in does.
const oauthAuthorizeRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/oauth/authorize',
  validateSearch: parseOAuthRequest,
  beforeLoad: async ({ context, search }) => {
    const meta = await context.queryClient.ensureQueryData(metaQuery)
    if (meta.setup_required) throw redirect({ to: '/setup', search: { token: '' } })
    if (!(await context.queryClient.ensureQueryData(meQuery))) {
      holdOAuthRequest(search)
      throw redirect({ to: '/login' })
    }
  },
  component: page(() => import('./routes/oauth-authorize'), 'OAuthAuthorizePage'),
})

// The first run, outside the shell: 0 is the panel's domain, 1 the first app. Longer guides
// of older versions had more steps; their addresses open the last one.
const onboardingRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/onboarding',
  validateSearch: (s: Record<string, unknown>): { step: number } => {
    const n = Number(s.step)
    return { step: n >= 1 ? 1 : 0 }
  },
  beforeLoad: ({ context }) => requireUser(context.queryClient),
  component: page(() => import('./routes/onboarding'), 'OnboardingPage'),
})

const appRoute = createRoute({
  getParentRoute: () => rootRoute,
  id: 'app',
  beforeLoad: async ({ context }) => {
    await requireUser(context.queryClient)
    const cli = takeCliRequest() // a CLI sign-in that waited for this one
    if (cli) throw redirect({ to: '/cli/authorize', search: cli })
    const oauth = takeOAuthRequest() // an AI application's connection that waited too
    if (oauth) throw redirect({ to: '/oauth/authorize', search: oauth })
    const onboarding = await context.queryClient.ensureQueryData(onboardingQuery)
    if (!onboarding.completed) throw redirect({ to: '/onboarding', search: { step: 0 } })
  },
  component: Shell,
})

const overviewRoute = createRoute({ getParentRoute: () => appRoute, path: '/', component: page(() => import('./routes/overview'), 'OverviewPage') })

const projectsRoute = createRoute({ getParentRoute: () => appRoute, path: '/projects', component: page(() => import('./routes/projects'), 'ProjectsPage') })
const projectRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/projects/$projectId',
  validateSearch: (s: Record<string, unknown>): { tab?: ProjectTab } => (projectTabs.includes(s.tab as ProjectTab) ? { tab: s.tab as ProjectTab } : {}),
  component: page(() => import('./routes/project'), 'ProjectPage'),
})
const newAppRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/projects/$projectId/new',
  beforeLoad: async ({ context, params }) => {
    if ((await context.queryClient.ensureQueryData(meQuery))?.role === 'viewer') throw redirect({ to: '/projects/$projectId', params })
  },
  component: page(() => import('./routes/new-app'), 'NewAppPage'),
})
const appPageRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/projects/$projectId/apps/$appId',
  validateSearch: appSearch,
  component: page(() => import('./routes/app'), 'AppPage'),
})
const activityRoute = createRoute({ getParentRoute: () => appRoute, path: '/activity', component: page(() => import('./routes/activity'), 'ActivityPage') })
const databasesRoute = createRoute({ getParentRoute: () => appRoute, path: '/databases', component: page(() => import('./routes/databases'), 'DatabasesPage') })
const databaseRoute = createRoute({
  getParentRoute: () => appRoute, path: '/databases/$databaseId', component: page(() => import('./routes/database'), 'DatabasePage'),
  validateSearch: (s: Record<string, unknown>): { tab?: DatabaseTab } => (databaseTabs.includes(s.tab as DatabaseTab) ? { tab: s.tab as DatabaseTab } : {}),
})
const agentsRoute = createRoute({ getParentRoute: () => appRoute, path: '/agents', component: page(() => import('./routes/agents'), 'AgentsPage') })
const agentRoute = createRoute({
  getParentRoute: () => appRoute, path: '/agents/$agentId', component: page(() => import('./routes/agent'), 'AgentPage'),
  validateSearch: (s: Record<string, unknown>): { tab?: AgentTab } => (agentTabs.includes(s.tab as AgentTab) ? { tab: s.tab as AgentTab } : {}),
})
const registryRoute = createRoute({ getParentRoute: () => appRoute, path: '/registry', component: page(() => import('./routes/registries'), 'RegistryPage') })
const mailRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/mail',
  validateSearch: (s: Record<string, unknown>): { tab?: MailTab; domain?: string; view?: DomainView } => ({
    ...(mailTabs.includes(s.tab as MailTab) ? { tab: s.tab as MailTab } : {}),
    ...(typeof s.domain === 'string' ? { domain: s.domain } : {}),
    ...(domainViews.includes(s.view as DomainView) ? { view: s.view as DomainView } : {}),
  }),
  component: page(() => import('./routes/mail'), 'MailPage'),
})
const routingRoute = createRoute({
  getParentRoute: () => appRoute, path: '/routing',
  beforeLoad: () => { throw redirect({ to: '/domains' }) },
})
const domainsRoute = createRoute({ getParentRoute: () => appRoute, path: '/domains', component: page(() => import('./routes/routing'), 'DomainsPage') })
const domainRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/domains/$hostname',
  component: page(() => import('./routes/routing'), 'RoutingPage'),
  validateSearch: (s: Record<string, unknown>): { tab?: 'dns' | 'redirects' } =>
    s.tab === 'dns' || s.tab === 'redirects' ? { tab: s.tab } : {},
})
const storageRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/storage',
  validateSearch: (s: Record<string, unknown>): { tab?: StorageTab } => (storageTabs.includes(s.tab as StorageTab) ? { tab: s.tab as StorageTab } : {}),
  component: page(() => import('./routes/storage'), 'StoragePage'),
})
const builtinRegistryRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/registry/builtin',
  validateSearch: (s: Record<string, unknown>): { tab?: BuiltinTab } => (builtinTabs.includes(s.tab as BuiltinTab) ? { tab: s.tab as BuiltinTab } : {}),
  component: page(() => import('./routes/registry-builtin'), 'BuiltinRegistryPage'),
})
// Once sections of Settings. Old links (a GitHub App's setup URL, an alert email) still say
// /settings?tab=git and the like; the settings route sends them here.
const movedTabs = { git: '/git', backup: '/backups', tokens: '/tokens' } as const
const gitRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/git',
  // GitHub sends the browser back here; a failed connection arrives with its reason.
  validateSearch: (s: Record<string, unknown>): { git_error?: string } => (typeof s.git_error === 'string' ? { git_error: s.git_error } : {}),
  component: page(() => import('./routes/system-pages'), 'GitPage'),
})
const backupsRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/backups',
  // Maintainers see the databases and volumes they work with; the panel's own backup is the admins'.
  component: page(() => import('./routes/backups'), 'BackupsPage'),
})
const cronRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/cron',
  // Commands on the host are for owners and admins; the server refuses the others as well.
  beforeLoad: async ({ context }) => {
    await requireAdmin(context.queryClient)
  },
  component: page(() => import('./routes/cron-jobs'), 'CronJobsPage'),
})
const migrationsRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/migrations',
  // Imported services publish ports and use existing volumes, which maintainers may not set.
  beforeLoad: async ({ context }) => {
    await requireAdmin(context.queryClient)
  },
  component: page(() => import('./routes/migrations'), 'MigrationsPage'),
})
const tokensRoute = createRoute({ getParentRoute: () => appRoute, path: '/tokens', component: page(() => import('./routes/system-pages'), 'TokensPage') })
const settingsRoute = createRoute({
  getParentRoute: () => appRoute,
  path: '/settings',
  validateSearch: (s: Record<string, unknown>): { tab?: SettingsTab | keyof typeof movedTabs; git_error?: string; auth_error?: string } => ({
    ...(settingsTabs.includes(s.tab as SettingsTab) || (s.tab as string) in movedTabs ? { tab: s.tab as SettingsTab } : {}),
    ...(typeof s.git_error === 'string' ? { git_error: s.git_error } : {}),
    ...(typeof s.auth_error === 'string' ? { auth_error: s.auth_error } : {}),
  }),
  beforeLoad: ({ search }) => {
    if (search.git_error && !search.tab) throw redirect({ to: '/git', search: { git_error: search.git_error } })
    if (search.tab && search.tab in movedTabs) {
      const to = movedTabs[search.tab as keyof typeof movedTabs]
      throw to === '/git' ? redirect({ to, search: search.git_error ? { git_error: search.git_error } : {} }) : redirect({ to })
    }
  },
  component: page(() => import('./routes/settings'), 'SettingsPage'),
})

const routeTree = rootRoute.addChildren([
  setupRoute,
  loginRoute,
  inviteRoute,
  cliAuthorizeRoute,
  oauthAuthorizeRoute,
  onboardingRoute,
  appRoute.addChildren([overviewRoute, projectsRoute, projectRoute, newAppRoute, appPageRoute, activityRoute, registryRoute, storageRoute, mailRoute, routingRoute, domainsRoute, domainRoute,
    builtinRegistryRoute, settingsRoute, gitRoute, backupsRoute, cronRoute, migrationsRoute, tokensRoute, databasesRoute, databaseRoute, agentsRoute, agentRoute]),
])

export function makeRouter(queryClient: QueryClient) {
  return createRouter({
    routeTree,
    context: { queryClient },
    // Pointing at a link downloads its page, so that the click opens it at once.
    defaultPreload: 'intent',
    defaultNotFoundComponent: NotFoundPage,
    defaultErrorComponent: PageError,
  })
}

declare module '@tanstack/react-router' {
  interface Register {
    router: ReturnType<typeof makeRouter>
  }
}

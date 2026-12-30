// All texts of the web app, by language and then by screen. Each file here exports en, fr, ar
// and es; en is the source, and the others are typed against it so a missing text fails the
// typecheck. The browser downloads only the language in use: lang/ takes one export of every
// file, and the ?fr on its imports makes Vite build each language from its own copy.

type Code = 'en' | 'fr' | 'ar' | 'es'

type Files = {
  common: typeof import('./common')
  shell: typeof import('./shell')
  auth: typeof import('./auth')
  security: typeof import('./security')
  theme: typeof import('./theme')
  app: typeof import('./app')
  logviewer: typeof import('./logviewer')
  dns: typeof import('./dns')
  project: typeof import('./project')
  projects: typeof import('./projects')
  overview: typeof import('./overview')
  activity: typeof import('./activity')
  source: typeof import('./source')
  format: typeof import('./format')
  settings: typeof import('./settings')
  settingsGit: typeof import('./settingsGit')
  settingsTokens: typeof import('./settingsTokens')
  settingsUpdates: typeof import('./settingsUpdates')
  settingsBuilds: typeof import('./settingsBuilds')
  volumeBackups: typeof import('./volumeBackups')
  backups: typeof import('./backups')
  settingsBackup: typeof import('./settingsBackup')
  storage: typeof import('./storage')
  settingsStorage: typeof import('./settingsStorage')
  settingsNotifications: typeof import('./settingsNotifications')
  registries: typeof import('./registries')
  builtinRegistry: typeof import('./builtinRegistry')
  deployHook: typeof import('./deployHook')
  healthCheck: typeof import('./healthCheck')
  onboarding: typeof import('./onboarding')
  setupList: typeof import('./setupList')
  terminal: typeof import('./terminal')
  metrics: typeof import('./metrics')
  servers: typeof import('./servers')
  dockerMetrics: typeof import('./dockerMetrics')
  databases: typeof import('./databases')
  lists: typeof import('./lists')
  command: typeof import('./command')
  routing: typeof import('./routing')
  templates: typeof import('./templates')
  compose: typeof import('./compose')
  newApp: typeof import('./newApp')
  connectDb: typeof import('./connectDb')
  users: typeof import('./users')
  cronJobs: typeof import('./cronJobs')
  cli: typeof import('./cli')
  mcp: typeof import('./mcp')
  orgs: typeof import('./orgs')
  mail: typeof import('./mail')
  migrations: typeof import('./migrations')
}

export type Messages = { [Screen in keyof Files]: Files[Screen]['en'] }

const languages: { [L in Code]: () => Promise<{ default: Record<string, unknown> }> } = {
  en: () => import('./lang/en'),
  fr: () => import('./lang/fr'),
  ar: () => import('./lang/ar'),
  es: () => import('./lang/es'),
}

/** Downloads the texts of one language. */
export async function loadMessages(code: Code): Promise<Messages> {
  const files = (await languages[code]()).default
  return Object.fromEntries(Object.entries(files).map(([path, texts]) => [path.slice('../'.length, -'.ts'.length), texts])) as Messages
}

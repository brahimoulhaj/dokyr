// The tabs of an app's page and the sections of its Settings tab.

export const appTabs = ['overview', 'deployments', 'environment', 'routing', 'logs', 'metrics', 'terminal', 'settings'] as const
export type AppTab = (typeof appTabs)[number]

export const settingsSections = ['general', 'deploy', 'resources', 'advanced', 'danger'] as const
export type SettingsSection = (typeof settingsSections)[number]

/** Where the settings of older addresses are now, so that saved links keep working. */
const moved: Record<string, SettingsSection> = {
  source: 'general', health: 'deploy', webhook: 'deploy', volumes: 'resources', vpc: 'advanced', processes: 'advanced',
}

/** What the address of an app's page asks for; anything unknown is left out. */
export function appSearch(s: Record<string, unknown>): { tab?: AppTab; section?: SettingsSection } {
  const tab = appTabs.find((t) => t === s.tab)
  if (tab === 'settings' && s.section === 'environment') return { tab: 'environment' }
  const section = settingsSections.find((name) => name === s.section) ?? (typeof s.section === 'string' ? moved[s.section] : undefined)
  return { ...(tab ? { tab } : {}), ...(section ? { section } : {}) }
}

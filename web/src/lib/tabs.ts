// The tabs of the pages, as their addresses name them. They are apart from the pages so that
// the router can read an address without loading the page. An app's are in app-sections.ts.

export const projectTabs = ['apps', 'databases', 'routing', 'environment', 'settings'] as const
export type ProjectTab = (typeof projectTabs)[number]

export const databaseTabs = ['overview', 'access', 'connection', 'backups', 'logs', 'metrics', 'settings'] as const
export type DatabaseTab = (typeof databaseTabs)[number]

export const agentTabs = ['overview', 'usage', 'config', 'logs', 'metrics', 'terminal', 'settings'] as const
export type AgentTab = (typeof agentTabs)[number]

export const mailTabs = ['domains', 'queue', 'server'] as const
export type MailTab = (typeof mailTabs)[number]
export const domainViews = ['mailboxes', 'forwards', 'dns', 'settings'] as const
export type DomainView = (typeof domainViews)[number]

export const storageTabs = ['overview', 'buckets', 'keys'] as const
export type StorageTab = (typeof storageTabs)[number]

export const builtinTabs = ['images', 'settings'] as const
export type BuiltinTab = (typeof builtinTabs)[number]

// Git connections, the panel backup and API tokens are pages of the main menu, not sections here.
export const settingsTabs = ['general', 'security', 'users', 'teams', 'servers', 'builds', 'storage', 'notifications'] as const
export type SettingsTab = (typeof settingsTabs)[number]

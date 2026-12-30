import { McpConnect } from '../components/mcp-connect'
import { HelpTip, PageHeader } from '../components/ui'
import { useT } from '../lib/i18n'
import { GitConnections } from './settings-git'
import { ApiTokens, TokensHelp } from './settings-tokens'

// Pages of the main menu that were sections of Settings: each is its section under a page title.

export function GitPage() {
  const t = useT()
  return (
    <div className="space-y-6">
      <PageHeader tab={t.settingsGit.title} title={<>{t.settingsGit.title}<HelpTip label={t.settingsGit.title}>{t.settingsGit.intro}</HelpTip></>} />
      <GitConnections bare />
    </div>
  )
}

export function TokensPage() {
  const t = useT()
  return (
    <div className="space-y-6">
      <PageHeader tab={t.settingsTokens.title} title={<>{t.settingsTokens.title}<TokensHelp /></>} />
      <ApiTokens bare />
      <McpConnect />
    </div>
  )
}

import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import type { ReactNode } from 'react'
import { gitSourcesQuery, registriesQuery, type App, type Cause } from '../lib/api'
import { useT } from '../lib/i18n'
import type { SettingsSection } from '../lib/app-sections'
import { useCan } from '../lib/roles'

/** Why something failed: in plain words when the server knows the cause, with the raw text
 *  under Details; else the raw text, as it came. */
export function Failure({ error, cause }: { error: string; cause?: Cause }) {
  const t = useT()
  if (!cause) return <p className="[overflow-wrap:anywhere]"><bdi>{error}</bdi></p>
  return (
    <div className="space-y-1.5">
      <p className="[overflow-wrap:anywhere]"><bdi>{cause.message}</bdi></p>
      <details className="text-xs text-muted">
        <summary className="w-fit cursor-pointer hover:text-fg">{t.app.failureDetails}</summary>
        <p dir="ltr" className="mt-1.5 font-mono whitespace-pre-wrap select-text [overflow-wrap:anywhere] rtl:text-end">{error}</p>
      </details>
    </div>
  )
}

const button = 'inline-flex h-9 items-center justify-center border border-line px-4 text-sm text-muted transition-colors hover:border-line-strong hover:text-fg'

/** The way to the place where a known cause is fixed; nothing when no page of the panel can. */
export function FailureFix({ app, cause }: { app: App; cause?: Cause }) {
  const t = useT()
  const can = useCan()
  const code = can.write ? cause?.code : undefined
  // A connection that exists is chosen in the app's settings; the first one is made on its own page.
  const git = useQuery({ ...gitSourcesQuery, enabled: code === 'git_private' })
  const registries = useQuery({ ...registriesQuery, enabled: code === 'image_access' || code === 'image_limit' })
  const section = (name: SettingsSection, label: ReactNode, hash?: string) => (
    <Link to="/projects/$projectId/apps/$appId" params={{ projectId: app.project_id, appId: app.id }} search={{ tab: 'settings', section: name }} hash={hash} className={button}>{label}</Link>
  )
  const f = t.app.fix
  switch (code) {
    case 'git_private':
      if (git.isPending) return null
      return git.data?.length === 0 ? <Link to="/git" className={button}>{f.connectGit}</Link> : section('general', f.chooseGit)
    case 'git_access':
      return <Link to="/git" className={button}>{f.openGit}</Link>
    case 'image_access':
    case 'image_limit':
      if (registries.isPending) return null
      return registries.data?.length === 0 ? <Link to="/registry" className={button}>{f.addRegistry}</Link> : section('general', f.chooseRegistry)
    case 'git_branch':
    case 'git_host':
    case 'build_path':
    case 'image_missing':
    case 'platform':
      return section('general', f.source)
    case 'port':
      return section('general', f.port)
    case 'health':
      return section('deploy', f.health, 'health')
    case 'memory':
      return section('resources', f.memory)
    case 'database_reach':
    case 'database_access':
    case 'database_missing':
      return <Link to="/projects/$projectId/apps/$appId" params={{ projectId: app.project_id, appId: app.id }} search={{ tab: 'environment' }} className={button}>{f.database}</Link>
    case 'database_stopped':
      return <Link to="/databases" className={button}>{f.databases}</Link>
    case 'app_reach':
      return section('advanced', f.network, 'network')
    case 'variable':
      return <Link to="/projects/$projectId" params={{ projectId: app.project_id }} search={{ tab: 'environment' }} className={button}>{f.variables}</Link>
    default:
      return null
  }
}

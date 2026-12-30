import { useQuery } from '@tanstack/react-query'
import { Link, useLocation, useNavigate, useSearch } from '@tanstack/react-router'
import { useState, type ReactNode } from 'react'
// Per-icon imports keep the bundle to the icons used.
import { ClockCounterClockwise } from '@phosphor-icons/react/dist/csr/ClockCounterClockwise'
import { ArrowsLeftRight } from '@phosphor-icons/react/dist/csr/ArrowsLeftRight'
import { Timer } from '@phosphor-icons/react/dist/csr/Timer'
import { Database } from '@phosphor-icons/react/dist/csr/Database'
import { Robot } from '@phosphor-icons/react/dist/csr/Robot'
import { FolderSimple } from '@phosphor-icons/react/dist/csr/FolderSimple'
import { Globe } from '@phosphor-icons/react/dist/csr/Globe'
import { GearSix } from '@phosphor-icons/react/dist/csr/GearSix'
import { GitBranch } from '@phosphor-icons/react/dist/csr/GitBranch'
import { Key } from '@phosphor-icons/react/dist/csr/Key'
import { Vault } from '@phosphor-icons/react/dist/csr/Vault'
import { HardDrives } from '@phosphor-icons/react/dist/csr/HardDrives'
import { EnvelopeSimple } from '@phosphor-icons/react/dist/csr/EnvelopeSimple'
import { Package } from '@phosphor-icons/react/dist/csr/Package'
import { Plus } from '@phosphor-icons/react/dist/csr/Plus'
import { Star } from '@phosphor-icons/react/dist/csr/Star'
import { SquaresFour } from '@phosphor-icons/react/dist/csr/SquaresFour'
import type { Icon } from '@phosphor-icons/react'
import { gitSourcesQuery, objectStoreQuery, projectsQuery, registriesQuery, registrySettingsQuery, type Project } from '../lib/api'
import { useCan } from '../lib/roles'
import { databasesQuery } from '../lib/databases'
import { agentsQuery, agentShownStatus } from '../lib/agents'
import { useT } from '../lib/i18n'
import { NewProject } from './new-project'
import { useSettingsTabLabels, useSettingsTabs } from '../lib/settings-tabs'
import { Sheet } from './sheet'
import { cx } from './ui'

const PROJECTS_SHOWN = 5

/** The sidebar: top-level pages, then Workloads, Infrastructure and System groups. Projects
 * are listed under their item with a status dot; Settings opens its sections while it is the
 * page. A phone opens the same menu from a button in the navbar. */
export function Sidebar() {
  const t = useT()
  const ts = t.shell
  const { pathname } = useLocation()
  const search = useSearch({ strict: false }) as { tab?: string }
  const projects = useQuery(projectsQuery)
  const databases = useQuery(databasesQuery)
  const can = useCan()
  // A member limited to some projects is refused what the whole team shares.
  const agents = useQuery({ ...agentsQuery, enabled: !can.limited })
  const store = useQuery({ ...objectStoreQuery, enabled: !can.limited, retry: false })
  const registries = useQuery(registriesQuery)
  const builtin = useQuery({ ...registrySettingsQuery, enabled: !can.limited, retry: false })
  const gitSources = useQuery({ ...gitSourcesQuery, retry: false })
  const settingsLabels = useSettingsTabLabels()
  const settingsTabs = useSettingsTabs()
  const navigate = useNavigate()
  const [creatingProject, setCreatingProject] = useState(false)

  // All favorites, by name so they keep their place, then the latest others while there is room.
  const favorites = (projects.data ?? []).filter((p) => p.favorite).sort((a, b) => a.name.localeCompare(b.name, undefined, { sensitivity: 'base' }))
  const recent = (projects.data ?? []).filter((p) => !p.favorite).sort((a, b) => b.updated_at.localeCompare(a.updated_at))
  const listed = [...favorites, ...recent.slice(0, Math.max(0, PROJECTS_SHOWN - favorites.length))]
  const failingDatabases = databases.data?.filter((d) => d.error).length ?? 0
  const failingAgents = agents.data?.filter((a) => ['failed', 'unavailable', 'missing', 'exited'].includes(agentShownStatus(a))).length ?? 0
  const runningAgents = agents.data?.filter((a) => agentShownStatus(a) === 'running').length ?? 0
  const registryCount = (registries.data?.length ?? 0) + (builtin.data?.enabled ? 1 : 0)
  const onSettings = pathname.startsWith('/settings')
  const settingsTab = settingsTabs.includes(search.tab as never) ? search.tab : 'general'

  return (
    <>
    <nav aria-label={ts.navigation} className="flex flex-col gap-0.5 p-2">
      <NavItem to="/" exact icon={SquaresFour} label={ts.overview} />
      <NavItem to="/activity" icon={ClockCounterClockwise} label={ts.activity} />

      <Group label={ts.groupWorkloads}>
        <div className="group relative">
          <NavItem to="/projects" exact icon={FolderSimple} label={ts.projects}
            trailing={<span className={cx(can.share && 'group-focus-within:opacity-0 group-hover:opacity-0')}><Count n={projects.data?.length} /></span>} />
          {can.share && <AddButton label={t.projects.newProject} onClick={() => setCreatingProject(true)} className="end-1.5" />}
        </div>
        {listed.length > 0 && (
          <ul className="ms-5 border-s border-line ps-1.5">
            {listed.map((p) => <ProjectItem key={p.id} project={p} onNewApp={can.write ? () => navigate({ to: '/projects/$projectId/new', params: { projectId: p.id } }) : undefined} />)}
            {(projects.data?.length ?? 0) > listed.length && (
              <li>
                <Link to="/projects" className="block px-2 py-2 text-xs md:py-1 text-muted hover:text-fg">{ts.allProjects(projects.data!.length)}</Link>
              </li>
            )}
          </ul>
        )}
        <NavItem
          to="/databases"
          icon={Database}
          label={ts.databases}
          trailing={<span className="flex items-center gap-1.5">
            {failingDatabases > 0 && <Dot tone="danger" title={ts.databasesFailing(failingDatabases)} />}
            <Count n={databases.data?.length} />
          </span>}
        />
        {!can.limited && <NavItem
          to="/agents"
          icon={Robot}
          label={ts.aiAgents}
          trailing={<span className="flex items-center gap-1.5">
            {failingAgents > 0
              ? <Dot tone="danger" title={ts.agentsFailing(failingAgents)} />
              : runningAgents > 0 && <Dot tone="ok" title={ts.agentsRunning(runningAgents)} />}
            <Count n={agents.data?.length} />
          </span>}
        />}
      </Group>

      <Group label={ts.groupInfrastructure}>
        <NavItem to="/domains" icon={Globe} label={t.routing.domains} />
        {!can.limited && <NavItem to="/mail" icon={EnvelopeSimple} label={t.mail.title} />}
        {!can.limited && <NavItem to="/storage" icon={HardDrives} label={ts.storage} trailing={store.data && <StorageState enabled={store.data.enabled} state={store.data.state} />} />}
        <NavItem to="/registry" icon={Package} label={ts.registry} trailing={<Count n={registries.isSuccess ? registryCount : undefined} />} />
        <NavItem to="/git" icon={GitBranch} label={t.settingsGit.title} trailing={<Count n={gitSources.data?.length} />} />
      </Group>

      <Group label={ts.groupSystem}>
        {can.admin && <NavItem to="/backups" icon={Vault} label={t.settingsBackup.title} />}
        {can.admin && <NavItem to="/cron" icon={Timer} label={t.cronJobs.title} />}
        {can.admin && <NavItem to="/migrations" icon={ArrowsLeftRight} label={t.migrations.title} />}
        <NavItem to="/tokens" icon={Key} label={t.settingsTokens.title} />
        <NavItem to="/settings" icon={GearSix} label={t.common.settings} />
        {onSettings && (
          <ul className="ms-5 border-s border-line ps-1.5">
            {settingsTabs.map((tab) => (
              <li key={tab}>
                <Link
                  to="/settings"
                  search={{ tab }}
                  aria-current={tab === settingsTab ? 'page' : undefined}
                  className={cx('block truncate px-2 py-2 text-xs md:py-1', tab === settingsTab ? 'text-accent' : 'text-muted hover:text-fg')}
                >
                  {settingsLabels[tab]}
                </Link>
              </li>
            ))}
          </ul>
        )}
      </Group>
    </nav>
    <Sheet open={creatingProject} onOpenChange={setCreatingProject} title={t.projects.newProject}>
      {creatingProject && <NewProject onDone={() => setCreatingProject(false)} />}
    </Sheet>
    </>
  )
}

/** A titled group. */
function Group({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div role="group" aria-label={label} className="pt-4">
      <p aria-hidden className="px-3 pb-1.5 text-xs text-muted">{label}</p>
      {children}
    </div>
  )
}

type To = '/' | '/mail' | '/projects' | '/activity' | '/registry' | '/settings' | '/databases' | '/agents' | '/storage' | '/domains' | '/git' | '/backups' | '/tokens' | '/cron' | '/migrations'

// Each item's icon is drawn outlined, and solid (fill weight) while its page is open.
function NavItem({ to, icon: ItemIcon, label, exact, trailing }: { to: To; icon: Icon; label: string; exact?: boolean; trailing?: ReactNode }) {
  return (
    <Link
      to={to}
      activeOptions={{ exact: !!exact, includeSearch: false }}
      className="flex items-center gap-2.5 border border-transparent px-3 py-1.5 text-sm whitespace-nowrap text-muted hover:text-fg"
      activeProps={{ className: 'border-line! bg-raised text-fg!' }}
    >
      {({ isActive }) => <>
        <ItemIcon aria-hidden size={16} weight={isActive ? 'fill' : 'regular'} className={cx('shrink-0', isActive && 'text-accent')} />
        <span className="min-w-0 flex-1 truncate">{label}</span>
        {trailing && <span className="inline-flex shrink-0">{trailing}</span>}
      </>}
    </Link>
  )
}

function ProjectItem({ project: p, onNewApp }: { project: Project; onNewApp?: () => void }) {
  const ts = useT().shell
  const running = p.apps_running ?? 0
  const stopped = p.apps_stopped ?? 0
  const failed = p.apps_failed ?? 0
  const tone = failed > 0 ? 'danger' : stopped > 0 ? 'warn' : running > 0 ? 'ok' : 'idle'
  return (
    <li className="group relative">
      <Link
        to="/projects/$projectId"
        params={{ projectId: p.id }}
        title={[ts.appsRunning(running, p.app_count), failed > 0 && ts.deploysFailed(failed)].filter(Boolean).join(' · ')}
        className="flex items-center gap-2 px-2 py-2 text-xs md:py-1 text-muted hover:text-fg"
        activeProps={{ className: 'text-fg!' }}
      >
        {({ isActive }) => <>
          <Dot tone={tone} />
          <span className={cx('min-w-0 flex-1 truncate', isActive && 'text-accent')}>{p.name}</span>
          {p.favorite && <Star role="img" aria-label={ts.isFavorite} size={10} weight="fill" className={cx('shrink-0 text-accent', onNewApp && 'group-focus-within:opacity-0 group-hover:opacity-0')} />}
          <span className={cx('shrink-0 tabular-nums text-muted', onNewApp && 'group-focus-within:opacity-0 group-hover:opacity-0')}>{p.app_count}</span>
        </>}
      </Link>
      {/* Takes the count's place on hover or keyboard focus. */}
      {onNewApp && <AddButton label={ts.newAppIn(p.name)} onClick={onNewApp} />}
    </li>
  )
}

function Count({ n }: { n: number | undefined }) {
  if (n === undefined) return null
  return <span className="min-w-5 border border-line px-1 text-center text-xs leading-4 tabular-nums text-muted">{n}</span>
}

function Dot({ tone, title }: { tone: 'ok' | 'warn' | 'danger' | 'idle'; title?: string }) {
  const color = { ok: 'bg-accent', warn: 'bg-warn', danger: 'bg-danger', idle: 'bg-line-strong' }[tone]
  return <span role={title ? 'img' : undefined} aria-label={title} title={title} aria-hidden={!title} className={cx('size-1.5 shrink-0 rounded-full', color)} />
}

function StorageState({ enabled, state }: { enabled: boolean; state: string }) {
  const ts = useT().shell
  const running = enabled && state === 'running'
  return (
    <span className="flex items-center gap-1.5 text-xs text-muted">
      <Dot tone={running ? 'ok' : enabled ? 'warn' : 'idle'} />
      {running ? ts.on : enabled ? state || ts.starting : ts.off}
    </span>
  )
}

/** A + over the end of a row, shown on hover or keyboard focus (desktop only). The row is
 * a link, so the button sits beside it in the DOM rather than inside. */
function AddButton({ label, onClick, className }: { label: string; onClick: () => void; className?: string }) {
  return (
    <button
      type="button"
      onClick={onClick}
      aria-label={label}
      title={label}
      className={cx(
        'absolute inset-y-0 end-0 hidden items-center px-2 text-muted opacity-0 group-hover:opacity-100 hover:text-accent focus-visible:opacity-100 focus-visible:outline-1 focus-visible:outline-accent md:flex',
        className,
      )}
    >
      <Plus aria-hidden size={12} weight="bold" />
    </button>
  )
}

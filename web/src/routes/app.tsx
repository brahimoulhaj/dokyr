import { EditNetwork, NetworkLabel, useCurrentNetwork } from '../components/network'
import { AppPlacement, nodesKey } from '../components/app-placement'
import { ResourceMetrics } from '../components/resource-metrics'
import { Tooltip } from '@base-ui/react/tooltip'
import { MountSettings } from '../components/mounts'
import { VolumeBackupsPanel } from '../components/volume-backups'
import { ProcessSettings } from '../components/processes'
import { EnvironmentSettings } from '../components/environment'
import { keepPreviousData, useMutation, useQuery, useQueryClient, type UseQueryResult } from '@tanstack/react-query'
import { Link, useLocation, useNavigate, useParams, useSearch } from '@tanstack/react-router'
import { lazy, Suspense, useEffect, useState, type FormEvent, type ReactNode } from 'react'
import { DeployHookPanel, PushDeployPanel } from '../components/deploy-hook'
import { DeploymentTimeline } from '../components/deployment-timeline'
import { HealthCheckPanel } from '../components/health-check'
import { Failure, FailureFix } from '../components/failure'
import { LogViewer } from '../components/logviewer'
import { Badge, Button, CheckOption, ConfirmButton, cx, Empty, ErrorNote, Field, HelpTip, PageHeader, Panel, QueryState } from '../components/ui'
import { SectionSelect, TabNav } from '../components/tabs'
import {
  addDeployment,
  api,
  appQuery,
  appsQuery,
  deploymentsKey,
  deploymentsPerPage,
  deploymentsQuery,
  appRoutesQuery,
  isActive,
  projectQuery,
  registrySettingsQuery,
  type App,
  type AppInput,
  type Deployment,
  type Page,
  isWildcard,
} from '../lib/api'
import { builderLabel, SourceFields, sourceChanged, sourceForm, sourceInput, usesDockerfile } from '../components/source'
import { DatabasePrompt } from '../components/connect-database'
import { MoveToDatabases } from '../components/database-copy'
import { AppMailPanel } from '../components/app-mail'
import { rich, useT } from '../lib/i18n'
import { load } from '../lib/load'
import { withToast } from '../lib/toasts'
import { appSource, appStatus, commitSubject, dateTime, deployFailed, deploymentVersion, duration, repoName, timeAgo, type Tone } from '../lib/format'
import { ContextBreadcrumb } from '../components/context-breadcrumb'
import { poll } from '../lib/live'
import { appTabs, settingsSections, type AppTab, type SettingsSection } from '../lib/app-sections'
import { useCan } from '../lib/roles'
import { RoutingBoard } from '../components/routing'
import { Editable } from '../components/editable'

const ContainerTerminal = lazy(() => load(() => import('../components/container-terminal')))

export function AppPage() {
  const t = useT()
  const { projectId, appId } = useParams({ strict: false }) as { projectId: string; appId: string }
  const raw = (useSearch({ strict: false }) as { tab?: string }).tab
  const can = useCan()
  const tabs = appTabs.filter((name) => name !== 'terminal' || can.write)
  const tab: AppTab = tabs.includes(raw as AppTab) ? (raw as AppTab) : 'overview'
  const queryClient = useQueryClient()
  const navigate = useNavigate()

  const project = useQuery(projectQuery(projectId))
  const routes = useQuery(appRoutesQuery(appId))
  const mainUrl = routes.data?.find((r) => !isWildcard(r.url))?.url
  const deployments = useQuery({
    ...deploymentsQuery(appId),
    refetchInterval: (q) => (q.state.data?.items.some(isActive) ? poll(1500)() : false),
  })
  const latest = deployments.data?.items[0]
  const deploying = !!latest && isActive(latest)
  const app = useQuery({ ...appQuery(appId), refetchInterval: poll(deploying ? 2000 : 10_000) })

  // A deployment that just finished changes the app (current deployment, state).
  useEffect(() => {
    queryClient.invalidateQueries({ queryKey: appQuery(appId).queryKey, exact: true })
    if (latest?.status === 'succeeded') queryClient.invalidateQueries({ queryKey: nodesKey })
  }, [latest?.id, latest?.status, appId, queryClient])

  // The deployment opened in the list: undefined = the latest (it follows new ones), null = none.
  const [selected, setSelected] = useState<string | null | undefined>(undefined)
  const [page, setPage] = useState(1)
  const [terminalAppId, setTerminalAppId] = useState<string | null>(null)
  useEffect(() => {
    if (tab === 'terminal') setTerminalAppId(appId)
  }, [tab, appId])

  const goto = (t: AppTab) =>
    navigate({ to: '/projects/$projectId/apps/$appId', params: { projectId, appId }, search: { tab: t } })

  const deploy = useMutation({
    mutationFn: () => api<Deployment>(`/apps/${appId}/deploy`, { method: 'POST' }),
    onSuccess: (d) => {
      queryClient.setQueryData(deploymentsQuery(appId).queryKey, addDeployment(d))
      setSelected(undefined)
      setPage(1)
      goto('deployments')
    },
  })
  const action = useMutation({
    mutationFn: (name: 'start' | 'stop' | 'restart') => {
      const label = app.data?.name ?? ''
      const m = t.app.actionToast[name]
      return withToast(() => api<App>(`/apps/${appId}/${name}`, { method: 'POST' }), {
        loading: m.run(label),
        success: m.done(label),
        error: m.fail(label),
      })
    },
    onSuccess: (a) => queryClient.setQueryData(appQuery(appId).queryKey, a),
  })

  const crumbs = <ContextBreadcrumb projectId={projectId} projectName={project.data?.name} appId={appId} appName={app.data?.name} appTab={tab} />

  if (!app.data) {
    return (
      <div className="space-y-4">
        {crumbs}
        <QueryState loading={app.isPending} error={app.error} what={t.app.whatApp} />
      </div>
    )
  }
  const a = app.data
  const status = appStatus(a, deploying)
  const deployed = !!a.current_deployment_id
  const busy = deploying || deploy.isPending || action.isPending
  const actionError = deploy.error

  return (
    <div className="space-y-6">
      <PageHeader
        tab={`${tab === 'terminal' ? t.terminal.title : t.app.tabs[tab]} · ${a.name}`}
        crumbs={crumbs}
        title={
          <>
            {a.name} <Badge tone={status.tone}>{status.label}</Badge>
          </>
        }
        subtitle={
          <>
            <span className="block">{appSource(a)}</span>
            {mainUrl && (
              <a
                href={mainUrl}
                target="_blank"
                rel="noopener noreferrer"
                title={t.app.primaryDomain}
                className="mt-1 inline-flex max-w-full items-center gap-1.5 text-accent hover:underline"
                dir="ltr"
              >
                <span className="[overflow-wrap:anywhere]">{mainUrl.replace(/^https?:\/\//, '')}</span>
                <span aria-hidden="true">↗</span>
              </a>
            )}
          </>
        }
        actions={
          <>
            {a.needs_redeploy && !deploying && (
              <span title={t.app.pendingChangesHint} className="inline-flex items-center gap-1.5 text-xs text-warn">
                <span aria-hidden className="size-1.5 rounded-full bg-warn" />
                {t.app.pendingChanges}
              </span>
            )}
            {can.write && <>
            <MoveToDatabases app={a} />
            {deployed && a.desired_state === 'running' && (
              <>
                <Button variant="ghost" disabled={busy} onClick={() => action.mutate('restart')}>
                  {t.app.restart}
                </Button>
                <Button variant="ghost" disabled={busy} onClick={() => action.mutate('stop')}>
                  {t.app.stop}
                </Button>
              </>
            )}
            {deployed && a.desired_state === 'stopped' && (
              <Button variant="ghost" disabled={busy} onClick={() => action.mutate('start')}>
                {t.app.start}
              </Button>
            )}
            <Button disabled={busy} onClick={() => deploy.mutate()}>
              {deploying ? t.app.deploying : deployed ? t.app.redeploy : t.app.deploy}
            </Button>
            </>}
          </>
        }
      />

      {actionError && <ErrorNote>{actionError.message}</ErrorNote>}
      {can.write && <DatabasePrompt app={a} />}

      <TabNav label={t.app.sections} current={tab}>
        {tabs.map((name) => (
          <Link
            key={name}
            to="/projects/$projectId/apps/$appId"
            params={{ projectId, appId }}
            search={{ tab: name }}
            className={cx(
              'border-b-2 px-3 py-1.5 text-sm whitespace-nowrap capitalize',
              name === tab ? 'border-accent text-fg' : 'border-transparent text-muted hover:text-fg',
            )}
            aria-current={name === tab ? 'page' : undefined}
          >
            {name === 'terminal' ? t.terminal.title : t.app.tabs[name]}
          </Link>
        ))}
      </TabNav>

      {tab === 'overview' && <Overview app={a} latest={latest} busy={busy} onDeploy={() => deploy.mutate()} onOpenDeployments={() => goto('deployments')} />}
      {tab === 'deployments' && (
        <Deployments
          appId={a.id}
          first={deployments}
          page={page}
          onPage={setPage}
          currentId={a.current_deployment_id}
          open={selected === undefined ? (latest?.id ?? null) : selected}
          onOpen={setSelected}
          onRolledBack={(id) => {
            setPage(1)
            setSelected(id)
          }}
          git={a.source_type === 'git'}
          fix={latest && deployFailed(latest.status) && <FailureFix app={a} cause={latest.cause} />}
        />
      )}
      {/* Keyed on the variables, so a change made elsewhere (Send mail) loads afresh instead of being saved over. */}
      {tab === 'environment' && (
        <Editable className="space-y-6">
          <EnvironmentSettings key={`${a.id}:${JSON.stringify([a.environment, a.environment_meta])}`} app={a} deploy={busy ? undefined : () => deploy.mutate()} />
          <AppMailPanel key={`mail-${a.id}`} app={a} />
        </Editable>
      )}
      {tab === 'routing' && <RoutingBoard appId={a.id} intro={t.routing.appIntro} />}
      {tab === 'logs' && <RuntimeLogs app={a} />}
      {tab === 'metrics' && <ResourceMetrics kind="apps" id={a.id} />}
      {(tab === 'terminal' || terminalAppId === a.id) && (
        <div hidden={tab !== 'terminal'}>
          <Suspense fallback={<p className="p-4 text-sm text-muted">{t.terminal.connecting}</p>}>
            <ContainerTerminal key={a.id} app={a} visible={tab === 'terminal'} />
          </Suspense>
        </div>
      )}
      {tab === 'settings' && <Settings app={a} />}
    </div>
  )
}

// ---- overview ----

function Overview({ app, latest, busy, onDeploy, onOpenDeployments }: { app: App; latest?: Deployment; busy: boolean; onDeploy: () => void; onOpenDeployments: () => void }) {
  const t = useT()
  const can = useCan()
  const routes = useQuery(appRoutesQuery(app.id))
  const current = useQuery({
    queryKey: ['deployments', app.current_deployment_id] as const,
    queryFn: () => api<Deployment>(`/deployments/${app.current_deployment_id}`),
    enabled: !!app.current_deployment_id,
  }).data
  // A Git deployment does not record the settings it was built with; only the port is compared.
  const pending = current && ((app.source_type === 'image' && current.image !== app.image) || current.port !== app.port)

  return (
    <div className="space-y-6">
      {!app.current_deployment_id && latest && deployFailed(latest.status) && (
        <div className="space-y-3 border border-danger/60 bg-surface p-5">
          <p className="text-sm text-danger">{t.app.firstDeployFailed}</p>
          <div className="text-sm"><Failure error={latest.error} cause={latest.cause} /></div>
          <div className="flex flex-wrap gap-2">
            <FailureFix app={app} cause={latest.cause} />
            <Button variant="ghost" onClick={onOpenDeployments}>{t.app.openLog}</Button>
            {can.write && <Button variant="ghost" disabled={busy} onClick={onDeploy}>{t.app.tryAgain}</Button>}
          </div>
        </div>
      )}
      {!app.current_deployment_id && !(latest && (isActive(latest) || deployFailed(latest.status))) && (
        <Panel>
          <Empty title={t.app.neverDeployed}>
            {app.source_type === 'git'
              ? rich(t.app.pressDeployGit, {
                  repo: () => (
                    <span className="text-fg" dir="ltr">
                      {repoName(app.git_repository)}
                    </span>
                  ),
                  branch: () => (
                    <span className="text-fg" dir="ltr">
                      {app.git_branch}
                    </span>
                  ),
                })
              : rich(t.app.pressDeployImage, {
                  image: () => (
                    <span className="text-fg" dir="ltr">
                      {app.image}
                    </span>
                  ),
                })}
          </Empty>
        </Panel>
      )}
      {pending && (
        <p className="border border-warn/60 px-3 py-2 text-xs text-warn">
          {t.app.settingsChanged(deploymentVersion(current), current.port)}
        </p>
      )}
      {latest && deployFailed(latest.status) && app.current_deployment_id && (
        <div className="space-y-3 border border-danger/60 bg-surface p-5">
          <p className="text-sm text-danger">{t.app.deployFailed}{app.runtime_state === 'running' && ` ${t.app.versionKept}`}</p>
          <div className="text-sm"><Failure error={latest.error} cause={latest.cause} /></div>
          <div className="flex flex-wrap gap-2">
            <FailureFix app={app} cause={latest.cause} />
            <Button variant="ghost" onClick={onOpenDeployments}>{t.app.openLog}</Button>
          </div>
        </div>
      )}
      <AppPlacement app={app} />
      <Panel title={t.app.summary}>
        <dl className="grid gap-px bg-line sm:grid-cols-2">
          {app.health && (
            <Fact label={t.app.health}>
              <span className="flex flex-wrap items-center gap-2">
                <Badge tone={app.health.status === 'healthy' ? 'accent' : app.health.status === 'unknown' ? 'muted' : 'danger'}>{t.app.healthStatus[app.health.status] ?? app.health.status}</Badge>
                <span className="text-xs text-muted">
                  {t.app.healthChecked(timeAgo(app.health.checked_at), app.health.probe)}
                  {app.health.restarts > 0 && ` · ${t.app.healthRestarts(app.health.restarts)}`}
                </span>
              </span>
              {app.health.reason && <span className={cx('mt-1 block text-xs', app.health.status === 'healthy' ? 'text-warn' : 'text-danger')}>{app.health.reason}</span>}
            </Fact>
          )}
          {app.source_type === 'git' ? (
            <>
              <Fact label={t.app.repository}>
                <a href={app.git_repository} target="_blank" rel="noreferrer" className="text-accent hover:underline" dir="ltr">
                  {repoName(app.git_repository)}
                </a>{' '}
                · <span dir="ltr">{app.git_branch}</span>
              </Fact>
              <Fact label={t.source.builder}>
                {builderLabel(app.builder, t.source.builderAuto)}
                {usesDockerfile(app.builder) && (
                  <>
                    {' · '}
                    <span dir="ltr">{[app.build_context, app.dockerfile_path].filter(Boolean).join('/')}</span>
                  </>
                )}
              </Fact>
            </>
          ) : (
            <Fact label={t.app.image}>
              <span dir="ltr">{app.image}</span>
            </Fact>
          )}
          {app.start_command && (
            <Fact label={t.app.startCommand}>
              <code dir="ltr" className="[overflow-wrap:anywhere]">{app.start_command}</code>
            </Fact>
          )}
          {(app.process_states ?? []).map((p) => (
            <Fact key={p.name} label={p.name}>
              {p.state === 'none' ? '—' : p.state}
            </Fact>
          ))}
          <Fact label={t.app.containerPort}>{app.port_auto ? t.app.portAuto : app.port}</Fact>
          <Fact label={t.app.strategy}>
            <span title={app.strategy === 'recreate' ? t.app.recreateNote : undefined}>
              {app.strategy === 'recreate' ? t.app.strategyRecreate : t.app.strategyRolling}
            </span>
          </Fact>
          <Fact label={t.app.limits}>
            {app.cpu_limit > 0 ? t.app.cpuValue(app.cpu_limit) : t.app.cpuUnlimited} ·{' '}
            {app.memory_limit_mb > 0 ? t.app.memoryValue(app.memory_limit_mb) : t.app.memoryUnlimited}
          </Fact>
          <Fact label={t.app.container}>{app.runtime_state === 'none' ? '—' : app.runtime_state}</Fact>
          <Fact label={t.app.runningVersion}>
            {current ? (
              <span title={dateTime(current.finished_at)}>
                {t.app.deployedAgo(deploymentVersion(current), timeAgo(current.finished_at))}
              </span>
            ) : (
              '—'
            )}
          </Fact>
          <Fact label={t.app.tabs.routing}>
            {routes.data?.length ? (
              <span className="flex flex-col items-start">
                {routes.data.map((r) => (
                  <a key={r.id} href={isWildcard(r.url) ? undefined : r.url} target="_blank" rel="noopener noreferrer" className="text-accent hover:underline [overflow-wrap:anywhere]" dir="ltr">
                    {r.url.replace(/^https?:\/\//, '')}
                  </a>
                ))}
              </span>
            ) : (
              <span className="text-muted">{t.app.noDomains}</span>
            )}
            <Link to="/projects/$projectId/apps/$appId" params={{ projectId: app.project_id, appId: app.id }} search={{ tab: 'routing' }} className="mt-1 block text-xs text-muted hover:text-fg">
              {t.app.manageDomains}
            </Link>
          </Fact>
        </dl>
      </Panel>
    </div>
  )
}

function Fact({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="bg-surface px-4 py-3">
      <dt className="text-xs text-muted">{label}</dt>
      <dd className="mt-0.5 text-sm [overflow-wrap:anywhere]">{children}</dd>
    </div>
  )
}

// ---- deployments ----

const deployTone: Record<Deployment['status'], Tone> = {
  queued: 'muted',
  running: 'warn',
  succeeded: 'accent',
  failed: 'danger',
  cancelled: 'muted',
  rolled_back: 'warn',
}

function Deployments(props: {
  appId: string
  /** Page 1, which the page header polls already. */
  first: UseQueryResult<Page<Deployment>>
  page: number
  onPage: (page: number) => void
  currentId: string
  /** The deployment whose timeline and log are open; null = none. */
  open: string | null
  onOpen: (id: string | null) => void
  onRolledBack: (id: string) => void
  git: boolean
  /** The way to the fix of the newest deployment, when it failed; what older ones met may be fixed. */
  fix: ReactNode
}) {
  const t = useT()
  const other = useQuery({
    ...deploymentsQuery(props.appId, props.page),
    enabled: props.page > 1,
    refetchInterval: (q) => (q.state.data?.items.some(isActive) ? poll(1500)() : false),
    placeholderData: keepPreviousData,
  })
  const q = props.page > 1 ? other : props.first
  const list = q.data?.items
  const total = props.first.data?.total ?? q.data?.total ?? 0
  const pages = Math.max(1, Math.ceil(total / deploymentsPerPage))
  // Only the first page can hold a running deployment; it alone decides "busy".
  const busy = !!props.first.data?.items.some(isActive)

  return (
    <Panel title={t.app.tabs.deployments}>
      <QueryState loading={q.isPending} error={q.error} what={t.app.whatDeployments} />
      {list &&
        (list.length === 0 && props.page === 1 ? (
          <Empty title={t.app.noDeployments}>{t.app.noDeploymentsHint}</Empty>
        ) : (
          <ul className="divide-y divide-line">
            {list.map((d) => {
              const open = d.id === props.open
              return (
                <li key={d.id}>
                  <button
                    type="button"
                    onClick={() => props.onOpen(open ? null : d.id)}
                    aria-expanded={open}
                    className={cx(
                      'flex w-full flex-wrap items-center gap-x-3 gap-y-1 px-4 py-2.5 text-start hover:bg-raised sm:gap-x-4',
                      open && 'bg-raised',
                    )}
                  >
                    <span className="shrink-0 sm:w-24">
                      <Badge tone={deployTone[d.status]}>{t.app.deployStatus[d.status]}</Badge>
                    </span>
                    <span className="order-last min-w-0 basis-full truncate text-sm sm:order-none sm:flex-1">
                      <DeploymentLabel d={d} />
                      {d.status === 'running' && d.phase && <span className="ms-2 text-xs text-warn">{t.app.phase[d.phase]}…</span>}
                      {d.rollback_of && <span className="ms-2 text-xs text-muted">↩ {t.app.rollbackOf}</span>}
                      {d.id === props.currentId && <span className="ms-2 text-xs text-accent">{t.app.live}</span>}
                    </span>
                    <span className="ms-auto shrink-0 text-xs text-muted" title={dateTime(d.created_at)}>
                      {t.app.took(timeAgo(d.created_at), duration(d.started_at, isActive(d) ? null : d.finished_at))}
                    </span>
                    <span aria-hidden className={cx('shrink-0 text-xs text-muted transition-transform', open && 'rotate-90')}>
                      ›
                    </span>
                  </button>
                  {open && <DeploymentDetails deployment={d} busy={busy} git={props.git} onRolledBack={props.onRolledBack} fix={d.id === props.first.data?.items[0]?.id && props.fix} />}
                </li>
              )
            })}
          </ul>
        ))}
      {pages > 1 && (
        <nav className="flex items-center justify-between gap-2 border-t border-line px-4 py-2 text-xs text-muted" aria-label={t.app.pagination}>
          <Button variant="ghost" className="h-7 px-3" disabled={props.page <= 1} onClick={() => props.onPage(props.page - 1)}>
            {t.app.newer}
          </Button>
          <span className="tabular-nums">{t.app.pageOf(props.page, pages)}</span>
          <Button variant="ghost" className="h-7 px-3" disabled={props.page >= pages} onClick={() => props.onPage(props.page + 1)}>
            {t.app.older}
          </Button>
        </nav>
      )}
    </Panel>
  )
}

/** DeploymentLabel names a deployment in the list: a Git commit by the first line of its
 * message (the whole message in a tooltip), anything else by its version. */
function DeploymentLabel({ d }: { d: Deployment }) {
  const subject = commitSubject(d.commit_message)
  if (!subject) return <>{deploymentVersion(d)}</>
  return (
    <Tooltip.Provider delay={300}>
      <Tooltip.Root>
        <Tooltip.Trigger render={<span />}>
          {subject}
          <span className="ms-2 font-mono text-xs text-muted" dir="ltr">
            {d.commit_sha.slice(0, 7)}
          </span>
        </Tooltip.Trigger>
        <Tooltip.Portal>
          <Tooltip.Positioner side="bottom" align="start" sideOffset={6} className="z-50">
            <Tooltip.Popup className="max-h-80 max-w-[min(32rem,calc(100vw-2rem))] overflow-auto border border-line bg-raised px-3 py-2 text-xs leading-relaxed whitespace-pre-wrap text-fg shadow-sm [overflow-wrap:anywhere]">
              {d.commit_message}
              <span className="mt-2 block font-mono text-muted" dir="ltr">
                {d.commit_sha}
              </span>
            </Tooltip.Popup>
          </Tooltip.Positioner>
        </Tooltip.Portal>
      </Tooltip.Root>
    </Tooltip.Provider>
  )
}

/** DeploymentDetails is what opens under a deployment's row: its actions, timeline and log. */
function DeploymentDetails(props: { deployment: Deployment; busy: boolean; git: boolean; onRolledBack: (id: string) => void; fix: ReactNode }) {
  const { deployment } = props
  const t = useT()
  const queryClient = useQueryClient()
  const all = deploymentsKey(deployment.app_id)
  const cancel = useMutation({
    mutationFn: () => api<Deployment>(`/deployments/${deployment.id}/cancel`, { method: 'POST' }),
    onSettled: () => queryClient.invalidateQueries({ queryKey: all }),
  })
  // The rollback is a new deployment: it goes on top of the first page and opens.
  const rollback = useMutation({
    mutationFn: () => api<Deployment>(`/deployments/${deployment.id}/rollback`, { method: 'POST' }),
    onSuccess: (d) => {
      queryClient.setQueryData(deploymentsQuery(deployment.app_id).queryKey, addDeployment(d))
      props.onRolledBack(d.id)
    },
    onSettled: () => queryClient.invalidateQueries({ queryKey: all }),
  })
  const can = useCan()
  const actions = can.write && (isActive(deployment) || deployment.can_roll_back)
  return (
    <div className="border-t border-line bg-bg">
      {actions && (
        <div className="flex flex-wrap items-center justify-between gap-2 border-b border-line px-4 py-2">
          <p className="min-w-0 flex-1 text-xs text-muted">
            {deployment.can_roll_back && (
              <>
                {t.app.rollBackHint}
                {props.git && ` ${t.app.rollBackGitNote}`}
              </>
            )}
          </p>
          <div className="flex items-center gap-2">
            {isActive(deployment) && (
              <Button
                variant="ghost"
                type="button"
                title={t.app.cancelDeploymentHint}
                disabled={cancel.isPending}
                onClick={() => cancel.mutate()}
              >
                {t.app.cancelDeployment}
              </Button>
            )}
            {deployment.can_roll_back && (
              <ConfirmButton
                variant="ghost"
                label={t.app.rollBack}
                confirm={t.app.rollBackConfirm}
                disabled={props.busy}
                pending={rollback.isPending}
                onConfirm={() => rollback.mutate()}
              />
            )}
          </div>
        </div>
      )}
      {cancel.error && <p className="border-b border-line px-4 py-2 text-xs text-danger">{cancel.error.message}</p>}
      {rollback.error && <p className="border-b border-line px-4 py-2 text-xs text-danger">{rollback.error.message}</p>}
      {deployment.error && (
        <div className={cx('flex flex-wrap items-center justify-between gap-3 border-b border-line px-4 py-2 text-xs', deployment.status === 'cancelled' ? 'text-muted' : 'text-danger')}>
          <div className="min-w-0 flex-1 basis-64"><Failure error={deployment.error} cause={deployment.cause} /></div>
          {props.fix}
        </div>
      )}
      <DeploymentTimeline deployment={deployment} />
      {/* The key reopens the stream when another deployment is opened. */}
      <LogViewer key={deployment.id} url={`/api/deployments/${deployment.id}/log/stream`} />
    </div>
  )
}

// ---- runtime logs ----

function RuntimeLogs({ app }: { app: App }) {
  const t = useT()
  const [picked, setPicked] = useState('') // '' = the main container
  if (!app.current_deployment_id) {
    return (
      <Panel>
        <Empty title={t.app.noContainer}>{t.app.noContainerHint}</Empty>
      </Panel>
    )
  }
  // A new deployment, or a stopped container starting again, is a new stream.
  const names = (app.processes ?? []).map((p) => p.name)
  const process = names.includes(picked) ? picked : ''
  const run = `${app.current_deployment_id}:${app.runtime_state === 'running'}:${process}`
  return (
    <Panel
      title={t.app.containerOutput}
      actions={names.length > 0 && (
        <select
          aria-label={t.app.processLogSource}
          value={process}
          onChange={(e) => setPicked(e.target.value)}
          className="h-8 border border-line bg-bg px-2 text-xs text-fg"
        >
          <option value="">{t.app.processMain}</option>
          {names.map((n) => <option key={n} value={n}>{n}</option>)}
        </select>
      )}
    >
      <LogViewer
        key={run}
        url={`/api/apps/${app.id}/logs/stream${process ? `?process=${encodeURIComponent(process)}` : ''}`}
        refused={t.app.containerGone}
      />
    </Panel>
  )
}

// ---- settings ----

/** App settings, grouped by family: a vertical menu (a strip on phones) and one section. */
function Settings({ app }: { app: App }) {
  const t = useT()
  const navigate = useNavigate()
  const can = useCan()
  // Deleting the app is not for maintainers, and that is all the danger section holds.
  const sections = settingsSections.filter((name) => name !== 'danger' || can.remove)
  const raw = (useSearch({ strict: false }) as { section?: string }).section
  const section: SettingsSection = sections.includes(raw as SettingsSection) ? (raw as SettingsSection) : 'general'
  // A link to one panel of a section (#network): the app is loaded after the router has
  // looked for it.
  const hash = useLocation({ select: (l) => l.hash })
  useEffect(() => { if (hash) document.getElementById(hash)?.scrollIntoView() }, [hash, section])
  return (
    <div className="flex flex-col gap-6 md:flex-row md:items-start">
      <SectionSelect label={t.app.settingsSections.label} value={section}
        options={sections.map((value) => ({ value, label: t.app.settingsSections[value] }))}
        onChange={(value) => { void navigate({ to: '/projects/$projectId/apps/$appId', params: { projectId: app.project_id, appId: app.id }, search: { tab: 'settings', section: value } }) }} />
      <nav
        aria-label={t.app.settingsSections.label}
        className="sticky top-0 hidden w-48 shrink-0 flex-col gap-1 md:flex"
      >
        {sections.map((name) => (
          <Link
            key={name}
            to="/projects/$projectId/apps/$appId"
            params={{ projectId: app.project_id, appId: app.id }}
            search={{ tab: 'settings', section: name }}
            aria-current={name === section ? 'page' : undefined}
            className={cx(
              'border-s-2 px-3 py-1.5 text-start text-sm',
              name === section ? 'border-accent bg-raised text-fg' : 'border-transparent text-muted hover:text-fg',
              name === 'danger' && name !== section && 'hover:text-danger',
            )}
          >
            {t.app.settingsSections[name]}
          </Link>
        ))}
      </nav>
      <Editable className="min-w-0 flex-1 space-y-6">
        {section === 'general' && <GeneralSettings key={app.id} app={app} />}
        {section === 'deploy' && (
          <>
            <PushDeployPanel app={app} />
            <PushDeploy app={app} />
            {can.write && <DeployHookPanel app={app} />}
            <div id="health"><HealthCheckPanel app={app} /></div>
          </>
        )}
        {section === 'resources' && (
          <>
            <ResourceSettings key={app.id} app={app} />
            <MountSettings key={`mounts-${app.id}`} app={app} />
            <VolumeBackupsPanel key={`volume-backups-${app.id}`} app={app} />
          </>
        )}
        {section === 'advanced' && (
          <>
            <ContainerSettings key={app.id} app={app} />
            <ProcessSettings key={`processes-${app.id}`} app={app} />
            <div id="network"><AppNetwork app={app} /></div>
            <AppPlacement app={app} settings />
          </>
        )}
        {section === 'danger' && <DangerZone app={app} />}
      </Editable>
    </div>
  )
}

/** Saves part of an app's settings: the API keeps every field the body leaves out. */
function useSaveApp(app: App) {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: (body: Partial<AppInput>) => api<App>(`/apps/${app.id}`, { method: 'PATCH', body }),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: appQuery(app.id).queryKey, exact: true })
      queryClient.invalidateQueries({ queryKey: appsQuery(app.project_id).queryKey })
    },
  })
}

/** A section's panel and form: the title says it applies on the next deploy. */
function SectionForm(props: {
  title: string
  save: ReturnType<typeof useSaveApp>
  dirty: boolean
  onSubmit: () => void
  children: ReactNode
}) {
  const t = useT()
  function submit(e: FormEvent) {
    e.preventDefault()
    props.onSubmit()
  }
  return (
    <Panel title={props.title} actions={<HelpTip label={props.title}>{t.app.appliesNextDeploy}</HelpTip>}>
      <form onSubmit={submit} className="space-y-4 p-4">
        {props.children}
        {props.save.error && <ErrorNote>{props.save.error.message}</ErrorNote>}
        {props.save.isSuccess && !props.dirty && <p className="text-xs text-accent">{t.common.saved}</p>}
        <Button type="submit" disabled={!props.dirty || props.save.isPending}>
          {props.save.isPending ? t.common.saving : t.app.saveSettings}
        </Button>
      </form>
    </Panel>
  )
}

function AppNetwork({ app }: { app: App }) {
  const current = useCurrentNetwork(app.vpc, app.project_id)
  if (current === undefined) return null
  return <AppNetworkForm key={JSON.stringify([app.id, current, app.pending_vpc])} app={app} current={current} />
}

function AppNetworkForm({ app, current }: { app: App; current: string | null }) {
  const t = useT()
  const qc = useQueryClient()
  const selected = app.pending_vpc ?? current
  const [value, setValue] = useState<string | null | undefined>(selected)
  const save = useMutation({
    mutationFn: (cancel: boolean) => api<App>(`/apps/${app.id}/vpc`, { method: 'PUT', body: cancel ? { cancel: true } : { vpc: value } }),
    onSuccess: updated => {
      qc.setQueryData(appQuery(app.id).queryKey, updated)
      qc.invalidateQueries({ queryKey: appsQuery(app.project_id).queryKey })
      qc.invalidateQueries({ queryKey: ['vpcs'] })
    },
  })
  return <Panel title={t.project.network}>
    <form className="space-y-4 p-4 text-sm" onSubmit={e => { e.preventDefault(); save.mutate(value === current) }}>
      <p>{t.servers.current} · <NetworkLabel full value={app.vpc} projectId={app.project_id} /></p>
      {app.pending_vpc != null && <p className="text-warn">{t.project.nextVpc} · <NetworkLabel full value={app.pending_vpc} projectId={app.project_id} /></p>}
      <EditNetwork value={value} onChange={setValue} projectId={app.project_id} current={current} />
      <p className="text-xs text-muted">{t.project.appVpcHint}</p>
      {save.error && <ErrorNote>{save.error.message}</ErrorNote>}
      <div className="flex flex-wrap gap-2">
        <Button disabled={save.isPending || value === undefined || selected === value || value === current}>{t.app.saveSettings}</Button>
        {app.pending_vpc != null && <Button type="button" variant="ghost" disabled={save.isPending} onClick={() => save.mutate(true)}>{t.project.cancelVpc}</Button>}
      </div>
    </form>
  </Panel>
}

/** The name, the port and what the app is made from: one form, saved together. */
function GeneralSettings({ app }: { app: App }) {
  const t = useT()
  const save = useSaveApp(app)
  const [name, setName] = useState(app.name)
  // null until typed: a deployment may settle an automatic port while this is open. An empty
  // one is read from the image.
  const [typed, setTyped] = useState<string | null>(null)
  const [source, setSource] = useState(sourceForm(app))
  const port = typed ?? (app.port_auto ? '' : String(app.port))
  // Only what changed is sent: a registry or a Git connection gone since must not stop a rename.
  const changes = {
    ...(name !== app.name ? { name } : {}),
    ...((Number(port) || 0) !== (app.port_auto ? 0 : app.port) ? { port: Number(port) || 0 } : {}),
    ...(sourceChanged(source, app) ? sourceInput(source) : {}),
  }
  return (
    <SectionForm title={t.app.settingsSections.general} save={save} dirty={Object.keys(changes).length > 0} onSubmit={() => save.mutate(changes)}>
      <div className="grid gap-4 sm:grid-cols-[2fr_1fr]">
        <Field
          label={t.common.name}
          name="name"
          required
          pattern="[a-z0-9]([a-z0-9\-]{0,38}[a-z0-9])?"
          title={t.app.nameRule}
          dir="ltr"
          value={name}
          onChange={(e) => setName(e.target.value)}
        />
        <Field label={t.app.containerPort} name="port" dir="ltr" type="number" min={1} max={65535} placeholder={t.app.portAuto} hintTooltip hint={t.app.portAutoHint} value={port} onChange={(e) => setTyped(e.target.value)} />
      </div>
      <SourceFields form={source} onChange={setSource} />
    </SectionForm>
  )
}

/** What the container runs and as whom, when the image's own choice does not do. */
function ContainerSettings({ app }: { app: App }) {
  const t = useT()
  const save = useSaveApp(app)
  const [form, setForm] = useState({ start: app.start_command, runAs: app.run_as, groups: app.groups.join(', ') })
  const set = (key: keyof typeof form) => (e: { target: { value: string } }) => setForm({ ...form, [key]: e.target.value })
  const body = { start_command: form.start.trim(), run_as: form.runAs.trim(), groups: form.groups.split(/[\s,]+/).filter(Boolean) }
  const dirty = body.start_command !== app.start_command || body.run_as !== app.run_as || body.groups.join() !== app.groups.join()
  return (
    <SectionForm title={t.app.container} save={save} dirty={dirty} onSubmit={() => save.mutate(body)}>
      <Field
        label={t.app.startCommand}
        name="start_command"
        dir="ltr"
        className="font-mono"
        maxLength={4096}
        placeholder={t.app.startCommandDefault}
        hint={t.app.startCommandHint}
        value={form.start}
        onChange={set('start')}
      />
      <div className="grid gap-4 sm:grid-cols-2">
        <Field
          label={t.app.runAs}
          name="run_as"
          dir="ltr"
          className="font-mono"
          maxLength={65}
          placeholder={t.app.startCommandDefault}
          hint={t.app.runAsHint}
          value={form.runAs}
          onChange={set('runAs')}
        />
        <Field
          label={t.app.groups}
          name="groups"
          dir="ltr"
          className="font-mono"
          placeholder="988"
          hint={t.app.groupsHint}
          value={form.groups}
          onChange={set('groups')}
        />
      </div>
    </SectionForm>
  )
}

/** Deploy on push, for an image app on the built-in registry: saved at once. */
function PushDeploy({ app }: { app: App }) {
  const t = useT()
  const queryClient = useQueryClient()
  const can = useCan()
  const builtin = useQuery({ ...registrySettingsQuery, enabled: !can.limited, retry: false })
  const set = useMutation({
    mutationFn: (on: boolean) => api<App>(`/apps/${app.id}/push-deploy`, { method: 'PUT', body: { on } }),
    onSuccess: (a) => queryClient.setQueryData(appQuery(app.id).queryKey, (old: App | undefined) => (old ? { ...old, push_deploy: a.push_deploy } : old)),
  })
  const domain = builtin.data?.enabled ? builtin.data.domain : ''
  if (app.source_type !== 'image' || !domain || !app.image.startsWith(domain + '/')) return null
  return (
    <Panel title={t.deployHook.pushTitle}>
      <div className="space-y-1 p-4">
        <CheckOption checked={app.push_deploy} disabled={set.isPending} onChange={(on) => set.mutate(on)} label={t.app.pushDeploy} hint={t.app.pushDeployHint} />
        {set.error && <ErrorNote>{set.error.message}</ErrorNote>}
      </div>
    </Panel>
  )
}

function ResourceSettings({ app }: { app: App }) {
  const t = useT()
  const save = useSaveApp(app)
  const [form, setForm] = useState({ cpu: String(app.cpu_limit), memory: String(app.memory_limit_mb) })
  const set = (key: keyof typeof form) => (e: { target: { value: string } }) => setForm({ ...form, [key]: e.target.value })
  const body = { cpu_limit: Number(form.cpu), memory_limit_mb: Number(form.memory) }
  const dirty = body.cpu_limit !== app.cpu_limit || body.memory_limit_mb !== app.memory_limit_mb
  return (
    <SectionForm title={t.app.limits} save={save} dirty={dirty} onSubmit={() => save.mutate(body)}>
      <div className="grid gap-4 sm:grid-cols-2">
        <Field label={t.app.cpuLimit} name="cpu" dir="ltr" type="number" min={0} max={256} step="0.05" hintTooltip hint={t.app.zeroUnlimited} value={form.cpu} onChange={set('cpu')} />
        <Field label={t.app.memoryLimit} name="memory" dir="ltr" type="number" min={0} step="1" hintTooltip hint={t.app.zeroUnlimited} value={form.memory} onChange={set('memory')} />
      </div>
    </SectionForm>
  )
}

function DangerZone({ app }: { app: App }) {
  const t = useT()
  const queryClient = useQueryClient()
  const navigate = useNavigate()
  const remove = useMutation({
    mutationFn: () => api<void>(`/apps/${app.id}`, { method: 'DELETE' }),
    onSuccess: () => {
      queryClient.removeQueries({ queryKey: appQuery(app.id).queryKey })
      queryClient.invalidateQueries({ queryKey: projectQuery(app.project_id).queryKey })
      navigate({ to: '/projects/$projectId', params: { projectId: app.project_id } })
    },
  })
  return (
    <Panel title={t.app.deleteApp}>
      <div className="flex flex-wrap items-center justify-between gap-3 p-4">
        <p className="max-w-md text-xs text-muted">{t.app.deleteAppHint}</p>
        <ConfirmButton label={t.app.deleteApp} confirm={t.common.yesDelete} pending={remove.isPending} onConfirm={() => remove.mutate()} />
      </div>
      {remove.error && (
        <div className="px-4 pb-4">
          <ErrorNote>{remove.error.message}</ErrorNote>
        </div>
      )}
    </Panel>
  )
}

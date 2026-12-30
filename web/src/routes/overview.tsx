import { useQuery, useSuspenseQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { Badge, cx, Empty, PageHeader, Panel, QueryState } from '../components/ui'
import { activeDeploymentsQuery, appProblemsQuery, eventsQuery, meQuery, metaQuery, projectsQuery, type ActiveDeployment } from '../lib/api'
import { deploymentVersion, duration, timeAgo } from '../lib/format'
import { useT } from '../lib/i18n'
import { EventList } from './activity'
import { FirstApp } from '../components/first-app'
import { ServerLine } from '../components/server-line'
import { SetupChecklist } from '../components/setup-checklist'
import { poll } from '../lib/live'
import { useCan } from '../lib/roles'

export function OverviewPage() {
  const t = useT()
  const { data: meta } = useSuspenseQuery(metaQuery)
  const { data: me } = useSuspenseQuery(meQuery)
  const projects = useQuery(projectsQuery)
  const can = useCan()
  const events = useQuery({ ...eventsQuery(8), refetchInterval: poll(15_000) })
  // Projects whose last deployment failed come first.
  const shown = [...(projects.data ?? [])].sort((a, b) => Number(!!b.apps_failed) - Number(!!a.apps_failed))
  const apps = projects.data?.reduce((n, p) => n + p.app_count, 0) ?? 0

  return (
    <div className="space-y-6">
      <PageHeader title={t.overview.title} subtitle={t.overview.signedInAs(me?.email ?? '')} />

      <AppProblems />
      <ActiveDeployments />

      <QueryState loading={projects.isPending} error={projects.error} what={t.projects.what} />
      {projects.data?.length === 0 && (
        <Panel>
          {can.share ? <Empty title={t.overview.ready(meta.name)}>
            <p className="mb-5">{t.onboarding.deployIntro}</p>
            <FirstApp />
          </Empty> : <Empty title={t.users.noAccess}>{can.limited && t.users.noAccessHint}</Empty>}
        </Panel>
      )}
      <SetupChecklist />
      {!!projects.data?.length && (
        <Panel
          title={t.projects.title}
          actions={
            <span className="text-xs text-muted">
              {t.projects.count(projects.data.length)} · {t.projects.apps(apps)}
            </span>
          }
        >
          <ul className="divide-y divide-line">
            {shown.map((p) => (
              <li key={p.id}>
                <Link to="/projects/$projectId" params={{ projectId: p.id }} className="flex items-center justify-between gap-4 px-4 py-2.5 hover:bg-raised">
                  <span className="min-w-16 truncate text-sm">{p.name}</span>
                  <span className="flex min-w-0 flex-wrap justify-end gap-2">
                    {!!p.apps_failed && <Badge tone="danger">{t.overview.failedDeploys(p.apps_failed)}</Badge>}
                    <Badge tone="muted">{t.projects.apps(p.app_count)}</Badge>
                  </span>
                </Link>
              </li>
            ))}
          </ul>
        </Panel>
      )}

      <ServerLine />

      <Panel
        title={t.overview.recentActivity}
        actions={
          <Link to="/activity" className="text-xs text-muted hover:text-fg">
            {t.overview.allActivity}
          </Link>
        }
      >
        <QueryState loading={events.isPending} error={events.error} what={t.activity.what} />
        {events.data && <EventList events={events.data} />}
      </Panel>
    </div>
  )
}

/** Runtime alerts disappear on the next poll after recovery or an intentional stop. */
function AppProblems() {
  const t = useT()
  const q = useQuery(appProblemsQuery)
  if (q.error) return <p role="status" className="border border-warn/60 bg-warn/10 px-4 py-3 text-sm text-warn">{t.overview.appStatusUnavailable}</p>
  if (!q.data?.length) return null
  return <section aria-label={t.overview.appProblems} aria-live="polite" className="space-y-2">
    {q.data.map((app) => <div key={app.app_id} className="flex flex-wrap items-center gap-x-4 gap-y-2 border border-danger/60 bg-danger/10 px-4 py-3">
      <span aria-hidden className="flex size-5 shrink-0 items-center justify-center text-danger">!</span>
      <div className="min-w-0 flex-1">
        <p className="text-sm break-words">{app.runtime_state === 'restarting' ? t.overview.crashingApp(app.app_name) : app.runtime_state === 'missing' ? t.overview.missingApp(app.app_name) : t.overview.downApp(app.app_name)}</p>
        <p className="text-xs text-muted">{app.project_name}</p>
      </div>
      <Link to="/projects/$projectId/apps/$appId" params={{ projectId: app.project_id, appId: app.app_id }} search={{ tab: 'logs' }} className="inline-flex h-8 items-center border border-danger/60 px-3 text-sm text-danger hover:bg-danger hover:text-bg">{t.overview.viewLogs}</Link>
    </div>)}
  </section>
}

/**
 * An alert for each deployment queued or running across all apps, with a link to its log.
 * Shows nothing while no deployment is in progress.
 */
function ActiveDeployments() {
  const q = useQuery({ ...activeDeploymentsQuery, refetchInterval: poll(5_000) })
  if (!q.data?.length) return null
  return (
    <div role="status" aria-live="polite" className="space-y-2">
      {q.data.map((d) => (
        <ActiveDeploymentAlert key={d.id} d={d} />
      ))}
    </div>
  )
}

function ActiveDeploymentAlert({ d }: { d: ActiveDeployment }) {
  const t = useT()
  const running = d.status === 'running'
  const version = deploymentVersion(d).replace(/^—$/, '')
  return (
    <div className="flex flex-wrap items-center gap-x-4 gap-y-2 border border-warn/60 bg-warn/10 px-4 py-3">
      <span
        aria-hidden
        className={cx('size-2 shrink-0 rounded-full', running ? 'animate-pulse bg-warn motion-reduce:animate-none' : 'bg-muted')}
      />
      <span className="min-w-0 flex-1">
        <span className="block truncate text-sm">{running ? t.overview.deployingApp(d.app_name) : t.overview.queuedApp(d.app_name)}</span>
        <span className="block truncate text-xs text-muted">
          {[version, running ? t.overview.runningFor(duration(d.started_at, null)) : t.overview.queuedFor(timeAgo(d.created_at))]
            .filter(Boolean)
            .join(' · ')}
        </span>
      </span>
      <Link
        to="/projects/$projectId/apps/$appId"
        params={{ projectId: d.project_id, appId: d.app_id }}
        search={{ tab: 'deployments' }}
        className="inline-flex h-8 items-center border border-warn/60 px-3 text-sm hover:bg-warn hover:text-bg"
      >
        {t.overview.viewDeployment}
      </Link>
    </div>
  )
}

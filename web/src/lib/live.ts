import { useQueryClient, type QueryClient, type QueryKey } from '@tanstack/react-query'
import { useEffect } from 'react'
import { whileShown } from './shown'

/**
 * Live updates, over one connection for the tab (GET /api/changes, server-sent events). The
 * server announces which tables a write touched and the queries that read them refetch; host
 * and Docker metrics are pushed whole. Queries poll only while the connection is down. After
 * a break, or in a tab shown again, the server names the tables that changed meanwhile.
 */

// Which queries read each table. A key matches every query that starts with it.
const readers: Record<string, QueryKey[]> = {
  projects: [['projects'], ['apps'], ['databases'], ['routes'], ['command-search'], ['backups']],
  apps: [['apps'], ['projects'], ['backups'], ['routes'], ['command-search']],
  app_health_checks: [['apps']],
  deployments: [['deployments'], ['apps'], ['projects']],
  routes: [['routes'], ['projects'], ['apps'], ['command-search']],
  events: [['events'], ['apps']],
  db_instances: [['databases'], ['backups'], ['projects'], ['apps'], ['command-search']],
  db_operations: [['database-operations'], ['databases'], ['database-catalog'], ['database-backups'], ['backups']],
  db_backups: [['database-backups'], ['databases'], ['backups']],
  backup_policies: [['backup-policies'], ['databases'], ['backups']],
  volume_backups: [['apps'], ['backups']],
  db_databases: [['database-catalog'], ['databases']],
  db_users: [['database-catalog'], ['databases']],
  db_user_grants: [['database-catalog']],
  registries: [['registries'], ['command-search']],
  registry_tokens: [['registry']],
  git_sources: [['git-sources'], ['command-search']],
  git_webhooks: [['git-sources']],
  s3_connections: [['s3-connections'], ['command-search']],
  s3_access_keys: [['object-store', 'keys']],
  notification_channels: [['notifications']],
  alert_rules: [['notifications']],
  settings: [['settings'], ['registry']],
  api_tokens: [['tokens']],
  oauth_grants: [['oauth-grants']],
  sessions: [['auth', 'sessions']],
  cron_jobs: [['cron-jobs']],
  cron_job_runs: [['cron-jobs']],
  // A role or a choice of projects that changed: what this user sees may be all different.
  org_members: [['me'], ['users'], ['projects'], ['apps'], ['databases'], ['routes'], ['deployments'], ['events'], ['backups'], ['command-search']],
  member_projects: [['me'], ['users'], ['projects'], ['apps'], ['databases'], ['routes'], ['deployments'], ['events'], ['backups'], ['command-search']],
  user_invites: [['invites']],
}

type MetricsKind = 'host' | 'docker'
const metricsKeys: Record<MetricsKind, QueryKey> = { host: ['host', 'metrics'], docker: ['docker', 'metrics'] }
const kinds = Object.keys(metricsKeys) as MetricsKind[]

let client: QueryClient | null = null // set while the shell is up and the tab is shown
let source: EventSource | null = null
let carries = '' // the metrics the open stream was asked for
let connected = false
const pushed: Record<MetricsKind, boolean> = { host: false, docker: false }
let timer = 0
let attempts = 0
/** How far this tab has heard; the server says what changed since. */
let position = ''
/** The page's data may be older than the stream: refetch all of it once connected. */
let behind = false

const watchers: Record<MetricsKind, number> = { host: 0, docker: 0 }
const wanted = () => kinds.filter((k) => watchers[k] > 0)

function disconnect() {
  window.clearTimeout(timer)
  source?.close()
  source = null
  connected = pushed.host = pushed.docker = false
}

function connect() {
  disconnect()
  if (!client) return
  const queryClient = client
  const query = new URLSearchParams(wanted().map((k) => [k, '1']))
  carries = wanted().join()
  if (position) query.set('after', position)
  const stream = new EventSource(`/api/changes?${query}`)
  source = stream
  const heard = <T>(name: string, handle: (data: T) => void) =>
    stream.addEventListener(name, (e) => {
      const { data, lastEventId } = e as MessageEvent<string>
      if (lastEventId) position = lastEventId
      handle(JSON.parse(data) as T)
    })

  heard<{ missed: boolean }>('ready', ({ missed }) => {
    connected = true
    attempts = 0
    if (missed || behind) void queryClient.invalidateQueries()
    behind = false
  })
  heard<{ tables: string[] }>('change', ({ tables }) => {
    const keys = new Map<string, QueryKey>()
    for (const table of tables) for (const key of readers[table] ?? []) keys.set(JSON.stringify(key), key)
    for (const key of keys.values()) void queryClient.invalidateQueries({ queryKey: key })
  })
  for (const k of kinds) {
    heard(k, (sample) => {
      pushed[k] = true
      queryClient.setQueryData(metricsKeys[k], sample)
    })
  }
  heard('end', () => {
    // Signed out elsewhere: let the session check send the user to sign in.
    disconnect()
    void queryClient.invalidateQueries({ queryKey: ['me'] })
  })
  stream.onerror = () => {
    // Queries poll meanwhile. The browser retries by itself unless the server refused the
    // stream; then retry here, backing off up to a minute.
    const polled = kinds.filter((k) => pushed[k])
    connected = pushed.host = pushed.docker = false
    for (const k of polled) void queryClient.invalidateQueries({ queryKey: metricsKeys[k] })
    if (stream.readyState === EventSource.CLOSED) {
      timer = window.setTimeout(connect, Math.min(60_000, 2_000 * 2 ** attempts++))
    }
  }
}

/**
 * A refetchInterval that polls at `ms` only while the stream is down. Read each time a
 * query schedules its next fetch, so a dropped stream starts polling again after the next
 * fetch.
 */
export const poll = (ms: number) => (): number | false => (connected ? false : ms)

/** A refetchInterval for metrics: `ms` only while they are not pushed. */
export const metricsPoll = (kind: MetricsKind, ms: number) => (): number | false => (pushed[kind] ? false : ms)

/** Mounted once by the shell, for signed-in users. */
export function useLiveChanges() {
  const queryClient = useQueryClient()
  useEffect(() => {
    position = ''
    attempts = 0
    // A tab opened in the background has loaded its data long before it is looked at.
    behind = document.hidden
    return whileShown(
      () => { client = queryClient; connect() },
      () => { client = null; disconnect() },
    )
  }, [queryClient])
}

/** Receives `kind` metrics over the live connection while the calling component is mounted. */
export function useMetricsStream(kind: MetricsKind, enabled = true) {
  useEffect(() => {
    if (!enabled) return
    watchers[kind]++
    ask()
    return () => {
      watchers[kind]--
      ask()
    }
  }, [kind, enabled])
}

// The metrics asked for are part of the stream's address, so another set opens it again;
// `position` makes that lossless. Waits a moment: a page swaps several parts at once.
function ask() {
  window.setTimeout(() => {
    if (source && carries !== wanted().join()) connect()
  }, 50)
}

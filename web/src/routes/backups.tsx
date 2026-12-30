import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { toast } from '@yusufceng1z/ding-react'
import { useState, type ReactNode } from 'react'
import { AddStorage, WithStorage } from '../components/backup-storage'
import { PolicyEditor } from '../components/database-backup-policies'
import { DeletedInstanceBackups } from '../components/deleted-instance-backups'
import { Sheet, SheetActions } from '../components/sheet'
import { Badge, Button, ErrorNote, HelpTip, PageHeader, Panel, QueryState } from '../components/ui'
import { ApiError, api, s3ConnectionsQuery } from '../lib/api'
import { backupsQuery, panelBackupQuery, panelBackupResult, policyTime, type BackupResult, type DatabaseBackupState, type VolumeBackupState } from '../lib/backups'
import { submitDatabaseOperation } from '../lib/database-operations'
import { databasesQuery, engineLabel, type DatabaseInstance, type DatabaseOperation } from '../lib/databases'
import { dateTime, formatBytes, timeAgo } from '../lib/format'
import { useT } from '../lib/i18n'
import { useCan } from '../lib/roles'
import { OrphanContainers, PanelBackupSettings } from './settings-backup'

/** Everything that can be backed up: the panel, the database servers and the app volumes,
 * with the last result of each. Every role sees what its own pages already show it. */
export function BackupsPage() {
  const t = useT()
  const tb = t.backups
  const can = useCan()
  const all = useQuery(backupsQuery)
  const storage = useQuery(s3ConnectionsQuery)
  // The panel's own backup is the admins'; on a panel shared by teams, the server refuses it to theirs.
  const panel = useQuery({ ...panelBackupQuery, enabled: can.admin, retry: false })
  const [adding, setAdding] = useState(false)
  return (
    <div className="space-y-6">
      <PageHeader title={t.settingsBackup.title}
        subtitle={all.data && <Summary results={[...(panel.data ? [panelBackupResult(panel.data)] : []), ...all.data.databases, ...all.data.volumes]} />}
        actions={!!storage.data?.length && <Link to="/settings" search={{ tab: 'storage' }} className="text-sm text-accent hover:underline">{tb.manageStorage}</Link>} />
      {storage.data?.length === 0 && (
        <div className="flex flex-wrap items-center justify-between gap-3 border border-warn/40 bg-warn/10 px-4 py-3 text-sm">
          <span>{tb.noStorage}</span>
          {can.share && <Button type="button" onClick={() => setAdding(true)}>{tb.addStorage}</Button>}
        </div>
      )}
      <AddStorage open={adding} onOpenChange={setAdding} />
      {panel.data && <PanelBackupSettings />}
      {panel.error && !(panel.error instanceof ApiError && panel.error.status === 403) && <ErrorNote>{panel.error.message}</ErrorNote>}
      <QueryState loading={all.isPending} error={all.error} what={t.settingsBackup.backupsWhat} />
      {all.data && <>
        <Panel title={tb.databases}>
          {all.data.databases.length === 0
            ? <p className="px-4 py-6 text-center text-sm text-muted">{tb.noDatabases}</p>
            : <ul className="divide-y divide-line">{all.data.databases.map((d) => <DatabaseRow key={d.id} d={d} />)}</ul>}
        </Panel>
        <Panel title={<span className="flex items-center gap-2">{tb.volumes}<HelpTip label={tb.volumes}>{tb.volumesHint}</HelpTip></span>}>
          {all.data.volumes.length === 0
            ? <p className="px-4 py-6 text-center text-sm text-muted">{tb.noVolumes}</p>
            : <ul className="divide-y divide-line">{all.data.volumes.map((v) => <VolumeRow key={v.volume} v={v} />)}</ul>}
        </Panel>
        <p className="text-xs text-muted">{tb.notCovered}</p>
      </>}
      <DeletedInstanceBackups />
      {can.admin && <OrphanContainers />}
    </div>
  )
}

type State = { last: BackupResult | null; last_success: BackupResult | null }

/** One line on the whole page: what has no backup, then whose last backup failed. */
function Summary({ results }: { results: State[] }) {
  const t = useT().backups
  if (results.length === 0) return null
  const missing = results.filter((r) => !r.last_success).length
  const failing = results.filter((r) => r.last_success && r.last?.status === 'failed').length
  return (
    <span className="flex flex-wrap gap-x-4">
      <span className={missing ? 'text-warn' : undefined}>{missing ? t.missing(missing, results.length) : t.covered(results.length)}</span>
      {failing > 0 && <span className="text-danger">{t.failing(failing)}</span>}
    </span>
  )
}

/** The last result of one item: when, and a warning when there is nothing to restore. */
function Result({ last, last_success: good }: State) {
  const t = useT().backups
  return (
    <div className="min-w-0 space-y-1 text-xs">
      <div className="flex flex-wrap items-center gap-2">
        {!good && last?.status !== 'running' && <Badge tone="warn">{t.notBackedUp}</Badge>}
        {last?.status === 'running' && <Badge tone="warn">{t.running}</Badge>}
        {last?.status === 'failed' && <Badge tone="danger">{t.failed}</Badge>}
        {last && <span className={last.status === 'succeeded' ? 'text-fg' : 'text-muted'} title={dateTime(last.at)}>{timeAgo(last.at)}</span>}
        {last?.status === 'succeeded' && <span className="text-muted">{formatBytes(last.size)}</span>}
      </div>
      {good && last?.status !== 'succeeded' && <p className="text-muted" title={dateTime(good.at)}>{t.lastGood(timeAgo(good.at))}</p>}
    </div>
  )
}

/** Why it failed, across the whole row: these messages are long. */
function Failure({ children }: { children?: string }) {
  return children ? <p className="text-xs text-danger [overflow-wrap:anywhere] lg:col-span-full">{children}</p> : null
}

const row = 'grid gap-x-6 gap-y-3 px-4 py-3 lg:grid-cols-[minmax(0,1.1fr)_minmax(0,1.1fr)_minmax(0,1.2fr)_18rem] lg:items-center'

function DatabaseRow({ d }: { d: DatabaseBackupState }) {
  const t = useT()
  const tb = t.backups
  const can = useCan()
  const instance = useQuery(databasesQuery).data?.find((i) => i.id === d.id)
  const [scheduling, setScheduling] = useState(false)
  const active = d.policies.filter((p) => p.enabled)
  const ready = instance?.status === 'running' && instance.runtime === 'running' && instance.desired_state === 'running'
  const busy = d.last?.status === 'running'
  const run = (connection: string) => submitDatabaseOperation(
    () => api<{ operation: DatabaseOperation }>(`/databases/${d.id}/backups`, { method: 'POST', body: { scope: 'instance', s3_connection_id: connection } }),
    t.databases.operationRunning.backup(d.name))
  return (
    <li className={row}>
      <div className="min-w-0">
        <Link to="/databases/$databaseId" params={{ databaseId: d.id }} search={{ tab: 'backups' }} aria-label={tb.historyOf(d.name)} className="block truncate text-sm hover:text-accent hover:underline">{d.name}</Link>
        <span className="block truncate text-xs text-muted">{d.project_name} · {engineLabel(d.engine)}</span>
      </div>
      <Result last={d.last} last_success={d.last_success} />
      <div className="min-w-0 space-y-1 text-xs text-muted">
        {active.length === 0 ? <p>{d.policies.length ? t.databases.schedulePaused : tb.noSchedule}</p>
          : active.map((p) => <p key={p.id}>{policyTime(t, p)}{p.scope === 'database' && <> · {tb.only(p.database_name)}</>}</p>)}
      </div>
      <div className="flex flex-wrap gap-2 lg:justify-end">
        {can.write && d.policies.length === 0 && instance && <Button type="button" variant="ghost" onClick={() => setScheduling(true)}>{tb.schedule}</Button>}
        <BackUpNow name={d.name} disabled={!ready || busy} title={ready ? undefined : tb.startFirst} initial={d.policies[0]?.s3_connection_id} run={run} />
      </div>
      <Failure>{d.last?.error || active.find((p) => p.last_error)?.last_error}</Failure>
      {instance && <ScheduleSheet instance={instance} open={scheduling} onOpenChange={setScheduling} />}
    </li>
  )
}

function ScheduleSheet({ instance, open, onOpenChange }: { instance: DatabaseInstance; open: boolean; onOpenChange: (open: boolean) => void }) {
  const t = useT().databases
  return (
    <Sheet open={open} onOpenChange={onOpenChange} title={`${t.backupSchedule} · ${instance.name}`} description={t.scheduleHint}>
      {open && <PolicyEditor d={instance} busy={false} onDone={() => onOpenChange(false)} />}
    </Sheet>
  )
}

function VolumeRow({ v }: { v: VolumeBackupState }) {
  const tb = useT().backups
  const app = v.apps[0]
  return (
    <li className={row}>
      <div className="min-w-0">
        <code dir="ltr" className="block truncate text-sm rtl:text-end" title={v.volume}>{v.volume}</code>
        <span className="block text-xs text-muted">
          {v.apps.map((a, i) => <span key={a.id}>{i > 0 && ', '}<Link to="/projects/$projectId/apps/$appId" params={{ projectId: a.project_id, appId: a.id }} search={{ tab: 'settings', section: 'resources' }} className="hover:text-accent hover:underline">{a.project_name} · {a.name}</Link></span>)}
        </span>
      </div>
      <Result last={v.last} last_success={v.last_success} />
      <p className="text-xs text-muted">{tb.onDemand}</p>
      <div className="flex flex-wrap gap-2 lg:justify-end">
        <BackUpNow name={v.volume} disabled={v.last?.status === 'running'} initial={v.s3_connection_id}
          run={async (connection) => {
            await api(`/apps/${app.id}/volume-backups`, { method: 'POST', body: { volume: v.volume, s3_connection_id: connection } })
            toast.success(tb.started)
          }} />
      </div>
      <Failure>{v.last?.error}</Failure>
    </li>
  )
}

/** Starts a backup: at once with one S3 connection, else a sheet asks which, or for the first. */
function BackUpNow({ name, disabled, title, initial, run }: { name: string; disabled: boolean; title?: string; initial?: string; run: (connection: string) => Promise<unknown> }): ReactNode {
  const t = useT()
  const tb = t.backups
  const qc = useQueryClient()
  const storage = useQuery(s3ConnectionsQuery).data
  const can = useCan()
  const [open, setOpen] = useState(false)
  const start = useMutation({
    mutationFn: run,
    onSuccess: () => setOpen(false),
    onError: (e) => { if (!open) toast.error(e.message) },
    onSettled: () => { void qc.invalidateQueries({ queryKey: backupsQuery.queryKey }) },
  })
  if (!can.write) return null
  return <>
    <Button type="button" variant="ghost" title={title} aria-label={`${tb.backUp}: ${name}`} disabled={disabled || start.isPending || !storage}
      onClick={() => { start.reset(); if (storage?.length === 1) start.mutate(storage[0].id); else setOpen(true) }}>
      {start.isPending ? t.common.working : tb.backUp}
    </Button>
    <Sheet open={open} onOpenChange={setOpen} title={`${tb.backUp} · ${name}`}>
      {open && (
        <WithStorage initial={initial} onCancel={() => setOpen(false)}>
          {(connection, picker) => (
            <form className="space-y-5 p-5" onSubmit={(e) => { e.preventDefault(); start.mutate(connection) }}>
              {picker}
              {start.error && <ErrorNote>{start.error.message}</ErrorNote>}
              <SheetActions>
                <Button type="submit" disabled={start.isPending}>{start.isPending ? t.common.working : tb.backUp}</Button>
                <Button type="button" variant="ghost" onClick={() => setOpen(false)}>{t.common.cancel}</Button>
              </SheetActions>
            </form>
          )}
        </WithStorage>
      )}
    </Sheet>
  </>
}

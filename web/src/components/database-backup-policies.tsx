import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState, type ReactNode } from 'react'
import { api, s3ConnectionsQuery } from '../lib/api'
import { WHOLE_INSTANCE, databaseCatalogQuery, type DatabaseInstance } from '../lib/databases'
import { useT } from '../lib/i18n'
import { backupsQuery, cronOnMyClock, policyTime, type BackupFrequency as Frequency, type BackupPolicy } from '../lib/backups'
import { dateTime, utcOnMyClock } from '../lib/format'
import { DatabaseSelect } from '../routes/databases'
import { WithStorage } from './backup-storage'
import { Sheet, SheetActions } from './sheet'
import { Badge, Button, Empty, ErrorNote, Field, Panel, QueryState } from './ui'
import { poll } from '../lib/live'
import { useCan } from '../lib/roles'

type Policy = BackupPolicy
export function DatabaseBackupPolicies({ d, busy }: { d: DatabaseInstance; busy: boolean }) {
  const all = useT()
  const t = all.databases
  const can = useCan()
  const policies = useQuery({ queryKey: ['backup-policies', d.id], queryFn: () => api<Policy[]>(`/databases/${d.id}/backup-policies`), refetchInterval: poll(5000) })
  const storage = useQuery(s3ConnectionsQuery)
  const [editing, setEditing] = useState<Policy | 'new' | null>(null)
  return <>
    <Panel title={t.backupSchedule} actions={can.write && <Button variant="ghost" disabled={busy} onClick={() => setEditing('new')}>{t.configureSchedule}</Button>}>
      <QueryState loading={policies.isPending} error={policies.error} what={t.backupSchedule} />
      {!policies.isPending && policies.data?.length === 0 && <Empty title={t.noSchedules} />}
      <ul className="divide-y divide-line">{policies.data?.map((p) => <li key={p.id} className="flex flex-wrap items-start justify-between gap-3 p-4">
        <div className="min-w-0 space-y-1"><div className="flex items-center gap-2 text-sm">{p.scope === 'instance' ? <span>{t.wholeInstanceShort}</span> : <code>{p.database_name}</code>}<Badge tone="muted">{p.enabled ? t.scheduleEnabled : t.schedulePaused}</Badge></div>
          <p className="text-xs text-muted">{policyTime(all, p)} · {t.retentionCount}: {p.keep_count}</p>
          <p className="text-xs text-muted">{storage.data?.find((s) => s.id === p.s3_connection_id)?.name ?? t.backupStorage}{p.enabled && ` · ${t.nextBackup}: ${dateTime(p.next_run_at)}`}</p>
          {p.last_error && <p className="max-w-xl text-xs text-danger">{p.last_error}</p>}
        </div>
        {can.write && <Button variant="ghost" disabled={busy} onClick={() => setEditing(p)}>{t.configureSchedule}</Button>}
      </li>)}</ul>
    </Panel>
    <Sheet open={editing !== null} onOpenChange={(open) => { if (!open) setEditing(null) }} title={t.backupSchedule} description={t.scheduleHint}>
      {editing !== null && <PolicyEditor key={editing === 'new' ? 'new' : editing.id} d={d} busy={busy} policy={editing === 'new' ? undefined : editing} onDone={() => setEditing(null)} />}
    </Sheet>
  </>
}
type PolicyEditorProps = { d: DatabaseInstance; busy: boolean; policy?: Policy; onDone: () => void }

/** A schedule, new or not; it asks for an S3 connection first when there is none. */
export function PolicyEditor(props: PolicyEditorProps) {
  return <WithStorage initial={props.policy?.s3_connection_id} onCancel={props.onDone}>
    {(connection, picker) => <PolicyForm {...props} connection={connection} picker={picker} />}
  </WithStorage>
}

function PolicyForm({ d, busy, policy, onDone, connection: selectedStorage, picker }: PolicyEditorProps & { connection: string; picker: ReactNode }) {
  const all = useT()
  const t = all.databases
  const qc = useQueryClient()
  const catalog = useQuery({ ...databaseCatalogQuery(d.id), enabled: d.runtime === 'running' })
  const [database, setDatabase] = useState(policy ? (policy.scope === 'instance' ? WHOLE_INSTANCE : policy.database_name) : WHOLE_INSTANCE)
  const [enabled, setEnabled] = useState(policy?.enabled ?? true)
  const [frequency, setFrequency] = useState<Frequency>(policy?.frequency ?? 'daily')
  const [cron, setCron] = useState(policy?.cron || '0 2 * * *')
  const [time, setTime] = useState(policy ? `${String(policy.hour).padStart(2, '0')}:${String(policy.minute).padStart(2, '0')}` : '02:00')
  const [weekday, setWeekday] = useState(policy?.weekday ?? 0)
  const [keep, setKeep] = useState(policy?.keep_count ?? 7)
  const save = useMutation({ mutationFn: () => api(`/databases/${d.id}/backup-policies`, { method: 'PUT', body: { database: database === WHOLE_INSTANCE ? '' : database, scope: database === WHOLE_INSTANCE ? 'instance' : 'database', s3_connection_id: selectedStorage, enabled, frequency, hour: Number(time.split(':')[0]), minute: Number(time.split(':')[1]), weekday, keep_count: keep, cron: frequency === 'cron' ? cron : '' } }), onSuccess: () => { qc.invalidateQueries({ queryKey: ['backup-policies', d.id] }); qc.invalidateQueries({ queryKey: backupsQuery.queryKey }); onDone() } })
  const names = Array.from(new Set([d.database_name, ...(policy?.database_name ? [policy.database_name] : []), ...(catalog.data?.databases.map((db) => db.name) ?? [])]))
  const mine = frequency === 'cron' ? cronOnMyClock(cron) : time ? utcOnMyClock(Number(time.split(':')[0]), Number(time.split(':')[1]), frequency === 'weekly' ? weekday : undefined) : ''
  return <form className="space-y-5 p-5" onSubmit={(e) => { e.preventDefault(); save.mutate() }}>
    <DatabaseSelect label={t.backupTarget} value={database} onChange={setDatabase}><option value={WHOLE_INSTANCE}>{t.wholeInstance}</option>{names.map((name) => <option key={name} value={name}>{name}</option>)}</DatabaseSelect>
    {picker}
    <label className="flex items-center gap-2 text-sm"><input type="checkbox" checked={enabled} onChange={(e) => setEnabled(e.target.checked)} />{t.scheduleEnabled}</label>
    <DatabaseSelect label={t.backupSchedule} value={frequency} onChange={(v) => setFrequency(v as Frequency)}><option value="daily">{t.scheduleDaily}</option><option value="weekly">{t.scheduleWeekly}</option><option value="cron">{t.scheduleCron}</option></DatabaseSelect>
    {frequency === 'weekly' && <DatabaseSelect label={t.scheduleDay} value={String(weekday)} onChange={(v) => setWeekday(Number(v))}>{t.scheduleWeekdays.split('|').map((day, i) => <option key={i} value={i}>{day}</option>)}</DatabaseSelect>}
    {frequency === 'cron'
      ? <Field name="backup-cron" dir="ltr" required label={t.cronExpression} hint={t.cronHint} value={cron} onChange={(e) => setCron(e.target.value)} spellCheck={false} autoComplete="off" />
      : <Field name="backup-time" type="time" required label={t.scheduleTime} value={time} onChange={(e) => setTime(e.target.value)} />}
    {mine && <p className="-mt-3 text-xs text-muted">= {all.backups.yourTime(mine)}</p>}
    <Field name="backup-retention" type="number" min={1} max={365} required label={t.retentionCount} value={keep} onChange={(e) => setKeep(Number(e.target.value))} />
    <p className="text-xs leading-relaxed text-muted">{t.retentionHint}</p>
    {save.error && <ErrorNote>{save.error.message}</ErrorNote>}
    <SheetActions><Button disabled={busy || save.isPending || !selectedStorage}>{t.saveSchedule}</Button></SheetActions>
  </form>
}

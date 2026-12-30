import { api } from './api'
import { utcOnMyClock } from './format'
import type { Messages } from '../i18n'
import { poll } from './live'

export type BackupFrequency = 'daily' | 'weekly' | 'cron'
export type BackupPolicy = { id: string; database_name: string; s3_connection_id: string; enabled: boolean; frequency: BackupFrequency; cron: string; scope: 'database' | 'instance'; hour: number; minute: number; weekday: number; keep_count: number; next_run_at: string; last_error: string; last_operation_id: string }
export type BackupResult = { status: 'running' | 'succeeded' | 'failed'; error: string; at: string; size: number }
export type DatabaseBackupState = {
  id: string; name: string; engine: string; project_id: string; project_name: string
  policies: BackupPolicy[]; last: BackupResult | null; last_success: BackupResult | null
}
export type VolumeBackupState = {
  volume: string; apps: { id: string; name: string; project_id: string; project_name: string }[]
  s3_connection_id: string; last: BackupResult | null; last_success: BackupResult | null
}

/** Every database server and app volume of the team, with its last backup. */
export const backupsQuery = {
  queryKey: ['backups'] as const,
  queryFn: () => api<{ databases: DatabaseBackupState[]; volumes: VolumeBackupState[] }>('/backups'),
  refetchInterval: poll(5000),
}

/** "02:00 UTC (04:00 your time)": schedules are stored in UTC, everything else is shown in local time. */
export function utcTime(t: Messages, hour: number, minute: number, weekday?: number): string {
  const mine = utcOnMyClock(hour, minute, weekday)
  return `${String(hour).padStart(2, '0')}:${String(minute).padStart(2, '0')} UTC${mine && ` (${t.backups.yourTime(mine)})`}`
}

/** When a cron expression that names one time of the day or week runs, on the reader's clock; '' for any other. */
export function cronOnMyClock(cron: string): string {
  const m = /^(\d{1,2}) (\d{1,2}) \* \* (\*|[0-6])$/.exec(cron.trim())
  if (!m || Number(m[1]) > 59 || Number(m[2]) > 23) return ''
  return utcOnMyClock(Number(m[2]), Number(m[1]), m[3] === '*' ? undefined : Number(m[3]))
}

/** When a database schedule runs: "Daily · 02:00 UTC (04:00 your time)". */
export function policyTime(t: Messages, p: BackupPolicy): string {
  const td = t.databases
  if (p.frequency === 'cron') return `${td.scheduleCron} · ${p.cron} UTC`
  if (p.frequency === 'daily') return `${td.scheduleDaily} · ${utcTime(t, p.hour, p.minute)}`
  return `${td.scheduleWeekly} · ${td.scheduleWeekdays.split('|')[p.weekday]} ${utcTime(t, p.hour, p.minute, p.weekday)}`
}

type PanelBackupStatus = { last_run_at: string | null; last_success_at: string | null; last_error: string; last_key: string; last_size: number }
export type PanelBackup = {
  enabled: boolean
  s3_connection_id: string
  schedule: string
  keep: number
  has_passphrase: boolean
  configured: boolean
  next_run_at: string | null
  status: PanelBackupStatus
  running: boolean
}

export const panelBackupQuery = { queryKey: ['settings', 'panel-backup'] as const, queryFn: () => api<PanelBackup>('/settings/panel-backup') }

/** The panel's backup as one item of the Backup page's summary. */
export function panelBackupResult({ configured, running, status: s }: PanelBackup): { last: BackupResult | null; last_success: BackupResult | null } {
  const good = configured && s.last_success_at ? { status: 'succeeded' as const, error: '', at: s.last_success_at, size: s.last_size } : null
  if (running) return { last: { status: 'running', error: '', at: s.last_run_at ?? '', size: 0 }, last_success: good }
  return { last: s.last_error && s.last_run_at !== s.last_success_at ? { status: 'failed', error: s.last_error, at: s.last_run_at ?? '', size: 0 } : good, last_success: good }
}

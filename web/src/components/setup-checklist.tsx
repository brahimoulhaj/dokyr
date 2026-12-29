import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { toast } from '@yusufceng1z/ding-react'
import type { ReactNode } from 'react'
import { api, onboardingQuery, panelSettingsQuery, registriesQuery, registrySettingsQuery, s3ConnectionsQuery } from '../lib/api'
import { useT } from '../lib/i18n'
import { useCan } from '../lib/roles'
import { panelBackupQuery } from '../routes/settings-backup'
import { channelsQuery, rulesQuery } from '../routes/settings-notifications'
import { cx, Panel } from './ui'

/** Shows or hides the checklist, for every admin of the panel. */
export function useChecklist() {
  const t = useT()
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: (shown: boolean) => api<void>('/onboarding/checklist', { method: 'PUT', body: { shown } }),
    onSuccess: (_, shown) => {
      queryClient.setQueryData(onboardingQuery.queryKey, { completed: true, checklist: shown })
      if (!shown) toast.success(t.setupList.hidden)
    },
    onError: (e) => { toast.error(e.message) },
  })
}

/**
 * What a new panel still lacks, on the Overview until someone dismisses it. The panel's own
 * backup comes first and stands out: it is the one thing that cannot be made up for later.
 */
export function SetupChecklist() {
  const can = useCan()
  const shown = useQuery({ ...onboardingQuery, enabled: can.platformAdmin }).data?.checklist
  return can.platformAdmin && shown ? <Checklist /> : null
}

function Checklist() {
  const t = useT().setupList
  const toggle = useChecklist()
  const backup = useQuery(panelBackupQuery).data
  const connections = useQuery(s3ConnectionsQuery).data
  const panel = useQuery(panelSettingsQuery).data
  const channels = useQuery(channelsQuery).data
  const rules = useQuery(rulesQuery).data
  const registries = useQuery(registriesQuery).data
  const builtin = useQuery({ ...registrySettingsQuery, retry: false }).data // 503 without one
  // Drawn once everything is known, so a step that is done never shows as missing.
  if (!backup || !connections || !panel || !channels || !rules || !registries) return null
  const steps = [!!backup.configured, !!panel.domain, channels.length > 0 && rules.length > 0, registries.length > 0 || !!builtin?.enabled]
  const link = 'text-sm text-accent hover:underline'
  return (
    <Panel title={<>{t.title} <span className="ms-1 tabular-nums" dir="ltr">{steps.filter(Boolean).length}/{steps.length}</span></>} actions={
      <button type="button" className="text-xs text-muted hover:text-fg" disabled={toggle.isPending} onClick={() => toggle.mutate(false)}>{t.dismiss}</button>
    }>
      <ul className="divide-y divide-line">
        <Step done={steps[0]} important title={t.backup} hint={connections.length ? t.backupHint : t.backupNeedsS3}>
          {connections.length
            ? <Link to="/backups" className={link}>{t.backupAction}</Link>
            : <Link to="/settings" search={{ tab: 'storage' }} className={link}>{t.s3Action}</Link>}
        </Step>
        <Step done={steps[1]} title={t.domain} hint={t.domainHint}><Link to="/settings" search={{ tab: 'general' }} className={link}>{t.domainAction}</Link></Step>
        <Step done={steps[2]} title={t.notifications} hint={t.notificationsHint}><Link to="/settings" search={{ tab: 'notifications' }} className={link}>{t.notificationsAction}</Link></Step>
        <Step done={steps[3]} title={t.registry} hint={t.registryHint}><Link to="/registry" className={link}>{t.registryAction}</Link></Step>
      </ul>
    </Panel>
  )
}

function Step({ done, important, title, hint, children }: { done: boolean; important?: boolean; title: string; hint: string; children: ReactNode }) {
  const t = useT().setupList
  const missing = important && !done
  return (
    <li className={cx('flex flex-wrap items-center gap-x-4 gap-y-1 px-4 py-2.5', missing && 'bg-warn/10')}>
      <span aria-hidden className={cx('flex size-4 shrink-0 items-center justify-center border text-[10px]', done ? 'border-accent text-accent' : missing ? 'border-warn text-warn' : 'border-line-strong')}>{done ? '✓' : missing ? '!' : ''}</span>
      <div className="min-w-0 flex-1 basis-52">
        <p className={cx('text-sm', done && 'text-muted')}>{title}{done && <span className="sr-only"> ({t.done})</span>}</p>
        {!done && <p className="text-xs text-muted">{hint}</p>}
      </div>
      {!done && children}
    </li>
  )
}

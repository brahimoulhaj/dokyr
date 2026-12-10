import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useState, type FormEvent } from 'react'
import { api, appQuery, type App } from '../lib/api'
import { useT } from '../lib/i18n'
import { useCan } from '../lib/roles'
import { mailServerQuery } from '../routes/mail'
import { Button, ConfirmButton, ErrorNote, Field, Panel } from './ui'

type AppMail = { connected: boolean; account?: { address: string; domain_id: string; local_part: string }; variables: string[] }
type MailDomain = { id: string; name: string; forward_only?: boolean; pending?: boolean }

/** Settings → Environment: the address the app sends mail from, on the panel's mail server. */
export function AppMailPanel({ app }: { app: App }) {
  const t = useT()
  const tm = t.mail
  const can = useCan()
  const qc = useQueryClient()
  const server = useQuery(mailServerQuery)
  const ready = server.data?.enabled && server.data.status === 'ready'
  // Forward-only domains have no mailboxes to send from.
  const domains = useQuery({ queryKey: ['mail', 'domains'], queryFn: () => api<MailDomain[]>('/mail/domains'), enabled: !!ready,
    select: (list) => list.filter((d) => !d.forward_only && !d.pending) })
  const key = ['apps', app.id, 'mail'] as const
  const mail = useQuery({ queryKey: key, queryFn: () => api<AppMail>(`/apps/${app.id}/mail`), enabled: !!ready })
  const [domainID, setDomainID] = useState('')
  const [localPart, setLocalPart] = useState('noreply')
  const [fromName, setFromName] = useState(app.name)
  const done = (next?: AppMail) => {
    if (next) qc.setQueryData(key, next)
    else void qc.invalidateQueries({ queryKey: key })
    void qc.invalidateQueries({ queryKey: appQuery(app.id).queryKey })
    void qc.invalidateQueries({ queryKey: ['mail'] })
  }
  const connect = useMutation({
    mutationFn: (body: { domain_id: string; local_part: string; from_name: string }) =>
      api<AppMail>(`/apps/${app.id}/mail`, { method: 'PUT', body }),
    onSuccess: done,
  })
  const disconnect = useMutation({
    mutationFn: () => api<void>(`/apps/${app.id}/mail`, { method: 'DELETE' }),
    onSuccess: () => done(),
  })

  if (!server.data) return null
  const noDomains = domains.data && domains.data.length === 0
  const selected = domainID || domains.data?.[0]?.id || ''

  function submit(e: FormEvent) {
    e.preventDefault()
    connect.mutate({ domain_id: selected, local_part: localPart.trim(), from_name: fromName.trim() })
  }

  return (
    <Panel title={tm.appTitle}>
      <div className="space-y-4 p-4">
        <p className="text-xs text-muted">{tm.appIntro}</p>
        {!ready || noDomains ? (
          <p className="text-sm">
            {!ready ? tm.appNoServer : tm.appNoDomain}{' '}
            <Link to="/mail" className="text-accent hover:underline">{tm.openMail}</Link>
          </p>
        ) : mail.data?.connected && mail.data.account ? (
          <div className="space-y-3">
            <p className="text-sm">{tm.connected(mail.data.account.address)}</p>
            {connect.isSuccess && <p className="text-xs text-warn">{tm.redeploy}</p>}
            {can.remove && (
              <div className="flex flex-wrap gap-2">
                <ConfirmButton variant="ghost" label={tm.reconnect} confirm={tm.yesReconnect} pending={connect.isPending}
                  onConfirm={() => connect.mutate({ domain_id: mail.data!.account!.domain_id, local_part: mail.data!.account!.local_part, from_name: senderName(app) })} />
                <ConfirmButton label={tm.disconnect} confirm={tm.yesDisconnect} pending={disconnect.isPending} onConfirm={() => disconnect.mutate()} />
              </div>
            )}
          </div>
        ) : domains.data && (
          <form onSubmit={submit} className="space-y-4">
            <div>
              <label htmlFor="app-mail-local" className="mb-1 block text-xs text-muted">{tm.sendAs}</label>
              <div dir="ltr" className="flex flex-wrap items-center gap-2">
                <input id="app-mail-local" value={localPart} onChange={(e) => setLocalPart(e.target.value.toLowerCase())} spellCheck={false}
                  className="h-9 w-40 border border-line bg-bg px-3 text-sm outline-none focus:border-accent" />
                <span className="text-sm text-muted">@</span>
                <select value={selected} onChange={(e) => setDomainID(e.target.value)} aria-label={tm.domainName}
                  className="h-9 border border-line bg-bg px-2 text-sm outline-none focus:border-accent">
                  {domains.data.map((d) => <option key={d.id} value={d.id}>{d.name}</option>)}
                </select>
              </div>
            </div>
            <Field name="app-mail-from" label={tm.fromName} hint={tm.fromNameHint} maxLength={100} value={fromName} onChange={(e) => setFromName(e.target.value)} />
            <Button type="submit" disabled={!selected || !localPart.trim() || connect.isPending}>{connect.isPending ? t.common.working : tm.connectApp}</Button>
          </form>
        )}
        {(connect.error || disconnect.error || mail.error) && <ErrorNote>{(connect.error ?? disconnect.error ?? mail.error)?.message}</ErrorNote>}
      </div>
    </Panel>
  )
}

/** The name of the SMTP_FROM the app has ("Shop <noreply@shop.ma>"), kept on a new password. */
function senderName(app: App) {
  const m = /^(.+?)\s*<[^>]+>$/.exec(app.environment.SMTP_FROM ?? '')
  return m ? m[1] : ''
}

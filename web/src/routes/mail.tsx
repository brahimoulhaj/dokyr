import { toast } from '@yusufceng1z/ding-react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useNavigate, useSearch } from '@tanstack/react-router'
import { useState, type FormEvent, type ReactNode } from 'react'
import { ConfirmModal } from '../components/confirm-dialog'
import { Failure } from '../components/failure'
import { MailOperationLog, mailOperationQuery, watchMailOperation } from '../components/mail-operation'
import { Sheet, SheetActions } from '../components/sheet'
import { Badge, Button, CheckOption, ConfirmButton, cx, Empty, ErrorNote, Field, PageHeader, Panel, QueryState } from '../components/ui'
import { api, type Cause } from '../lib/api'
import { useT } from '../lib/i18n'
import { poll } from '../lib/live'
import { useCan } from '../lib/roles'

export type MailServer = {
  enabled: boolean
  status: '' | 'installing' | 'ready' | 'failed'
  state: string
  hostname: string
  suggested_hostname?: string
  last_error?: string
  cause?: Cause
  ports: number[]
  internal_host: string
  webmail: boolean
  webmail_url?: string
  webmail_state?: string
  relay?: MailRelay
  hourly_limit: number
}
type MailRelay = { host: string; port: number; tls: boolean; username?: string; has_password: boolean }
type MailDomain = { dns_warning?: string; id: string; name: string; accounts: number; forwards: number; forward_only: boolean; pending: boolean; catch_all: string; created_at: string; verified_at?: string }
type MailRecord = {
  name: string
  type: string
  value: string
  priority?: number
  purpose: string
  required: boolean
  status?: 'ok' | 'missing' | 'different'
  found?: string[]
}
type MailDomainDetail = MailDomain & { records: MailRecord[] }
type MailAccount = {
  id: string
  domain_id: string
  local_part: string
  address: string
  display_name: string
  quota_mb: number
  aliases: string[]
  used_mb?: number
  password?: string
}
type MailForward = { id: string; domain_id: string; local_part: string; address: string; to: string[] }

export const mailTabs = ['domains', 'queue', 'server'] as const
export type MailTab = (typeof mailTabs)[number]
export const domainViews = ['mailboxes', 'forwards', 'dns', 'settings'] as const
export type DomainView = (typeof domainViews)[number]
type MailSearch = { tab?: MailTab; domain?: string; view?: DomainView }

export const mailServerQuery = { queryKey: ['mail', 'server'] as const, queryFn: () => api<MailServer>('/mail/server') }
const domainsKey = ['mail', 'domains'] as const

export function MailPage() {
  const t = useT()
  const tm = t.mail
  const can = useCan()
  const search = useSearch({ strict: false }) as MailSearch
  const server = useQuery({
    ...mailServerQuery,
    refetchInterval: (q) => {
      const d = q.state.data
      return d?.enabled && (d.status !== 'ready' || (d.webmail && d.webmail_state !== 'running')) ? poll(3000)() : false
    },
  })
  const operation = useQuery({
    ...mailOperationQuery,
    enabled: can.mailOperations,
    refetchInterval: (q) => mailOperationQuery.refetchInterval(q) || 5000,
  }).data
  const turningOff = can.mailOperations && operation?.running && operation.action === 'disable'
  const [installing, setInstalling] = useState(false)
  const data = server.data
  const tabs = mailTabs.filter((name) => name !== 'queue' || can.admin)
  const tab: MailTab = tabs.includes(search.tab as MailTab) ? (search.tab as MailTab) : 'domains'
  const tabLabel: Record<MailTab, string> = { domains: tm.tabDomains, queue: tm.tabQueue, server: tm.tabServer }

  return (
    <div className="space-y-6">
      <PageHeader
        title={tm.title}
        subtitle={tm.intro}
        actions={data?.enabled && data.status === 'ready' && data.webmail && data.webmail_url && (
          <a href={data.webmail_url} target="_blank" rel="noreferrer"
            className="inline-flex h-9 items-center border border-line px-3 text-sm hover:border-accent">{tm.openWebmail}</a>
        )}
      />
      {!data ? (
        <QueryState loading={server.isPending} error={server.error} what={tm.what} />
      ) : !data.enabled ? (
        <>
          <Panel>
            {turningOff ? (
              <Empty title={tm.turningOff}>
                <p className="text-sm text-muted">{tm.turningOffHint}</p>
              </Empty>
            ) : (
              <Empty title={tm.notInstalled}>
                <p className="mx-auto max-w-prose text-sm text-muted">{tm.notInstalledHint}</p>
                {can.serverOwner
                  ? <Button type="button" className="mt-4" onClick={() => setInstalling(true)}>{tm.install}</Button>
                  : <p className="mt-3 text-xs text-muted">{tm.onlyAdmins}</p>}
              </Empty>
            )}
          </Panel>
          {can.mailOperations && <MailOperationLog key={operation?.id} open={turningOff} />}
        </>
      ) : data.status !== 'ready' ? (
        <>
          <Panel>
            <Empty title={data.status === 'failed' ? tm.failed : tm.installing}>
              <div className="text-sm text-muted">{data.last_error ? <Failure error={data.last_error} cause={data.cause} /> : tm.installingHint}</div>
            </Empty>
          </Panel>
          {can.mailOperations && <MailOperationLog key={operation?.id} open />}
        </>
      ) : (
        <>
          <TabBar<MailTab>
            label={tm.title}
            items={tabs.map((name) => ({ name, label: tabLabel[name] }))}
            current={tab}
            search={(name) => ({ tab: name === 'domains' ? undefined : name })}
          />
          {tab === 'server' ? <ServerTab server={data} /> : tab === 'queue' ? <QueueTab /> : <DomainsTab />}
        </>
      )}
      <Sheet open={installing} onOpenChange={setInstalling} title={tm.installTitle} description={tm.installDescription}>
        {installing && data && <InstallForm server={data} onDone={() => setInstalling(false)} />}
      </Sheet>
    </div>
  )
}

/** Tabs that live in the address (?tab= or ?view=), underlined like Settings. */
function TabBar<T extends string>(props: { label: string; items: { name: T; label: string }[]; current: T; search: (name: T) => MailSearch }) {
  const navigate = useNavigate()
  const search = useSearch({ strict: false }) as MailSearch
  return (
    <nav className="flex gap-1 overflow-x-auto overflow-y-hidden border-b border-line" aria-label={props.label}>
      {props.items.map((it) => (
        <button
          key={it.name}
          type="button"
          onClick={() => navigate({ to: '/mail', search: { ...search, ...props.search(it.name) } })}
          className={cx('border-b-2 px-3 py-1.5 text-sm whitespace-nowrap', it.name === props.current ? 'border-accent text-fg' : 'border-transparent text-muted hover:text-fg')}
          aria-current={it.name === props.current ? 'page' : undefined}
        >
          {it.label}
        </button>
      ))}
    </nav>
  )
}

function InstallForm({ server, onDone }: { server: MailServer; onDone: () => void }) {
  const t = useT()
  const tm = t.mail
  const qc = useQueryClient()
  const [hostname, setHostname] = useState(server.hostname || server.suggested_hostname || '')
  const [webmail, setWebmail] = useState(true)
  const install = useMutation({
    mutationFn: () => api<MailServer>('/mail/server', { method: 'PUT', body: { enabled: true, hostname: hostname.trim(), webmail } }),
    onSuccess: (next) => {
      qc.setQueryData(mailServerQuery.queryKey, next)
      watchMailOperation(qc)
      onDone()
    },
  })
  function submit(e: FormEvent) {
    e.preventDefault()
    install.mutate()
  }
  return (
    <form onSubmit={submit} className="space-y-5 p-5">
      <Field name="mail-hostname" dir="ltr" label={tm.hostname} hint={tm.hostnameHint} placeholder="mail.example.com" required
        value={hostname} onChange={(e) => setHostname(e.target.value)} autoComplete="off" spellCheck={false} disabled={!!server.hostname && server.status !== ''} />
      <CheckOption checked={webmail} onChange={setWebmail} label={tm.installWebmail} hint={tm.webmailHint} />
      {install.error && <ErrorNote>{install.error.message}</ErrorNote>}
      <SheetActions>
        <Button type="submit" disabled={!hostname.trim() || install.isPending}>{install.isPending ? t.common.working : tm.install}</Button>
        <Button type="button" variant="ghost" onClick={onDone}>{t.common.cancel}</Button>
      </SheetActions>
    </form>
  )
}

// ---- Server tab

function ServerTab({ server }: { server: MailServer }) {
  const t = useT()
  const tm = t.mail
  const can = useCan()
  const qc = useQueryClient()
  const [confirmOff, setConfirmOff] = useState(false)
  const put = useMutation({
    mutationFn: (body: { enabled: boolean; webmail?: boolean }) => api<MailServer>('/mail/server', { method: 'PUT', body }),
    onSuccess: (next, body) => {
      qc.setQueryData(mailServerQuery.queryKey, next)
      if (!body.enabled) watchMailOperation(qc)
    },
  })
  return (
    <>
      <Panel title={tm.server}>
        <dl className="grid gap-x-6 gap-y-3 p-4 text-sm sm:grid-cols-3">
          <Info label={tm.hostname}><code dir="ltr">{server.hostname}</code> <Badge>{tm.ready}</Badge></Info>
          <Info label={tm.internalHost}><code dir="ltr">{server.internal_host}:587</code></Info>
          <Info label="Ports"><code dir="ltr">{server.ports.join(', ')}</code></Info>
        </dl>
        <p className="border-t border-line px-4 py-3 text-xs text-muted">{tm.ptrHint(server.hostname)}</p>
      </Panel>

      <Panel title={tm.webmail}>
        <div className="space-y-3 p-4 text-sm">
          <p className="text-xs text-muted">{tm.webmailHint}</p>
          <CheckOption checked={server.webmail} disabled={!can.serverOwner || put.isPending} label={tm.webmailOn}
            onChange={(on) => put.mutate({ enabled: true, webmail: on })} />
          {server.webmail && server.webmail_url && (
            <p>
              <span className="text-muted">{tm.webmailAt} </span>
              <a href={server.webmail_url} target="_blank" rel="noreferrer" dir="ltr" className="text-accent hover:underline">{server.webmail_url}</a>
              {server.webmail_state && <span className="ms-2"><Badge tone={server.webmail_state === 'running' ? 'accent' : 'muted'}>{tm.webmailState(server.webmail_state)}</Badge></span>}
            </p>
          )}
        </div>
      </Panel>

      <RelayPanel server={server} />

      <LimitPanel server={server} />

      <Panel title={tm.connect}>
        <div className="space-y-2 p-4 text-sm">
          <p className="text-xs text-muted">{tm.connectHint}</p>
          <p><span className="text-muted">{tm.incoming}:</span> <code dir="ltr">{server.hostname}:993 SSL/TLS</code></p>
          <p><span className="text-muted">{tm.outgoing}:</span> <code dir="ltr">{server.hostname}:465 SSL/TLS · 587 STARTTLS</code></p>
          <p className="text-xs text-muted">{tm.username}</p>
        </div>
      </Panel>

      {can.mailOperations && <MailOperationLog />}

      {can.serverOwner && (
        <Panel title={tm.dangerZone}>
          <div className="flex flex-wrap items-center justify-between gap-3 p-4">
            <p className="max-w-prose text-xs text-muted">{tm.turnOffHint}</p>
            <Button type="button" variant="danger" disabled={put.isPending} onClick={() => setConfirmOff(true)}>{tm.turnOff}</Button>
          </div>
        </Panel>
      )}
      {put.error && <ErrorNote>{put.error.message}</ErrorNote>}
      <ConfirmModal open={confirmOff} onOpenChange={setConfirmOff} title={tm.turnOffTitle} message={tm.turnOffMessage}
        confirm={tm.turnOff} onConfirm={() => { setConfirmOff(false); put.mutate({ enabled: false }) }} />
    </>
  )
}

// Providers whose SMTP relay most people use; "other" is any SMTP server.
const relayProviders = [
  { id: 'brevo', label: 'Brevo', host: 'smtp-relay.brevo.com', port: 587 },
  { id: 'ses', label: 'Amazon SES', host: 'email-smtp.eu-west-1.amazonaws.com', port: 587 },
  { id: 'mailgun', label: 'Mailgun', host: 'smtp.mailgun.org', port: 587 },
  { id: 'other', label: '', host: '', port: 587 },
] as const

function RelayPanel({ server }: { server: MailServer }) {
  const t = useT()
  const tm = t.mail
  const can = useCan()
  const [editing, setEditing] = useState(false)
  const relay = server.relay
  return (
    <Panel
      title={tm.relay}
      actions={can.serverOwner && !editing && (
        <Button type="button" variant="ghost" className="h-7 px-2 text-xs" onClick={() => setEditing(true)}>{relay ? t.common.edit : tm.relaySet}</Button>
      )}
    >
      {editing ? (
        <RelayForm relay={relay} onDone={() => setEditing(false)} />
      ) : (
        <div className="space-y-2 p-4 text-sm">
          <p className="text-xs text-muted">{tm.relayHint}</p>
          {relay ? (
            <p>{tm.relayVia} <code dir="ltr">{relay.host}:{relay.port}</code>{relay.username && <span className="text-muted"> · <span dir="ltr">{relay.username}</span></span>}</p>
          ) : (
            <p className="text-muted">{tm.relayNone}</p>
          )}
          {relay && <p className="text-xs text-muted">{tm.relaySpf}</p>}
        </div>
      )}
    </Panel>
  )
}

function LimitPanel({ server }: { server: MailServer }) {
  const t = useT()
  const tm = t.mail
  const can = useCan()
  const qc = useQueryClient()
  const [value, setValue] = useState(server.hourly_limit ? String(server.hourly_limit) : '')
  const save = useMutation({
    mutationFn: (n: number) => api<MailServer>('/mail/server', { method: 'PUT', body: { enabled: true, hourly_limit: n } }),
    onSuccess: (next) => {
      qc.setQueryData(mailServerQuery.queryKey, next)
      setValue(next.hourly_limit ? String(next.hourly_limit) : '')
    },
  })
  const n = value.trim() === '' ? 0 : Number(value)
  const valid = Number.isInteger(n) && n >= 0
  function submit(e: FormEvent) {
    e.preventDefault()
    if (valid) save.mutate(n)
  }
  return (
    <Panel title={tm.limit}>
      <form onSubmit={submit} className="space-y-3 p-4 text-sm">
        <p className="text-xs text-muted">{tm.limitHint}</p>
        {can.serverOwner ? (
          <div className="flex flex-wrap items-end gap-3">
            <div className="w-56">
              <Field name="hourly-limit" label={tm.limitLabel} dir="ltr" inputMode="numeric" placeholder={tm.limitNone}
                value={value} onChange={(e) => setValue(e.target.value)} />
            </div>
            <Button type="submit" disabled={!valid || n === server.hourly_limit || save.isPending}>{save.isPending ? t.common.saving : t.common.save}</Button>
          </div>
        ) : (
          <p>{server.hourly_limit ? tm.limitNow(server.hourly_limit) : tm.limitNone}</p>
        )}
        {save.error && <ErrorNote>{save.error.message}</ErrorNote>}
      </form>
    </Panel>
  )
}

function RelayForm({ relay, onDone }: { relay?: MailRelay; onDone: () => void }) {
  const t = useT()
  const tm = t.mail
  const qc = useQueryClient()
  const known = relayProviders.find((p) => p.host && relay?.host === p.host)
  const [provider, setProvider] = useState<string>(relay ? (known?.id ?? 'other') : 'brevo')
  const [host, setHost] = useState(relay?.host ?? relayProviders[0].host)
  const [port, setPort] = useState(String(relay?.port ?? 587))
  const [tls, setTls] = useState(relay?.tls ?? false)
  const [username, setUsername] = useState(relay?.username ?? '')
  const [password, setPassword] = useState('')
  const done = (next: MailServer) => {
    qc.setQueryData(mailServerQuery.queryKey, next)
    onDone()
  }
  const save = useMutation({
    mutationFn: () => api<MailServer>('/mail/relay', { method: 'PUT', body: { host: host.trim(), port: Number(port) || 587, tls, username: username.trim(), password } }),
    onSuccess: done,
  })
  const remove = useMutation({ mutationFn: () => api<MailServer>('/mail/relay', { method: 'DELETE' }), onSuccess: done })
  function pick(id: string) {
    setProvider(id)
    const p = relayProviders.find((x) => x.id === id)
    if (p && p.host) {
      setHost(p.host)
      setPort(String(p.port))
      setTls(false)
    }
  }
  function submit(e: FormEvent) {
    e.preventDefault()
    save.mutate()
  }
  const keep = !!relay?.has_password && username.trim() === (relay?.username ?? '')
  return (
    <form onSubmit={submit} className="space-y-4 p-4">
      <p className="text-xs text-muted">{tm.relayHint}</p>
      <div className="flex flex-wrap gap-2" role="radiogroup" aria-label={tm.relayProvider}>
        {relayProviders.map((p) => (
          <Button key={p.id} type="button" variant={provider === p.id ? 'primary' : 'ghost'} className="h-8 px-3 text-xs"
            role="radio" aria-checked={provider === p.id} onClick={() => pick(p.id)}>
            {p.label || tm.relayOther}
          </Button>
        ))}
      </div>
      <div className="grid gap-4 sm:grid-cols-[1fr_7rem]">
        <Field name="relay-host" label={tm.relayHost} dir="ltr" required value={host} onChange={(e) => setHost(e.target.value)}
          autoComplete="off" spellCheck={false} placeholder="smtp.example.com" />
        <Field name="relay-port" label={tm.relayPort} dir="ltr" inputMode="numeric" value={port}
          onChange={(e) => { setPort(e.target.value); setTls(e.target.value.trim() === '465') }} />
      </div>
      <CheckOption checked={tls} onChange={setTls} label={tm.relayTls} />
      <div className="grid gap-4 sm:grid-cols-2">
        <Field name="relay-username" label={tm.relayUser} dir="ltr" value={username} onChange={(e) => setUsername(e.target.value)}
          autoComplete="off" spellCheck={false} />
        <Field name="relay-password" label={tm.relayPassword} type="password" dir="ltr" value={password}
          onChange={(e) => setPassword(e.target.value)} autoComplete="new-password" placeholder={keep ? tm.relayPasswordKeep : ''} />
      </div>
      {(save.error || remove.error) && <ErrorNote>{(save.error ?? remove.error)?.message}</ErrorNote>}
      <div className="flex flex-wrap gap-2">
        <Button type="submit" disabled={!host.trim() || save.isPending}>{save.isPending ? t.common.saving : t.common.save}</Button>
        {relay && <ConfirmButton label={tm.relayRemove} confirm={t.common.yesRemove} pending={remove.isPending} onConfirm={() => remove.mutate()} />}
        <Button type="button" variant="ghost" onClick={onDone}>{t.common.cancel}</Button>
      </div>
    </form>
  )
}

function Info({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="min-w-0">
      <dt className="text-xs text-muted">{label}</dt>
      <dd className="mt-0.5 truncate">{children}</dd>
    </div>
  )
}

// ---- Queue tab

type QueuedRecipient = { address: string; state: 'waiting' | 'retrying' | 'failed' | 'delivered'; error?: string; host?: string; retries: number; expires_at?: string }
type QueuedMessage = { id: string; from: string; created_at: string; next_retry?: string; size: number; recipients: QueuedRecipient[] }

function QueueTab() {
  const t = useT()
  const tm = t.mail
  const qc = useQueryClient()
  const key = ['mail', 'queue'] as const
  const queue = useQuery({ queryKey: key, queryFn: () => api<QueuedMessage[]>('/mail/queue'), refetchInterval: poll(10_000) })
  const retry = useMutation({
    mutationFn: (id: string) => api<void>(`/mail/queue/${id}/retry`, { method: 'POST' }),
    onSuccess: () => setTimeout(() => void qc.invalidateQueries({ queryKey: key }), 1500),
  })
  const drop = useMutation({
    mutationFn: (id: string) => api<void>(`/mail/queue/${id}`, { method: 'DELETE' }),
    onSuccess: () => void qc.invalidateQueries({ queryKey: key }),
  })
  const when = (v?: string) => (v ? new Date(v).toLocaleString() : '')
  return (
    <Panel title={tm.queue}>
      <p className="border-b border-line px-4 py-3 text-xs text-muted">{tm.queueHint}</p>
      {(retry.error || drop.error) && <div className="border-b border-line px-4 py-3"><ErrorNote>{(retry.error ?? drop.error)?.message}</ErrorNote></div>}
      {!queue.data ? (
        <div className="p-4"><QueryState loading={queue.isPending} error={queue.error} what={tm.what} /></div>
      ) : queue.data.length === 0 ? (
        <Empty title={tm.queueEmpty} />
      ) : (
        <ul className="divide-y divide-line">
          {queue.data.map((m) => (
            <li key={m.id} className="space-y-2 px-4 py-3 text-sm">
              <div className="flex flex-wrap items-start justify-between gap-3">
                <div className="min-w-0">
                  <p dir="ltr" className="truncate">{m.from || tm.queueNoSender}</p>
                  <p className="text-xs text-muted">
                    {tm.queueQueued(when(m.created_at))}
                    {m.next_retry && ` · ${tm.queueNextTry(when(m.next_retry))}`}
                  </p>
                </div>
                <div className="flex shrink-0 gap-2">
                  <Button type="button" variant="ghost" className="h-7 px-2 text-xs" disabled={retry.isPending && retry.variables === m.id}
                    onClick={() => retry.mutate(m.id)}>{tm.queueRetry}</Button>
                  <ConfirmButton label={tm.queueDelete} confirm={tm.queueYesDelete} pending={drop.isPending && drop.variables === m.id} onConfirm={() => drop.mutate(m.id)} />
                </div>
              </div>
              <ul className="space-y-1.5 border-s-2 border-line ps-3">
                {m.recipients.map((r) => (
                  <li key={r.address} className="text-xs">
                    <span className="flex flex-wrap items-center gap-2">
                      <span dir="ltr" className="text-fg">{r.address}</span>
                      <Badge tone={r.state === 'failed' ? 'danger' : r.state === 'delivered' ? 'accent' : 'muted'}>{tm.queueState[r.state] ?? r.state}</Badge>
                      {r.retries > 0 && <span className="text-muted">{tm.queueTries(r.retries)}</span>}
                    </span>
                    {r.error && (
                      <span dir="ltr" className="mt-0.5 block text-muted [overflow-wrap:anywhere]">
                        {r.host && <span className="text-fg">{r.host}: </span>}{r.error}
                      </span>
                    )}
                    {r.expires_at && r.state !== 'delivered' && <span className="block text-muted">{tm.queueGivesUp(when(r.expires_at))}</span>}
                  </li>
                ))}
              </ul>
            </li>
          ))}
        </ul>
      )}
    </Panel>
  )
}

// ---- Domains tab

function DomainsTab() {
  const tm = useT().mail
  const can = useCan()
  const navigate = useNavigate()
  const search = useSearch({ strict: false }) as MailSearch
  const domains = useQuery({ queryKey: domainsKey, queryFn: () => api<MailDomain[]>('/mail/domains') })
  const [adding, setAdding] = useState(false)
  const selected = domains.data?.find((d) => d.id === search.domain) ?? domains.data?.[0]

  return (
    <div className="grid gap-6 lg:grid-cols-[16rem_1fr]">
      <Panel
        title={tm.domains}
        actions={can.admin && <Button type="button" className="h-8 px-3 text-xs" onClick={() => setAdding(true)}>{tm.addDomain}</Button>}
      >
        {!domains.data ? (
          <div className="p-4"><QueryState loading={domains.isPending} error={domains.error} what={tm.what} /></div>
        ) : domains.data.length === 0 ? (
          <Empty title={tm.noDomains} />
        ) : (
          <ul className="divide-y divide-line">
            {domains.data.map((d) => (
              <li key={d.id}>
                <button
                  type="button"
                  onClick={() => navigate({ to: '/mail', search: { domain: d.id } })}
                  aria-current={d.id === selected?.id ? 'page' : undefined}
                  className={cx('block w-full px-4 py-2.5 text-start text-sm', d.id === selected?.id ? 'bg-accent/10 text-fg' : 'text-muted hover:text-fg')}
                >
                  <span dir="ltr" className="block truncate">{d.name}</span>
                  <span className="text-xs text-muted">{d.pending ? tm.pending : d.forward_only ? tm.forwardOnly : tm.domainCounts(d.accounts, d.forwards)}</span>
                </button>
              </li>
            ))}
          </ul>
        )}
      </Panel>
      <div className="min-w-0 space-y-6">
        {selected ? <Domain key={selected.id} domain={selected} /> : domains.data && domains.data.length > 0 && <p className="text-sm text-muted">{tm.pickDomain}</p>}
      </div>
      <Sheet open={adding} onOpenChange={setAdding} title={tm.addDomainTitle} description={tm.addDomainDescription}>
        {adding && <AddDomain onDone={(id) => { setAdding(false); if (id) navigate({ to: '/mail', search: { domain: id } }) }} />}
      </Sheet>
    </div>
  )
}

function AddDomain({ onDone }: { onDone: (id?: string) => void }) {
  const t = useT()
  const tm = t.mail
  const qc = useQueryClient()
  const [name, setName] = useState('')
  const [forwardOnly, setForwardOnly] = useState(false)
  const add = useMutation({
    mutationFn: () => api<MailDomain>('/mail/domains', { method: 'POST', body: { name: name.trim(), forward_only: forwardOnly } }),
    onSuccess: (d) => {
      void qc.invalidateQueries({ queryKey: domainsKey })
      if (d.dns_warning) toast.error(d.dns_warning)
      onDone(d.id)
    },
  })
  function submit(e: FormEvent) {
    e.preventDefault()
    add.mutate()
  }
  return (
    <form onSubmit={submit} className="space-y-5 p-5">
      <Field name="mail-domain" dir="ltr" label={tm.domainName} hint={tm.domainHint} placeholder="example.com" required autoFocus
        value={name} onChange={(e) => setName(e.target.value.toLowerCase())} autoComplete="off" spellCheck={false} />
      <CheckOption checked={forwardOnly} onChange={setForwardOnly} label={tm.forwardOnly} hint={tm.forwardOnlyHint} />
      {add.error && <ErrorNote>{add.error.message}</ErrorNote>}
      <SheetActions>
        <Button type="submit" disabled={!name.trim() || add.isPending}>{add.isPending ? t.common.working : tm.add}</Button>
        <Button type="button" variant="ghost" onClick={() => onDone()}>{t.common.cancel}</Button>
      </SheetActions>
    </form>
  )
}

function Domain({ domain }: { domain: MailDomain }) {
  const tm = useT().mail
  const can = useCan()
  const qc = useQueryClient()
  const navigate = useNavigate()
  const search = useSearch({ strict: false }) as MailSearch
  // A pending domain shows only its proof records.
  const views = domain.pending ? (['dns'] as DomainView[]) : domainViews.filter((v) => !(domain.forward_only && v === 'mailboxes'))
  const fallback: DomainView = domain.pending ? 'dns' : domain.forward_only ? 'forwards' : 'mailboxes'
  const view: DomainView = search.view && views.includes(search.view) ? search.view : fallback
  const remove = useMutation({
    mutationFn: () => api<void>(`/mail/domains/${domain.id}`, { method: 'DELETE' }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: domainsKey })
      navigate({ to: '/mail', search: {} })
    },
  })
  const label: Record<DomainView, string> = { mailboxes: tm.viewMailboxes, forwards: tm.viewForwards, dns: tm.viewDns, settings: tm.viewSettings }

  return (
    <>
      <div className="flex flex-wrap items-center justify-between gap-3">
        <h2 className="flex flex-wrap items-center gap-2 text-base">
          <span dir="ltr">{domain.name}</span>
          {domain.pending && <Badge tone="muted">{tm.pending}</Badge>}
          {domain.forward_only && <Badge tone="muted">{tm.forwardOnly}</Badge>}
        </h2>
        {can.remove && domain.accounts === 0 && (
          <ConfirmButton label={tm.deleteDomain} confirm={tm.yesDelete} pending={remove.isPending} onConfirm={() => remove.mutate()} />
        )}
      </div>
      {remove.error && <ErrorNote>{remove.error.message}</ErrorNote>}
      {views.length > 1 && <TabBar<DomainView>
        label={domain.name}
        items={views.map((name) => ({ name, label: label[name] }))}
        current={view}
        search={(name) => ({ domain: domain.id, view: name === fallback ? undefined : name })}
      />}
      {view === 'mailboxes' && <Mailboxes domain={domain} />}
      {view === 'forwards' && <Forwards domain={domain} />}
      {view === 'dns' && <DnsRecords domain={domain} />}
      {view === 'settings' && <DomainSettings domain={domain} />}
    </>
  )
}

function DnsRecords({ domain }: { domain: MailDomain }) {
  const t = useT()
  const tm = t.mail
  const can = useCan()
  const qc = useQueryClient()
  const [checked, setChecked] = useState(false)
  const verify = useMutation({
    mutationFn: () => api<MailDomain>(`/mail/domains/${domain.id}/verify`, { method: 'POST' }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: domainsKey })
      void qc.invalidateQueries({ queryKey: ['mail', 'domain', domain.id] })
    },
    onError: () => setChecked(true),
  })
  const [showOptional, setShowOptional] = useState(false)
  const detail = useQuery({
    queryKey: ['mail', 'domain', domain.id, checked],
    queryFn: () => api<MailDomainDetail>(`/mail/domains/${domain.id}${checked ? '?check=1' : ''}`),
    // The server makes the domain's second DKIM key a moment after the domain: read again.
    refetchInterval: () => (!domain.pending && Date.now() - new Date(domain.verified_at || domain.created_at).getTime() < 30_000 ? 3000 : false),
  })
  const records = [...(detail.data?.records ?? [])].sort((a, b) => recordRank(a) - recordRank(b))
  const optional = records.filter((r) => !r.required).length
  const shown = showOptional ? records : records.filter((r) => r.required)
  return (
    <Panel
      title={tm.records}
      actions={
        domain.pending ? (
          can.admin && (
            <Button type="button" className="h-8 px-3 text-xs" disabled={verify.isPending} onClick={() => verify.mutate()}>
              {verify.isPending ? t.common.working : tm.verify}
            </Button>
          )
        ) : (
          <Button type="button" variant="ghost" className="h-8 px-3 text-xs" disabled={detail.isFetching}
            onClick={() => (checked ? void detail.refetch() : setChecked(true))}>
            {detail.isFetching && checked ? tm.checking : tm.check}
          </Button>
        )
      }
    >
      <p className="border-b border-line px-4 py-3 text-xs text-muted">{domain.pending ? tm.pendingHint : tm.recordsHint}</p>
      {verify.error && <div className="border-b border-line px-4 py-3"><ErrorNote>{verify.error.message}</ErrorNote></div>}
      {!detail.data ? (
        <div className="p-4"><QueryState loading={detail.isPending} error={detail.error} what={tm.what} /></div>
      ) : (
        <div className="overflow-x-auto">
          <table className="w-full text-sm">
            <thead className="text-xs text-muted">
              <tr className="border-b border-line">
                <th className="px-4 py-2 text-start font-normal">{tm.type}</th>
                <th className="px-4 py-2 text-start font-normal">{tm.name}</th>
                <th className="px-4 py-2 text-start font-normal">{tm.value}</th>
                <th className="px-4 py-2 text-start font-normal" />
              </tr>
            </thead>
            <tbody className="divide-y divide-line">
              {shown.map((r) => <RecordRow key={`${r.type} ${r.name} ${r.value}`} record={r} />)}
            </tbody>
          </table>
          {optional > 0 && (
            <div className="border-t border-line px-4 py-2">
              <button type="button" className="text-xs text-accent hover:underline" onClick={() => setShowOptional((v) => !v)}>
                {showOptional ? tm.hideOptional : tm.showOptional(optional)}
              </button>
            </div>
          )}
        </div>
      )}
    </Panel>
  )
}

function DomainSettings({ domain }: { domain: MailDomain }) {
  const t = useT()
  const tm = t.mail
  const can = useCan()
  const qc = useQueryClient()
  const [forwardOnly, setForwardOnly] = useState(domain.forward_only)
  const [catchAll, setCatchAll] = useState(domain.catch_all)
  const save = useMutation({
    mutationFn: () => api<MailDomain>(`/mail/domains/${domain.id}`, { method: 'PATCH', body: { forward_only: forwardOnly, catch_all: catchAll.trim() } }),
    onSuccess: () => void qc.invalidateQueries({ queryKey: domainsKey }),
  })
  const changed = forwardOnly !== domain.forward_only || catchAll.trim() !== domain.catch_all
  function submit(e: FormEvent) {
    e.preventDefault()
    save.mutate()
  }
  return (
    <Panel title={tm.viewSettings}>
      <form onSubmit={submit} className="space-y-5 p-4">
        <CheckOption checked={forwardOnly} onChange={setForwardOnly} disabled={!can.admin} label={tm.forwardOnly} hint={tm.forwardOnlyHint} />
        <Field name="mail-catch-all" dir="ltr" type="email" label={tm.catchAll} hint={tm.catchAllHint} placeholder="you@gmail.com"
          value={catchAll} onChange={(e) => setCatchAll(e.target.value)} disabled={!can.admin} spellCheck={false} />
        {save.error && <ErrorNote>{save.error.message}</ErrorNote>}
        {can.admin && (
          <div className="flex items-center gap-3">
            <Button type="submit" disabled={!changed || save.isPending}>{save.isPending ? t.common.working : tm.save}</Button>
            {save.isSuccess && !changed && <span className="text-xs text-muted">{tm.settingsSaved}</span>}
          </div>
        )}
      </form>
    </Panel>
  )
}

function Forwards({ domain }: { domain: MailDomain }) {
  const tm = useT().mail
  const can = useCan()
  const key = ['mail', 'forwards', domain.id] as const
  const forwards = useQuery({ queryKey: key, queryFn: () => api<MailForward[]>(`/mail/domains/${domain.id}/forwards`) })
  const [sheet, setSheet] = useState<'new' | MailForward | null>(null)
  return (
    <Panel
      title={tm.forwards}
      actions={can.admin && <Button type="button" className="h-8 px-3 text-xs" onClick={() => setSheet('new')}>{tm.addForward}</Button>}
    >
      <p className="border-b border-line px-4 py-3 text-xs text-muted">{tm.forwardsHint}</p>
      {domain.catch_all && <p className="border-b border-line px-4 py-2 text-sm"><span dir="ltr">{tm.catchAllNow(domain.catch_all)}</span></p>}
      {!forwards.data ? (
        <div className="p-4"><QueryState loading={forwards.isPending} error={forwards.error} what={tm.what} /></div>
      ) : forwards.data.length === 0 ? (
        <Empty title={tm.noForwards} />
      ) : (
        <ul className="divide-y divide-line">
          {forwards.data.map((f) => <ForwardRow key={f.id} forward={f} domain={domain} onEdit={() => setSheet(f)} />)}
        </ul>
      )}
      <Sheet open={sheet !== null} onOpenChange={(o) => !o && setSheet(null)} title={sheet === 'new' ? tm.addForwardTitle : tm.editForward}>
        {sheet !== null && <ForwardForm domain={domain} forward={sheet === 'new' ? undefined : sheet} onDone={() => setSheet(null)} />}
      </Sheet>
    </Panel>
  )
}

function ForwardRow({ forward: f, domain, onEdit }: { forward: MailForward; domain: MailDomain; onEdit: () => void }) {
  const tm = useT().mail
  const can = useCan()
  const qc = useQueryClient()
  const remove = useMutation({
    mutationFn: () => api<void>(`/mail/forwards/${f.id}`, { method: 'DELETE' }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ['mail', 'forwards', domain.id] })
      void qc.invalidateQueries({ queryKey: domainsKey })
    },
  })
  return (
    <li className="flex flex-wrap items-center justify-between gap-x-6 gap-y-2 px-4 py-3">
      <div className="min-w-0 text-sm" dir="ltr">
        <p className="truncate">{f.address}</p>
        <p className="truncate text-xs text-muted">→ {f.to.join(', ')}</p>
        {remove.error && <p className="text-xs text-danger">{remove.error.message}</p>}
      </div>
      {can.admin && (
        <div className="flex items-center gap-2">
          <Button type="button" variant="ghost" onClick={onEdit}>{tm.edit}</Button>
          <ConfirmButton label={tm.deleteForward} confirm={tm.yesDeleteForward} pending={remove.isPending} onConfirm={() => remove.mutate()} />
        </div>
      )}
    </li>
  )
}

function ForwardForm({ domain, forward, onDone }: { domain: MailDomain; forward?: MailForward; onDone: () => void }) {
  const t = useT()
  const tm = t.mail
  const qc = useQueryClient()
  const [localPart, setLocalPart] = useState(forward?.local_part ?? '')
  const [to, setTo] = useState(forward?.to.join(', ') ?? '')
  const save = useMutation({
    mutationFn: () => {
      const list = to.split(/[,\s]+/).map((s) => s.trim()).filter(Boolean)
      return forward
        ? api<MailForward>(`/mail/forwards/${forward.id}`, { method: 'PUT', body: { to: list } })
        : api<MailForward>(`/mail/domains/${domain.id}/forwards`, { method: 'POST', body: { local_part: localPart.trim(), to: list } })
    },
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ['mail', 'forwards', domain.id] })
      void qc.invalidateQueries({ queryKey: domainsKey })
      onDone()
    },
  })
  function submit(e: FormEvent) {
    e.preventDefault()
    save.mutate()
  }
  return (
    <form onSubmit={submit} className="space-y-5 p-5">
      {forward ? (
        <p className="text-sm"><span className="text-muted">{tm.address}: </span><span dir="ltr">{forward.address}</span></p>
      ) : (
        <div>
          <label htmlFor="forward-local" className="mb-1 block text-xs text-muted">{tm.address}</label>
          <div dir="ltr" className="flex items-center gap-2">
            <input id="forward-local" required autoFocus value={localPart} onChange={(e) => setLocalPart(e.target.value.toLowerCase())}
              autoComplete="off" spellCheck={false} placeholder="contact"
              className="h-9 min-w-0 flex-1 border border-line bg-bg px-3 text-sm outline-none focus:border-accent" />
            <span className="text-sm text-muted">@{domain.name}</span>
          </div>
        </div>
      )}
      <Field name="forward-to" dir="ltr" label={tm.forwardTo} hint={tm.forwardToHint} required placeholder="you@gmail.com"
        value={to} onChange={(e) => setTo(e.target.value)} spellCheck={false} autoFocus={!!forward} />
      {save.error && <ErrorNote>{save.error.message}</ErrorNote>}
      <SheetActions>
        <Button type="submit" disabled={(!forward && !localPart.trim()) || !to.trim() || save.isPending}>{save.isPending ? t.common.working : forward ? tm.save : tm.create}</Button>
        <Button type="button" variant="ghost" onClick={onDone}>{t.common.cancel}</Button>
      </SheetActions>
    </form>
  )
}

const purposeOrder = ['mx', 'spf', 'dkim', 'dmarc']

/** Needed records first, MX, SPF, DKIM then DMARC; the optional ones after, as listed. */
function recordRank(r: MailRecord) {
  const i = purposeOrder.indexOf(r.purpose)
  return i >= 0 ? i : purposeOrder.length
}

function RecordRow({ record: r }: { record: MailRecord }) {
  const t = useT()
  const tm = t.mail
  const [copied, setCopied] = useState(false)
  const value = r.type === 'MX' ? `${r.priority ?? 10} ${r.value}` : r.value
  return (
    <tr className="align-top">
      <td className="px-4 py-2 whitespace-nowrap">
        <code>{r.type}</code>
        <span className="block text-[11px] text-muted">{r.required ? tm.required : tm.optional}</span>
      </td>
      <td className="px-4 py-2"><code dir="ltr" className="break-all">{r.name}</code></td>
      <td className="max-w-md px-4 py-2">
        <code dir="ltr" className="line-clamp-3 break-all" title={value}>{value}</code>
        {r.found && r.found.length > 0 && <p className="mt-1 text-xs text-muted">{tm.found}: <code dir="ltr" className="break-all">{r.found.join(' · ')}</code></p>}
      </td>
      <td className="px-4 py-2 text-end whitespace-nowrap">
        {r.status && <Badge tone={r.status === 'ok' ? 'accent' : r.required ? 'warn' : 'muted'}>{tm.status[r.status] ?? r.status}</Badge>}
        <button type="button" className="ms-2 text-xs text-accent hover:underline"
          onClick={async () => { try { await navigator.clipboard.writeText(r.value); setCopied(true); setTimeout(() => setCopied(false), 1500) } catch { /* no clipboard */ } }}>
          {copied ? t.common.copied : t.common.copy}
        </button>
      </td>
    </tr>
  )
}

function Mailboxes({ domain }: { domain: MailDomain }) {
  const t = useT()
  const tm = t.mail
  const can = useCan()
  const key = ['mail', 'accounts', domain.id] as const
  const accounts = useQuery({ queryKey: key, queryFn: () => api<MailAccount[]>(`/mail/domains/${domain.id}/accounts`) })
  const [sheet, setSheet] = useState<'new' | MailAccount | null>(null)
  const [shown, setShown] = useState<MailAccount | null>(null)
  const [smtp, setSmtp] = useState(false)

  return (
    <Panel
      title={tm.mailboxes}
      actions={can.admin && (
        <div className="flex gap-2">
          <Button type="button" variant="ghost" className="h-8 px-3 text-xs" onClick={() => setSmtp(true)}>{tm.smtp}</Button>
          <Button type="button" className="h-8 px-3 text-xs" onClick={() => setSheet('new')}>{tm.addMailbox}</Button>
        </div>
      )}
    >
      {!accounts.data ? (
        <div className="p-4"><QueryState loading={accounts.isPending} error={accounts.error} what={tm.what} /></div>
      ) : accounts.data.length === 0 ? (
        <Empty title={tm.noMailboxes} />
      ) : (
        <ul className="divide-y divide-line">
          {accounts.data.map((a) => <MailboxRow key={a.id} account={a} domain={domain} onEdit={() => setSheet(a)} />)}
        </ul>
      )}
      <Sheet open={sheet !== null} onOpenChange={(o) => !o && setSheet(null)} title={sheet === 'new' ? tm.addMailboxTitle : tm.edit}>
        {sheet !== null && (
          <MailboxForm domain={domain} account={sheet === 'new' ? undefined : sheet}
            onDone={(made) => { setSheet(null); if (made?.password) setShown(made) }} />
        )}
      </Sheet>
      <Sheet open={shown !== null} onOpenChange={(o) => !o && setShown(null)} title={tm.passwordTitle}
        description={shown ? tm.passwordDescription(shown.address) : undefined}>
        {shown && <PasswordShown account={shown} onDone={() => setShown(null)} />}
      </Sheet>
      <Sheet open={smtp} onOpenChange={setSmtp} title={tm.smtpTitle} description={tm.smtpHint}>
        {smtp && <SmtpForApp domain={domain} onDone={() => setSmtp(false)} />}
      </Sheet>
    </Panel>
  )
}

function MailboxRow({ account: a, domain, onEdit }: { account: MailAccount; domain: MailDomain; onEdit: () => void }) {
  const [sheet, setSheet] = useState<'app-passwords' | 'alerts' | null>(null)
  const tm = useT().mail
  const can = useCan()
  return (
    <li className="flex flex-wrap items-center justify-between gap-x-6 gap-y-2 px-4 py-3">
      <div className="min-w-0">
        <p className="flex flex-wrap items-center gap-2 text-sm">
          <span dir="ltr" className="truncate">{a.address}</span>
          {a.display_name && <span className="text-xs text-muted">{a.display_name}</span>}
        </p>
        <p className="text-xs text-muted">
          {a.used_mb !== undefined && tm.used(a.used_mb, a.quota_mb)}
          {a.aliases.length > 0 && <span dir="ltr"> · {a.aliases.map((x) => `${x}@${domain.name}`).join(', ')}</span>}
        </p>
      </div>
      {can.admin && (
        <div className="flex flex-wrap items-center gap-2">
          <Button type="button" variant="ghost" onClick={onEdit}>{tm.edit}</Button>
          <Button type="button" variant="ghost" onClick={() => setSheet('app-passwords')}>{tm.appPasswords}</Button>
          <Button type="button" variant="ghost" onClick={() => setSheet('alerts')}>{tm.alerts}</Button>
        </div>
      )}
      <Sheet open={sheet === 'app-passwords'} onOpenChange={(o) => !o && setSheet(null)} title={tm.appPasswords} description={tm.appPasswordsHint}>
        {sheet === 'app-passwords' && <AppPasswords account={a} />}
      </Sheet>
      <Sheet open={sheet === 'alerts'} onOpenChange={(o) => !o && setSheet(null)} title={tm.alertsTitle} description={tm.alertsHint}>
        {sheet === 'alerts' && <AlertsForm account={a} onDone={() => setSheet(null)} />}
      </Sheet>
    </li>
  )
}

function MailboxForm({ domain, account, onDone }: { domain: MailDomain; account?: MailAccount; onDone: (made?: MailAccount) => void }) {
  const t = useT()
  const tm = t.mail
  const qc = useQueryClient()
  const [localPart, setLocalPart] = useState(account?.local_part ?? '')
  const [displayName, setDisplayName] = useState(account?.display_name ?? '')
  const [quota, setQuota] = useState(String(account?.quota_mb ?? 0))
  const [aliases, setAliases] = useState(account?.aliases.join(', ') ?? '')
  const [password, setPassword] = useState('')
  const invalidate = () => {
    void qc.invalidateQueries({ queryKey: ['mail', 'accounts', domain.id] })
    void qc.invalidateQueries({ queryKey: domainsKey })
  }
  const reset = useMutation({
    mutationFn: (id: string) => api<MailAccount>(`/mail/accounts/${id}/password`, { method: 'PUT', body: {} }),
    onSuccess: (made) => onDone(made),
  })
  const remove = useMutation({
    mutationFn: (id: string) => api<void>(`/mail/accounts/${id}`, { method: 'DELETE' }),
    onSuccess: () => {
      invalidate()
      onDone()
    },
  })
  const save = useMutation({
    mutationFn: () => {
      const body = {
        display_name: displayName.trim(),
        quota_mb: Number(quota) || 0,
        aliases: aliases.split(',').map((s) => s.trim().toLowerCase()).filter(Boolean),
      }
      return account
        ? api<MailAccount>(`/mail/accounts/${account.id}`, { method: 'PATCH', body })
        : api<MailAccount>(`/mail/domains/${domain.id}/accounts`, { method: 'POST', body: { ...body, local_part: localPart.trim(), password } })
    },
    onSuccess: (made) => {
      void qc.invalidateQueries({ queryKey: ['mail', 'accounts', domain.id] })
      void qc.invalidateQueries({ queryKey: domainsKey })
      onDone(made)
    },
  })
  function submit(e: FormEvent) {
    e.preventDefault()
    save.mutate()
  }
  return (
    <form onSubmit={submit} className="space-y-5 p-5">
      {account ? (
        <p className="text-sm"><span className="text-muted">{tm.address}: </span><span dir="ltr">{account.address}</span></p>
      ) : (
        <div>
          <label htmlFor="mail-local" className="mb-1 block text-xs text-muted">{tm.address}</label>
          <div dir="ltr" className="flex items-center gap-2">
            <input id="mail-local" required autoFocus value={localPart} onChange={(e) => setLocalPart(e.target.value.toLowerCase())}
              autoComplete="off" spellCheck={false} placeholder="anna"
              className="h-9 min-w-0 flex-1 border border-line bg-bg px-3 text-sm outline-none focus:border-accent" />
            <span className="text-sm text-muted">@{domain.name}</span>
          </div>
          <p className="mt-1 text-xs text-muted">{tm.localPartHint}</p>
        </div>
      )}
      <Field name="mail-display" label={tm.displayName} maxLength={100} value={displayName} onChange={(e) => setDisplayName(e.target.value)} />
      <Field name="mail-quota" type="number" min={0} label={tm.quota} hint={tm.quotaHint} value={quota} onChange={(e) => setQuota(e.target.value)} />
      <Field name="mail-aliases" dir="ltr" label={tm.aliases} hint={tm.aliasesHint} value={aliases} onChange={(e) => setAliases(e.target.value)} spellCheck={false} />
      {!account && (
        <Field name="mail-password" type="password" autoComplete="new-password" label={tm.password} hint={tm.passwordHint}
          value={password} onChange={(e) => setPassword(e.target.value)} />
      )}
      {save.error && <ErrorNote>{save.error.message}</ErrorNote>}
      {account && (
        <div className="space-y-2 border-t border-line pt-4">
          <p className="text-xs text-muted">{tm.mailboxActions}</p>
          <div className="flex flex-wrap gap-2">
            <ConfirmButton variant="ghost" label={tm.resetPassword} confirm={tm.yesReset} pending={reset.isPending} onConfirm={() => reset.mutate(account.id)} />
            <ConfirmButton label={tm.deleteMailbox} confirm={tm.yesDeleteMailbox} pending={remove.isPending} onConfirm={() => remove.mutate(account.id)} />
          </div>
          {(reset.error || remove.error) && <ErrorNote>{(reset.error ?? remove.error)?.message}</ErrorNote>}
        </div>
      )}
      <SheetActions>
        <Button type="submit" disabled={(!account && !localPart.trim()) || save.isPending}>{save.isPending ? t.common.working : account ? tm.save : tm.create}</Button>
        <Button type="button" variant="ghost" onClick={() => onDone()}>{t.common.cancel}</Button>
      </SheetActions>
    </form>
  )
}

type SmtpCredentials = { account: MailAccount; host: string; port: number; port_tls: number; username: string; password: string; from: string }

/** SMTP access for an app hosted elsewhere: a sending address and an app password, shown once. */
function SmtpForApp({ domain, onDone }: { domain: MailDomain; onDone: () => void }) {
  const t = useT()
  const tm = t.mail
  const qc = useQueryClient()
  const [localPart, setLocalPart] = useState('noreply')
  const [name, setName] = useState('')
  const [copied, setCopied] = useState<'' | 'list' | 'env'>('')
  const create = useMutation({
    mutationFn: () => api<SmtpCredentials>(`/mail/domains/${domain.id}/smtp`, { method: 'POST', body: { local_part: localPart.trim(), description: name.trim() } }),
    onSuccess: (c) => {
      void qc.invalidateQueries({ queryKey: ['mail', 'accounts', domain.id] })
      void qc.invalidateQueries({ queryKey: ['mail', 'app-passwords', c.account.id] })
      void qc.invalidateQueries({ queryKey: domainsKey })
    },
  })
  async function copy(what: 'list' | 'env', text: string) {
    try {
      await navigator.clipboard.writeText(text)
      setCopied(what)
      setTimeout(() => setCopied(''), 1500)
    } catch { /* no clipboard */ }
  }
  const c = create.data
  if (c) {
    const rows: [string, string][] = [
      [tm.smtpHost, c.host],
      [tm.smtpPort, String(c.port)],
      [tm.smtpSecurity, tm.smtpStartTLS],
      [tm.smtpUser, c.username],
      [tm.password, c.password],
      [tm.smtpFrom, c.from],
    ]
    const env = [
      `SMTP_HOST=${c.host}`, `SMTP_PORT=${c.port}`, 'SMTP_SECURE=false',
      `SMTP_USER=${c.username}`, `SMTP_PASSWORD=${c.password}`, `SMTP_FROM=${c.from}`,
    ].join('\n')
    return (
      <div className="space-y-5 p-5">
        <p className="text-sm text-muted">{tm.smtpMade}</p>
        <dl className="divide-y divide-line border border-line text-sm">
          {rows.map(([label, value]) => (
            <div key={label} className="grid grid-cols-[8rem_1fr] gap-3 px-3 py-2">
              <dt className="text-muted">{label}</dt>
              <dd><code dir="ltr" className="break-all select-all">{value}</code></dd>
            </div>
          ))}
        </dl>
        <div className="space-y-2">
          <p className="text-xs text-muted">{tm.smtpEnv}</p>
          <pre dir="ltr" className="overflow-x-auto border border-line bg-bg px-3 py-2 text-xs select-all">{env}</pre>
        </div>
        <SheetActions>
          <Button type="button" variant="ghost" onClick={() => copy('list', rows.map(([l, v]) => `${l}: ${v}`).join('\n'))}>
            {copied === 'list' ? t.common.copied : tm.copyAll}
          </Button>
          <Button type="button" variant="ghost" onClick={() => copy('env', env)}>
            {copied === 'env' ? t.common.copied : `${t.common.copy} .env`}
          </Button>
          <Button type="button" onClick={onDone}>{tm.done}</Button>
        </SheetActions>
      </div>
    )
  }
  function submit(e: FormEvent) {
    e.preventDefault()
    create.mutate()
  }
  return (
    <form onSubmit={submit} className="space-y-5 p-5">
      <div className="space-y-1.5">
        <Field name="smtp-local-part" label={tm.smtpFromAddress} dir="ltr" required value={localPart}
          onChange={(e) => setLocalPart(e.target.value)} autoComplete="off" spellCheck={false} />
        <p className="text-xs text-muted" dir="ltr">{(localPart.trim() || 'noreply').toLowerCase()}@{domain.name}</p>
      </div>
      <Field name="smtp-app-name" label={tm.smtpAppName} hint={tm.smtpAppNameHint} maxLength={64} required value={name}
        onChange={(e) => setName(e.target.value)} placeholder="Shop" />
      {create.error && <ErrorNote>{create.error.message}</ErrorNote>}
      <SheetActions>
        <Button type="submit" disabled={!name.trim() || !localPart.trim() || create.isPending}>{create.isPending ? t.common.working : tm.smtpCreate}</Button>
        <Button type="button" variant="ghost" onClick={onDone}>{t.common.cancel}</Button>
      </SheetActions>
    </form>
  )
}

function PasswordShown({ account, onDone }: { account: MailAccount; onDone: () => void }) {
  const t = useT()
  const [copied, setCopied] = useState(false)
  return (
    <div className="space-y-4 p-5">
      <code dir="ltr" className="block border border-line bg-bg px-3 py-2 text-sm select-all">{account.password}</code>
      <SheetActions>
        <Button type="button" variant="ghost"
          onClick={async () => { try { await navigator.clipboard.writeText(account.password ?? ''); setCopied(true) } catch { /* no clipboard */ } }}>
          {copied ? t.common.copied : t.common.copy}
        </Button>
        <Button type="button" onClick={onDone}>{t.mail.done}</Button>
      </SheetActions>
    </div>
  )
}

type AppPassword = { id: string; description: string; created_at: string; secret?: string }

function AppPasswords({ account }: { account: MailAccount }) {
  const t = useT()
  const tm = t.mail
  const qc = useQueryClient()
  const key = ['mail', 'app-passwords', account.id] as const
  const list = useQuery({ queryKey: key, queryFn: () => api<AppPassword[]>(`/mail/accounts/${account.id}/app-passwords`) })
  const [name, setName] = useState('')
  const [made, setMade] = useState<AppPassword | null>(null)
  const create = useMutation({
    mutationFn: () => api<AppPassword>(`/mail/accounts/${account.id}/app-passwords`, { method: 'POST', body: { description: name.trim() } }),
    onSuccess: (p) => {
      setMade(p)
      setName('')
      void qc.invalidateQueries({ queryKey: key })
    },
  })
  const revoke = useMutation({
    mutationFn: (id: string) => api<void>(`/mail/accounts/${account.id}/app-passwords/${id}`, { method: 'DELETE' }),
    onSuccess: (_data, id) => {
      setMade((m) => (m?.id === id ? null : m))
      void qc.invalidateQueries({ queryKey: key })
    },
  })
  function submit(e: FormEvent) {
    e.preventDefault()
    create.mutate()
  }
  return (
    <div className="space-y-5 p-5">
      {made && (
        <div className="space-y-2 border border-accent/40 bg-accent/5 p-3">
          <p className="text-xs text-muted">{tm.appPasswordMade(made.description)}</p>
          <code dir="ltr" className="block text-sm break-all select-all">{made.secret}</code>
        </div>
      )}
      {!list.data ? (
        <QueryState loading={list.isPending} error={list.error} what={tm.what} />
      ) : list.data.length === 0 ? (
        <p className="text-sm text-muted">{tm.noAppPasswords}</p>
      ) : (
        <ul className="divide-y divide-line border border-line">
          {list.data.map((p) => (
            <li key={p.id} className="flex items-center justify-between gap-3 px-3 py-2 text-sm">
              <span className="truncate">{p.description || p.id}</span>
              <ConfirmButton label={tm.revoke} confirm={tm.yesRevoke} pending={revoke.isPending && revoke.variables === p.id} onConfirm={() => revoke.mutate(p.id)} />
            </li>
          ))}
        </ul>
      )}
      <form onSubmit={submit} className="space-y-3">
        <Field name="app-password-name" label={tm.appPasswordName} maxLength={64} required value={name} onChange={(e) => setName(e.target.value)} placeholder="iPhone" />
        {(create.error || revoke.error) && <ErrorNote>{(create.error ?? revoke.error)?.message}</ErrorNote>}
        <Button type="submit" disabled={!name.trim() || create.isPending}>{create.isPending ? t.common.working : tm.newAppPassword}</Button>
      </form>
    </div>
  )
}

function AlertsForm({ account, onDone }: { account: MailAccount; onDone: () => void }) {
  const t = useT()
  const tm = t.mail
  const qc = useQueryClient()
  const [to, setTo] = useState('')
  const create = useMutation({
    mutationFn: () => api<unknown>(`/mail/accounts/${account.id}/notification-channel`, { method: 'POST', body: { to: to.trim() } }),
    onSuccess: () => void qc.invalidateQueries({ queryKey: ['notifications', 'channels'] }),
  })
  function submit(e: FormEvent) {
    e.preventDefault()
    create.mutate()
  }
  if (create.isSuccess) {
    return (
      <div className="space-y-4 p-5">
        <p className="text-sm">{tm.alertsMade}</p>
        <SheetActions><Button type="button" onClick={onDone}>{tm.done}</Button></SheetActions>
      </div>
    )
  }
  return (
    <form onSubmit={submit} className="space-y-5 p-5">
      <Field name="alerts-to" dir="ltr" label={tm.alertsTo} hint={tm.alertsToHint} required value={to} onChange={(e) => setTo(e.target.value)} placeholder="ops@example.com" />
      {create.error && <ErrorNote>{create.error.message}</ErrorNote>}
      <SheetActions>
        <Button type="submit" disabled={!to.trim() || create.isPending}>{create.isPending ? t.common.working : tm.create}</Button>
        <Button type="button" variant="ghost" onClick={onDone}>{t.common.cancel}</Button>
      </SheetActions>
    </form>
  )
}

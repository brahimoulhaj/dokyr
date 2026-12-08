import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useNavigate, useSearch } from '@tanstack/react-router'
import { useState, type FormEvent, type ReactNode } from 'react'
import { ConfirmModal } from '../components/confirm-dialog'
import { Sheet, SheetActions } from '../components/sheet'
import { Badge, Button, ConfirmButton, cx, Empty, ErrorNote, Field, PageHeader, Panel, QueryState } from '../components/ui'
import { api } from '../lib/api'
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
  ports: number[]
  internal_host: string
}
type MailDomain = { id: string; name: string; accounts: number; created_at: string }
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

export const mailServerQuery = { queryKey: ['mail', 'server'] as const, queryFn: () => api<MailServer>('/mail/server') }
const domainsKey = ['mail', 'domains'] as const

export function MailPage() {
  const t = useT()
  const tm = t.mail
  const can = useCan()
  const server = useQuery({
    ...mailServerQuery,
    refetchInterval: (q) => (q.state.data?.enabled && q.state.data.status !== 'ready' ? poll(3000)() : false),
  })
  const [installing, setInstalling] = useState(false)
  const [confirmOff, setConfirmOff] = useState(false)
  const qc = useQueryClient()
  const turnOff = useMutation({
    mutationFn: () => api<MailServer>('/mail/server', { method: 'PUT', body: { enabled: false } }),
    onSuccess: (next) => qc.setQueryData(mailServerQuery.queryKey, next),
  })
  const data = server.data

  return (
    <div className="space-y-6">
      <PageHeader
        title={tm.title}
        subtitle={tm.intro}
        actions={data?.enabled && can.serverOwner && (
          <Button type="button" variant="danger" disabled={turnOff.isPending} onClick={() => setConfirmOff(true)}>
            {turnOff.isPending ? t.common.working : tm.turnOff}
          </Button>
        )}
      />
      {turnOff.error && <ErrorNote>{turnOff.error.message}</ErrorNote>}
      {!data ? (
        <QueryState loading={server.isPending} error={server.error} what={tm.what} />
      ) : !data.enabled ? (
        <Panel>
          <Empty title={tm.notInstalled}>
            <p className="mx-auto max-w-prose text-sm text-muted">{tm.notInstalledHint}</p>
            {can.serverOwner
              ? <Button type="button" className="mt-4" onClick={() => setInstalling(true)}>{tm.install}</Button>
              : <p className="mt-3 text-xs text-muted">{tm.onlyAdmins}</p>}
          </Empty>
        </Panel>
      ) : data.status !== 'ready' ? (
        <Panel>
          <Empty title={data.status === 'failed' ? tm.failed : tm.installing}>
            <p className="text-sm text-muted">{data.last_error || tm.installingHint}</p>
          </Empty>
        </Panel>
      ) : (
        <Ready server={data} />
      )}
      <Sheet open={installing} onOpenChange={setInstalling} title={tm.installTitle} description={tm.installDescription}>
        {installing && data && <InstallForm server={data} onDone={() => setInstalling(false)} />}
      </Sheet>
      <ConfirmModal open={confirmOff} onOpenChange={setConfirmOff} title={tm.turnOffTitle} message={tm.turnOffMessage}
        confirm={tm.turnOff} onConfirm={() => { setConfirmOff(false); turnOff.mutate() }} />
    </div>
  )
}

function InstallForm({ server, onDone }: { server: MailServer; onDone: () => void }) {
  const t = useT()
  const tm = t.mail
  const qc = useQueryClient()
  const [hostname, setHostname] = useState(server.hostname || server.suggested_hostname || '')
  const install = useMutation({
    mutationFn: () => api<MailServer>('/mail/server', { method: 'PUT', body: { enabled: true, hostname: hostname.trim() } }),
    onSuccess: (next) => {
      qc.setQueryData(mailServerQuery.queryKey, next)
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
      {install.error && <ErrorNote>{install.error.message}</ErrorNote>}
      <SheetActions>
        <Button type="submit" disabled={!hostname.trim() || install.isPending}>{install.isPending ? t.common.working : tm.install}</Button>
        <Button type="button" variant="ghost" onClick={onDone}>{t.common.cancel}</Button>
      </SheetActions>
    </form>
  )
}

function Ready({ server }: { server: MailServer }) {
  const tm = useT().mail
  const can = useCan()
  const navigate = useNavigate()
  const search = useSearch({ strict: false }) as { domain?: string }
  const domains = useQuery({ queryKey: domainsKey, queryFn: () => api<MailDomain[]>('/mail/domains') })
  const [adding, setAdding] = useState(false)
  const selected = domains.data?.find((d) => d.id === search.domain) ?? domains.data?.[0]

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
                    <span className="text-xs text-muted">{tm.mailboxCount(d.accounts)}</span>
                  </button>
                </li>
              ))}
            </ul>
          )}
        </Panel>
        <div className="min-w-0 space-y-6">
          {selected ? <Domain key={selected.id} domain={selected} server={server} /> : domains.data && domains.data.length > 0 && <p className="text-sm text-muted">{tm.pickDomain}</p>}
        </div>
      </div>

      <Sheet open={adding} onOpenChange={setAdding} title={tm.addDomainTitle} description={tm.addDomainDescription}>
        {adding && <AddDomain onDone={(id) => { setAdding(false); if (id) navigate({ to: '/mail', search: { domain: id } }) }} />}
      </Sheet>
    </>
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

function AddDomain({ onDone }: { onDone: (id?: string) => void }) {
  const t = useT()
  const tm = t.mail
  const qc = useQueryClient()
  const [name, setName] = useState('')
  const add = useMutation({
    mutationFn: () => api<MailDomain>('/mail/domains', { method: 'POST', body: { name: name.trim() } }),
    onSuccess: (d) => {
      void qc.invalidateQueries({ queryKey: domainsKey })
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
      {add.error && <ErrorNote>{add.error.message}</ErrorNote>}
      <SheetActions>
        <Button type="submit" disabled={!name.trim() || add.isPending}>{add.isPending ? t.common.working : tm.add}</Button>
        <Button type="button" variant="ghost" onClick={() => onDone()}>{t.common.cancel}</Button>
      </SheetActions>
    </form>
  )
}

function Domain({ domain, server }: { domain: MailDomain; server: MailServer }) {
  const t = useT()
  const tm = t.mail
  const can = useCan()
  const qc = useQueryClient()
  const navigate = useNavigate()
  const [checked, setChecked] = useState(false)
  const detail = useQuery({
    queryKey: ['mail', 'domain', domain.id, checked],
    queryFn: () => api<MailDomainDetail>(`/mail/domains/${domain.id}${checked ? '?check=1' : ''}`),
    // The server makes the domain's second DKIM key a moment after the domain: read again.
    refetchInterval: () => (Date.now() - new Date(domain.created_at).getTime() < 30_000 ? 3000 : false),
  })
  const remove = useMutation({
    mutationFn: () => api<void>(`/mail/domains/${domain.id}`, { method: 'DELETE' }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: domainsKey })
      navigate({ to: '/mail', search: {} })
    },
  })
  const records = [...(detail.data?.records ?? [])].sort((a, b) => recordRank(a) - recordRank(b))
  const [showOptional, setShowOptional] = useState(false)
  const optional = records.filter((r) => !r.required).length
  const shown = showOptional ? records : records.filter((r) => r.required)

  return (
    <>
      <Panel
        title={<span dir="ltr">{domain.name}</span>}
        actions={can.remove && domain.accounts === 0 && (
          <ConfirmButton label={tm.deleteDomain} confirm={tm.yesDelete} pending={remove.isPending} onConfirm={() => remove.mutate()} />
        )}
      >
        {remove.error && <div className="p-4"><ErrorNote>{remove.error.message}</ErrorNote></div>}
        <div className="flex flex-wrap items-center justify-between gap-3 border-b border-line px-4 py-3">
          <div>
            <h3 className="text-sm">{tm.records}</h3>
            <p className="text-xs text-muted">{tm.recordsHint}</p>
          </div>
          <Button type="button" variant="ghost" disabled={detail.isFetching}
            onClick={() => (checked ? void detail.refetch() : setChecked(true))}>
            {detail.isFetching && checked ? tm.checking : tm.check}
          </Button>
        </div>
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
                {shown.map((r) => (
                  <RecordRow key={`${r.type} ${r.name} ${r.value}`} record={r} />
                ))}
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
      <Mailboxes domain={domain} />
      <Panel title={tm.connect}>
        <div className="space-y-2 p-4 text-sm">
          <p className="text-xs text-muted">{tm.connectHint}</p>
          <p><span className="text-muted">{tm.incoming}:</span> <code dir="ltr">{server.hostname}:993 SSL/TLS</code></p>
          <p><span className="text-muted">{tm.outgoing}:</span> <code dir="ltr">{server.hostname}:465 SSL/TLS · 587 STARTTLS</code></p>
          <p className="text-xs text-muted">{tm.username}</p>
        </div>
      </Panel>
    </>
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

  return (
    <Panel
      title={tm.mailboxes}
      actions={can.admin && <Button type="button" className="h-8 px-3 text-xs" onClick={() => setSheet('new')}>{tm.addMailbox}</Button>}
    >
      {!accounts.data ? (
        <div className="p-4"><QueryState loading={accounts.isPending} error={accounts.error} what={tm.what} /></div>
      ) : accounts.data.length === 0 ? (
        <Empty title={tm.noMailboxes} />
      ) : (
        <ul className="divide-y divide-line">
          {accounts.data.map((a) => <MailboxRow key={a.id} account={a} domain={domain} onEdit={() => setSheet(a)} onPassword={setShown} />)}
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
    </Panel>
  )
}

function MailboxRow({ account: a, domain, onEdit, onPassword }: {
  account: MailAccount
  domain: MailDomain
  onEdit: () => void
  onPassword: (a: MailAccount) => void
}) {
  const [sheet, setSheet] = useState<'app-passwords' | 'alerts' | null>(null)
  const tm = useT().mail
  const can = useCan()
  const qc = useQueryClient()
  const invalidate = () => {
    void qc.invalidateQueries({ queryKey: ['mail', 'accounts', domain.id] })
    void qc.invalidateQueries({ queryKey: domainsKey })
  }
  const reset = useMutation({
    mutationFn: () => api<MailAccount>(`/mail/accounts/${a.id}/password`, { method: 'PUT', body: {} }),
    onSuccess: onPassword,
  })
  const remove = useMutation({
    mutationFn: () => api<void>(`/mail/accounts/${a.id}`, { method: 'DELETE' }),
    onSuccess: invalidate,
  })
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
        {(reset.error || remove.error) && <p className="text-xs text-danger">{(reset.error ?? remove.error)?.message}</p>}
      </div>
      {can.admin && (
        <div className="flex flex-wrap items-center gap-2">
          <Button type="button" variant="ghost" onClick={onEdit}>{tm.edit}</Button>
          <Button type="button" variant="ghost" onClick={() => setSheet('app-passwords')}>{tm.appPasswords}</Button>
          <Button type="button" variant="ghost" onClick={() => setSheet('alerts')}>{tm.alerts}</Button>
          <ConfirmButton variant="ghost" label={tm.resetPassword} confirm={tm.yesReset} pending={reset.isPending} onConfirm={() => reset.mutate()} />
          <ConfirmButton label={tm.deleteMailbox} confirm={tm.yesDeleteMailbox} pending={remove.isPending} onConfirm={() => remove.mutate()} />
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
      <SheetActions>
        <Button type="submit" disabled={(!account && !localPart.trim()) || save.isPending}>{save.isPending ? t.common.working : account ? tm.save : tm.create}</Button>
        <Button type="button" variant="ghost" onClick={() => onDone()}>{t.common.cancel}</Button>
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

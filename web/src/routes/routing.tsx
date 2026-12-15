import { groupDomains, rootDomain } from '../lib/domain-groups'
import { useCan } from '../lib/roles'
import { useZones, usePowerDNS } from '../lib/powerdns'
import { PowerDNSPanel, ZonePanel } from '../components/powerdns'
import { SearchBox } from '../components/list-controls'
import { mailServerQuery } from './mail'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { toast } from '@yusufceng1z/ding-react'
import { useState, type FormEvent } from 'react'
import { Link, useNavigate, useParams } from '@tanstack/react-router'
import { ConfirmDialog } from '../components/confirm-dialog'
import { RoutingBoard } from '../components/routing'
import { Sheet, SheetActions } from '../components/sheet'
import { Badge, Button, CheckOption, ErrorNote, Field, PageHeader, Panel } from '../components/ui'
import { api, routesQuery, routesByHost, hostHref, objectStoreQuery, panelSettingsQuery, registrySettingsQuery } from '../lib/api'
import { useT } from '../lib/i18n'

function useMailDomains() {
  return useQuery({ queryKey: ['mail', 'domains'], queryFn: () => api<{ name: string; id: string; pending: boolean }[]>('/mail/domains') })
}

function useDomainInventory() {
  const t = useT()
  const routes = useQuery(routesQuery)
  const redirects = useQuery({ queryKey: redirectsKey, queryFn: () => api<Redirect[]>('/redirects') })
  const mail = useMailDomains()
  const server = useQuery(mailServerQuery).data
  const panel = useQuery({ ...panelSettingsQuery, retry: false }).data
  const registry = useQuery({ ...registrySettingsQuery, retry: false }).data
  const storage = useQuery({ ...objectStoreQuery, retry: false }).data
  const zones = useZones()
  const owner = useCan().serverOwner
  const enabled = usePowerDNS().data?.enabled
  const hosts = new Map<string, Set<string>>()
  const counts = new Map<string, number>()
  function add(host: string | undefined, label?: string) {
    if (!host) return
    const labels = hosts.get(host) ?? new Set<string>()
    if (label) labels.add(label)
    hosts.set(host, labels)
  }
  for (const group of routesByHost(routes.data ?? [])) {
    add(group.hostname)
    counts.set(group.hostname, group.routes.length)
  }
  for (const r of redirects.data ?? []) add(r.hostname, t.routing.redirects)
  for (const d of mail.data ?? []) add(d.name, 'Mail')
  if (owner && enabled) for (const zone of zones.data ?? []) add(zone, 'PowerDNS')
  add(panel?.domain, t.routing.panel)
  if (registry?.enabled) add(registry.domain, t.routing.registry)
  if (storage?.enabled) add(storage.domain, t.routing.storage)
  if (server?.enabled) add(server.hostname, 'Mail server')
  const error = routes.error ?? redirects.error ?? mail.error ?? (enabled && zones.error)
  return { groups: groupDomains(hosts, counts), hosts, counts, error, loading: routes.isLoading, owner, server, mail: mail.data }
}

export function DomainsPage() {
  const t = useT()
  const navigate = useNavigate()
  const [name, setName] = useState('')
  const [filter, setFilter] = useState('')
  const { groups, error, loading, owner } = useDomainInventory()
  const query = filter.trim().toLowerCase()
  const shown = [...groups.keys()].filter(h => h.includes(query) || groups.get(h)!.children.some(child => child.includes(query))).sort()
  const hostname = name.toLowerCase().trim().replace(/\.$/, '')
  return <div className="space-y-6">
    <PageHeader title={t.routing.domains} subtitle="Select a domain to manage routes, redirects and DNS records." />
    <form className="flex flex-wrap items-end gap-3" onSubmit={e => {
      e.preventDefault()
      void navigate({ to: '/domains/$hostname', params: { hostname } })
    }}>
      <Field label="New domain" name="domain" required dir="ltr" placeholder="example.com" value={name} onChange={e => setName(e.target.value)} />
      <Button disabled={!/^(\*\.)?[a-z0-9-]+(\.[a-z0-9-]+)*$/.test(hostname)}>Open domain →</Button>
    </form>
    {error && <ErrorNote>{error.message}</ErrorNote>}
    <Panel title={t.routing.domains + ' (' + groups.size + ')'} actions={(groups.size > 6 || !!filter) && <SearchBox label="Filter domains" value={filter} onChange={setFilter} />}>
      <div className="divide-y divide-line">
        {shown.map(host => <Link key={host} to="/domains/$hostname" params={{ hostname: host }} className="flex items-center gap-4 px-4 py-4 text-sm hover:bg-raised">
          <span dir="ltr" className="grow break-all">{host}</span>
          <span className="flex flex-wrap justify-end gap-2">
            {!!groups.get(host)!.children.length && <Badge tone="muted">{groups.get(host)!.children.length} subdomains</Badge>}
            {!!groups.get(host)!.routes && <Badge tone="muted">{groups.get(host)!.routes} {t.routing.what}</Badge>}
            {[...groups.get(host)!.labels].filter(label => label === 'Mail' || label === 'PowerDNS').map(label => <Badge tone="muted" key={label}>{label}</Badge>)}
          </span>
          <span className="text-accent">→</span>
        </Link>)}
        {!shown.length && <p className="p-5 text-sm text-muted">{loading ? 'Loading…' : filter ? 'No matching domains.' : 'Open a domain above and add a route or DNS zone to save it here.'}</p>}
      </div>
    </Panel>
    {owner && <PowerDNSPanel />}
  </div>
}

export function RoutingPage() {
  const { hostname } = useParams({ strict: false }) as { hostname: string }
  return <DomainDetail key={hostname} hostname={hostname} />
}

function DomainDetail({ hostname }: { hostname: string }) {
  const t = useT()
  const { groups, hosts, counts, owner, server, mail: mailDomains } = useDomainInventory()
  const root = rootDomain(hostname)
  const children = groups.get(root)?.children.filter(h => h.endsWith('.' + hostname)).sort() ?? []
  const qc = useQueryClient()
  const addMail = useMutation({
    mutationFn: () => api<{ dns_warning?: string }>('/mail/domains', { method: 'POST', body: { name: hostname } }),
    onSuccess: result => {
      if (result.dns_warning) toast.error(result.dns_warning)
      else toast.success('Mail enabled')
      void qc.invalidateQueries({ queryKey: ['mail', 'domains'] })
      void qc.invalidateQueries({ queryKey: ['powerdns', 'zones', hostname] })
    },
    onError: error => toast.error(error.message),
  })
  const mail = mailDomains?.find(d => d.name === hostname)
  return (
    <div className="space-y-6">
      <PageHeader title={<span dir="ltr" className="break-all">{hostname}</span>} crumbs={root === hostname ? <Link to="/domains" className="hover:text-accent">← {t.routing.domains}</Link>
        : <Link to="/domains/$hostname" params={{ hostname: root }} className="hover:text-accent">← {root}</Link>}
        actions={mail ? <Link to="/mail" search={{ domain: mail.id }} className="text-sm text-accent">Mail →</Link>
          : owner && server?.enabled && server.hostname !== hostname && !hostname.startsWith('*.') && hostname.includes('.') &&
            <ConfirmDialog tone="primary" label="Enable mail" title="Enable mail for this domain?" message="Add this domain to the mail server and publish missing mail records if PowerDNS manages its zone." confirm="Enable mail" pending={addMail.isPending} onConfirm={() => addMail.mutate()} />} />
      {children.length > 0 && <Panel title={`Subdomains (${children.length})`}>
        <div className="divide-y divide-line">
          {children.map(host => <Link key={host} to="/domains/$hostname" params={{ hostname: host }} className="flex items-center gap-3 px-4 py-3 text-sm hover:bg-raised">
            <span dir="ltr" className="min-w-0 grow break-all">{host}</span>
            <span className="flex flex-wrap justify-end gap-2">
              {counts.has(host) && <Badge tone="muted">{counts.get(host)} {t.routing.what}</Badge>}
              {[...hosts.get(host)!].map(label => <Badge tone="muted" key={label}>{label}</Badge>)}
            </span>
            <span className="text-accent">→</span>
          </Link>)}
        </div>
      </Panel>}
      <RoutingBoard domain={hostname} intro="Routes for this hostname and its subdomains. Each path can point to a different app." />
      {owner && !hostname.startsWith('*.') && hostname.includes('.') && <ZonePanel name={hostname} mail={!!mail && !mail.pending} />}
      <Redirects domain={hostname} />
      <BuiltInHosts domain={hostname} />
    </div>
  )
}

/** The panel, the built-in registry and the built-in storage have hostnames of their own.
 * They are not routes to apps, but they are part of what the proxy serves. */
function BuiltInHosts({ domain }: { domain: string }) {
  const t = useT()
  const tr = t.routing
  const panel = useQuery({ ...panelSettingsQuery, retry: false }).data
  const registry = useQuery({ ...registrySettingsQuery, retry: false }).data
  const storage = useQuery({ ...objectStoreQuery, retry: false }).data
  const rows = [
    panel?.domain ? { host: panel.domain, httpOnly: panel.tls_mode === 'http_only', label: tr.panel, to: '/settings' as const } : null,
    registry?.enabled && registry.domain ? { host: registry.domain, httpOnly: registry.tls_mode === 'http_only', label: tr.registry, to: '/registry/builtin' as const } : null,
    storage?.enabled && storage.domain ? { host: storage.domain, httpOnly: storage.tls_mode === 'http_only', label: tr.storage, to: '/storage' as const } : null,
  ].filter((r) => r !== null).filter(r => r.host === domain)
  if (rows.length === 0) return null
  return (
    <Panel title={tr.builtIn}>
      <p className="border-b border-line px-4 py-3 text-xs text-muted">{tr.builtInHint}</p>
      <ul className="divide-y divide-line">
        {rows.map((r) => (
          <li key={r.host} className="flex flex-wrap items-center justify-between gap-x-6 gap-y-2 px-4 py-3 text-sm">
            <span className="flex min-w-0 flex-wrap items-center gap-3">
              <a href={hostHref(r.host, r.httpOnly)} target="_blank" rel="noreferrer" dir="ltr" className="text-fg [overflow-wrap:anywhere] hover:text-accent">{r.host}</a>
              <span aria-hidden className="text-muted rtl:-scale-x-100">→</span>
              <span className="text-muted">{r.label}</span>
              {r.httpOnly && <Badge tone="muted">{t.common.httpOnly}</Badge>}
            </span>
            <Link to={r.to} className="text-xs text-muted hover:text-fg">{tr.configure}</Link>
          </li>
        ))}
      </ul>
    </Panel>
  )
}

type Redirect = { id: string; hostname: string; target: string; tls_mode: string; created_at: string }

const redirectsKey = ['redirects'] as const

/** Hostnames that only send their visitors to another one (www to the apex, an old name to the new). */
function Redirects({ domain }: { domain: string }) {
  const t = useT()
  const tr = t.routing
  const qc = useQueryClient()
  const [adding, setAdding] = useState(false)
  const redirects = useQuery({ queryKey: redirectsKey, queryFn: () => api<Redirect[]>('/redirects') })
  const scoped = redirects.data?.filter(r => r.hostname === domain || r.hostname.endsWith(`.${domain}`))
  const remove = useMutation({
    mutationFn: (id: string) => api<void>(`/redirects/${encodeURIComponent(id)}`, { method: 'DELETE' }),
    onSuccess: () => { toast.success(tr.redirectRemoved) },
    onError: (e) => { toast.error(e.message) },
    onSettled: () => { void qc.invalidateQueries({ queryKey: redirectsKey }) },
  })
  return (
    <>
      <Panel title={tr.redirects} actions={<Button type="button" variant="ghost" onClick={() => setAdding(true)}>{tr.redirectAdd}</Button>}>
        <p className="border-b border-line px-4 py-3 text-xs text-muted">{tr.redirectsHint}</p>
        {redirects.error ? (
          <div className="p-4"><ErrorNote>{redirects.error.message}</ErrorNote></div>
        ) : !scoped?.length ? (
          <p className="px-4 py-6 text-center text-sm text-muted">{tr.redirectNone}</p>
        ) : (
          <ul className="divide-y divide-line">
            {scoped.map((r) => (
              <li key={r.id} className="flex flex-wrap items-center justify-between gap-x-6 gap-y-2 px-4 py-3 text-sm">
                <span className="flex min-w-0 flex-wrap items-center gap-3">
                  <a href={hostHref(r.hostname, r.tls_mode === 'http_only')} target="_blank" rel="noreferrer" dir="ltr" className="text-fg [overflow-wrap:anywhere] hover:text-accent">{r.hostname}</a>
                  <span aria-hidden className="text-muted rtl:-scale-x-100">→</span>
                  <span dir="ltr" className="text-muted [overflow-wrap:anywhere]">{r.target}</span>
                  {r.tls_mode === 'http_only' && <Badge tone="muted">{t.common.httpOnly}</Badge>}
                </span>
                <ConfirmDialog label={tr.redirectRemove} title={tr.redirectRemoveTitle} message={tr.redirectRemoveMessage(r.hostname)} confirm={tr.redirectRemove}
                  pending={remove.isPending && remove.variables === r.id} disabled={remove.isPending} onConfirm={() => remove.mutate(r.id)} />
              </li>
            ))}
          </ul>
        )}
      </Panel>
      <Sheet open={adding} onOpenChange={setAdding} title={tr.redirectAdd} description={tr.redirectSheet}>
        {adding && <RedirectForm domain={domain} onDone={() => setAdding(false)} />}
      </Sheet>
    </>
  )
}

function RedirectForm({ domain, onDone }: { domain: string; onDone: () => void }) {
  const t = useT()
  const tr = t.routing
  const qc = useQueryClient()
  const [hostname, setHostname] = useState(domain)
  const [target, setTarget] = useState('')
  const [httpOnly, setHttpOnly] = useState(false)
  const save = useMutation({
    mutationFn: () => api<Redirect>('/redirects', { method: 'POST', body: { hostname, target, tls_mode: httpOnly ? 'http_only' : 'auto' } }),
    onSuccess: () => {
      toast.success(tr.redirectAdded)
      void qc.invalidateQueries({ queryKey: redirectsKey })
      onDone()
    },
  })
  function submit(e: FormEvent) {
    e.preventDefault()
    save.mutate()
  }
  return (
    <form onSubmit={submit} className="space-y-5 p-5">
      <Field name="redirect-hostname" dir="ltr" required autoFocus placeholder="www.example.com" autoComplete="off" spellCheck={false}
        label={tr.redirectFrom} hint={tr.redirectFromHint} hintTooltip value={hostname} onChange={(e) => setHostname(e.target.value)} />
      <Field name="redirect-target" dir="ltr" required placeholder="example.com" autoComplete="off" spellCheck={false}
        label={tr.redirectTo} hint={tr.redirectToHint} hintTooltip value={target} onChange={(e) => setTarget(e.target.value)} />
      <CheckOption checked={httpOnly} onChange={setHttpOnly} label={tr.redirectHttpOnly} hint={tr.redirectHttpOnlyHint} />
      {save.error && <ErrorNote>{save.error.message}</ErrorNote>}
      <SheetActions>
        <Button type="submit" disabled={!hostname.trim() || !target.trim() || save.isPending}>{save.isPending ? t.common.saving : tr.redirectAdd}</Button>
        <Button type="button" variant="ghost" disabled={save.isPending} onClick={onDone}>{t.common.cancel}</Button>
      </SheetActions>
    </form>
  )
}

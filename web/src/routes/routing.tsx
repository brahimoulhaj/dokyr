import { groupDomains, rootDomain } from '../lib/domain-groups'
import { useCan } from '../lib/roles'
import { useZones, usePowerDNS } from '../lib/powerdns'
import { PowerDNSPanel, ZonePanel, DomainSetup } from '../components/powerdns'
import { SearchBox } from '../components/list-controls'
import { mailServerQuery } from '../lib/mail'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { toast } from '@yusufceng1z/ding-react'
import { useState, type FormEvent } from 'react'
import { Link, useNavigate, useParams, useSearch } from '@tanstack/react-router'
import { ConfirmDialog } from '../components/confirm-dialog'
import { DomainHosts } from '../components/domain-hosts'
import { GlobeHemisphereWest } from '@phosphor-icons/react/dist/csr/GlobeHemisphereWest'
import { TreeStructure } from '@phosphor-icons/react/dist/csr/TreeStructure'
import { Plus } from '@phosphor-icons/react/dist/csr/Plus'
import { Stack } from '@phosphor-icons/react/dist/csr/Stack'
import { ArrowsLeftRight } from '@phosphor-icons/react/dist/csr/ArrowsLeftRight'
import { Sheet, SheetActions } from '../components/sheet'
import { Badge, Button, CheckOption, cx, ErrorNote, Field, PageHeader, Panel } from '../components/ui'
import { TabNav } from '../components/tabs'
import { api, routesQuery, routesByHost, hostHref, objectStoreQuery, panelSettingsQuery, registrySettingsQuery } from '../lib/api'
import { useT } from '../lib/i18n'

function useMailDomains() {
  return useQuery({ queryKey: ['mail', 'domains'], queryFn: () => api<{ name: string; id: string; pending: boolean }[]>('/mail/domains') })
}

function useDomainInventory() {
  const t = useT()
  const { serverOwner: owner, limited } = useCan()
  const routes = useQuery(routesQuery)
  const redirects = useQuery({ queryKey: redirectsKey, queryFn: () => api<Redirect[]>('/redirects') })
  const mail = useMailDomains()
  const server = useQuery(mailServerQuery).data
  const panel = useQuery({ ...panelSettingsQuery, retry: false }).data
  const registry = useQuery({ ...registrySettingsQuery, enabled: !limited, retry: false }).data
  const storage = useQuery({ ...objectStoreQuery, enabled: !limited, retry: false }).data
  const zones = useZones()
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
  if (server?.enabled) add(server.hostname, t.routing.mailServer)
  const error = routes.error ?? redirects.error ?? mail.error ?? (enabled && zones.error)
  return { dnsEnabled: owner && enabled, zoneNames: zones.data, groups: groupDomains(hosts, counts), hosts, routes, redirects: redirects.data, error, loading: routes.isLoading, owner, server, mail: mail.data }
}

export function DomainsPage() {
  const t = useT()
  const navigate = useNavigate()
  const can = useCan()
  const [adding, setAdding] = useState(false)
  const [filter, setFilter] = useState('')
  const { groups, error, loading, owner, dnsEnabled, zoneNames } = useDomainInventory()
  const query = filter.trim().toLowerCase()
  const shown = [...groups.keys()].filter(h => h.includes(query) || groups.get(h)!.children.some(child => child.includes(query))).sort()
  return <div className="space-y-6">
    <PageHeader title={t.routing.domains} subtitle={t.routing.domainsIntro}
      actions={can.write && <Button onClick={() => setAdding(true)}><Plus weight="bold" aria-hidden />{t.routing.addDomain}</Button>} />
    <Sheet open={adding} onOpenChange={setAdding} title={t.routing.addDomain}>
      {adding && <DomainSetup onOpen={(hostname, dns) => {
        setAdding(false)
        void navigate({ to: '/domains/$hostname', params: { hostname }, search: dns ? { tab: 'dns' } : {} })
      }} />}
    </Sheet>
    {error && <ErrorNote>{error.message}</ErrorNote>}
    <Panel title={t.routing.domains + ' (' + groups.size + ')'} actions={(groups.size > 6 || !!filter) && <SearchBox label={t.routing.filterDomains} value={filter} onChange={setFilter} />}>
      <div className="divide-y divide-line">
        {shown.map(host => <div key={host} className="flex flex-wrap items-center gap-x-4 px-4 hover:bg-raised">
          <Link to="/domains/$hostname" params={{ hostname: host }} className="flex min-w-0 flex-1 flex-wrap items-center gap-3 py-4 text-sm">
            <span dir="ltr" className="grow break-all">{host}</span>
            <span className="flex flex-wrap justify-end gap-2">
              {!!groups.get(host)!.children.length && <Badge tone="muted">{t.routing.subdomainCount(groups.get(host)!.children.length)}</Badge>}
              {!!groups.get(host)!.routes && <Badge tone="muted">{t.routing.pathCount(groups.get(host)!.routes)}</Badge>}
              {[...groups.get(host)!.labels].filter(label => label === 'Mail' || label === 'PowerDNS').map(label => <Badge tone="muted" key={label}>{label}</Badge>)}
            </span>
            <span className="text-accent">→</span>
          </Link>
          {dnsEnabled && zoneNames?.includes(host) && <Link to="/domains/$hostname" params={{ hostname: host }} search={{ tab: 'dns' }}
            className="my-2 inline-flex items-center gap-2 border border-line bg-surface px-3 py-2 text-xs text-accent hover:border-accent">
            <Stack size={15} aria-hidden />{t.routing.dnsRecords}
          </Link>}
        </div>)}
        {!shown.length && <p className="p-5 text-sm text-muted">{loading ? t.common.loading(t.routing.domains) : filter ? t.routing.noMatch : t.routing.noDomainsYet}</p>}
      </div>
    </Panel>
    {owner && <PowerDNSPanel />}
  </div>
}

export function RoutingPage() {
  const { hostname } = useParams({ strict: false }) as { hostname: string }
  return <DomainDetail key={hostname} hostname={hostname} />
}

function belongsTo(host: string, domain: string) {
  return host === domain || (host.endsWith('.' + domain) && rootDomain(host) === rootDomain(domain))
}

function DomainDetail({ hostname }: { hostname: string }) {
  const t = useT()
  const tr = t.routing
  const { hosts, routes, redirects, owner, server, mail: mailDomains, error } = useDomainInventory()
  const { limited } = useCan()
  const root = rootDomain(hostname)
  const search = useSearch({ from: '/app/domains/$hostname' })
  const canDNS = owner && !hostname.startsWith('*.') && hostname.includes('.')
  const tab = search.tab === 'dns' && !canDNS ? undefined : search.tab
  const inDomain = (host: string) => belongsTo(host, hostname)
  const names = [...hosts.keys()].filter(inDomain).sort((a, b) => a === hostname ? -1 : b === hostname ? 1 : a.localeCompare(b))
  const tabs = [
    { id: undefined, label: tr.hosts, icon: TreeStructure, count: names.length },
    ...(canDNS ? [{ id: 'dns' as const, label: tr.dnsRecords, icon: Stack, count: undefined }] : []),
    { id: 'redirects' as const, label: tr.redirects, icon: ArrowsLeftRight, count: redirects?.filter(r => inDomain(r.hostname)).length },
  ]
  const qc = useQueryClient()
  const addMail = useMutation({
    mutationFn: () => api<{ dns_warning?: string }>('/mail/domains', { method: 'POST', body: { name: hostname } }),
    onSuccess: result => {
      if (result.dns_warning) toast.error(result.dns_warning)
      else toast.success(tr.mailEnabled)
      void qc.invalidateQueries({ queryKey: ['mail', 'domains'] })
      void qc.invalidateQueries({ queryKey: ['powerdns', 'zones', hostname] })
    },
    onError: error => toast.error(error.message),
  })
  const mail = mailDomains?.find(d => d.name === hostname)
  return (
    <div className="space-y-5">
      <PageHeader tab={`${hostname} · ${tr.domains}`} title={<span className="flex min-w-0 items-center gap-3 font-mono text-xl font-semibold normal-case">
        <GlobeHemisphereWest size={24} className="shrink-0 text-accent" aria-hidden />
        <span dir="ltr" className="break-all">{hostname}</span>
      </span>} crumbs={<div className="mb-3 flex flex-wrap items-center gap-2">
        <Link to="/domains" className="hover:text-accent">← {tr.domains}</Link>
        {root !== hostname && <><span>/</span><Link to="/domains/$hostname" params={{ hostname: root }} className="hover:text-accent">{root}</Link></>}
      </div>}
        actions={mail ? !limited && <Link to="/mail" search={{ domain: mail.id }} className="text-sm text-accent">Mail →</Link>
          : canDNS && server?.enabled && server.hostname !== hostname &&
            <ConfirmDialog tone="primary" label={tr.enableMail} title={tr.mailConfirm} message={tr.mailHint} confirm={tr.enableMail} pending={addMail.isPending} onConfirm={() => addMail.mutate()} />} />
      <TabNav label={hostname} current={tab} className="gap-2 sm:gap-5">
        {tabs.map(({ id, label, icon: Icon, count }) => <Link key={label} to="/domains/$hostname" params={{ hostname }} search={id ? { tab: id } : {}}
          aria-current={tab === id ? 'page' : undefined}
          className={cx('flex shrink-0 items-center gap-2 border-b-2 px-1 py-3 text-sm', tab === id ? 'border-accent font-medium text-fg' : 'border-transparent text-muted hover:text-fg')}>
          <Icon size={16} aria-hidden className={cx('hidden sm:block', tab === id && 'text-accent')} />
          {label}
          {!!count && <span className="text-xs text-muted">{count}</span>}
        </Link>)}
      </TabNav>
      {tab === 'dns' ? <ZonePanel name={hostname} mail={!!mail && !mail.pending} />
        : tab === 'redirects' ? <Redirects domain={hostname} />
          : <>
            {error && <ErrorNote>{error.message}</ErrorNote>}
            <DomainHosts domain={hostname} names={names} labels={hosts} routes={routes.data ?? []} loading={routes.isPending} />
            <BuiltInHosts domain={hostname} />
          </>}
    </div>
  )
}

/** The panel, the built-in registry and the built-in storage have hostnames of their own.
 * They are not routes to apps, but they are part of what the proxy serves. */
function BuiltInHosts({ domain }: { domain: string }) {
  const t = useT()
  const tr = t.routing
  const panel = useQuery({ ...panelSettingsQuery, retry: false }).data
  const { limited } = useCan()
  const registry = useQuery({ ...registrySettingsQuery, enabled: !limited, retry: false }).data
  const storage = useQuery({ ...objectStoreQuery, enabled: !limited, retry: false }).data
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
  const can = useCan()
  const [adding, setAdding] = useState(false)
  const redirects = useQuery({ queryKey: redirectsKey, queryFn: () => api<Redirect[]>('/redirects') })
  const scoped = redirects.data?.filter(r => belongsTo(r.hostname, domain))
  const remove = useMutation({
    mutationFn: (id: string) => api<void>(`/redirects/${encodeURIComponent(id)}`, { method: 'DELETE' }),
    onSuccess: () => { toast.success(tr.redirectRemoved) },
    onError: (e) => { toast.error(e.message) },
    onSettled: () => { void qc.invalidateQueries({ queryKey: redirectsKey }) },
  })
  return (
    <>
      <Panel title={tr.redirects} actions={can.write && <Button type="button" variant="ghost" onClick={() => setAdding(true)}>{tr.redirectAdd}</Button>}>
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
                {can.remove && <ConfirmDialog label={tr.redirectRemove} title={tr.redirectRemoveTitle} message={tr.redirectRemoveMessage(r.hostname)} confirm={tr.redirectRemove}
                  pending={remove.isPending && remove.variables === r.id} disabled={remove.isPending} onConfirm={() => remove.mutate(r.id)} />}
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

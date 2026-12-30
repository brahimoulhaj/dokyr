import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useQuery } from '@tanstack/react-query'
import { CaretRight } from '@phosphor-icons/react/dist/csr/CaretRight'
import { Plus } from '@phosphor-icons/react/dist/csr/Plus'
import { ArrowRight } from '@phosphor-icons/react/dist/csr/ArrowRight'
import { Cube } from '@phosphor-icons/react/dist/csr/Cube'
import { HardDrives } from '@phosphor-icons/react/dist/csr/HardDrives'
import { dnsQuery, routesByHost, type Route } from '../lib/api'
import { useT } from '../lib/i18n'
import { DnsBadge, DnsRecords, dnsState } from './dns'
import { fold, SearchBox } from './list-controls'
import { HostSection, RouteForm } from './routing'
import { Sheet } from './sheet'
import { Button, cx, Empty, Panel, QueryState } from './ui'
import { useCan } from '../lib/roles'

const columns = 'md:grid-cols-[minmax(0,1.4fr)_minmax(0,1fr)_10rem]'

export function DomainHosts({ domain, names, labels, routes, loading }: {
  domain: string
  names: string[]
  labels: Map<string, Set<string>>
  routes: Route[]
  loading: boolean
}) {
  const t = useT()
  const tr = t.routing
  const [query, setQuery] = useState('')
  const [kind, setKind] = useState('all')
  const [draft, setDraft] = useState<{ route?: Route; hostname?: string } | null>(null)
  const can = useCan()
  const known = routesByHost(routes)
  const byHost = new Map(known.map(h => [h.hostname, h.routes]))
  const q = fold(query.trim())
  const shown = names.filter(name => {
    const paths = byHost.get(name) ?? []
    if (kind === 'apps' && !paths.length) return false
    if (kind === 'services' && !labels.get(name)?.size) return false
    return !q || [name, ...(labels.get(name) ?? []), ...paths.flatMap(r => [name + r.path, r.app_name, r.project_name])].some(value => fold(value).includes(q))
  })
  return <div className="space-y-3">
    <div className="flex flex-wrap items-center gap-3">
      <div className="flex min-w-0 grow basis-full md:basis-56"><SearchBox value={query} onChange={setQuery} label={tr.filterHosts} /></div>
      <div className="flex items-center border border-line bg-surface">
        {Object.entries({ all: tr.allHosts, apps: t.lists.eventGroups.apps, services: tr.services }).map(([id, label]) =>
          <button key={id} type="button" className={cx('h-8 px-2 text-xs sm:px-3', kind === id ? 'bg-raised font-semibold text-fg' : 'text-muted hover:text-fg')}
            aria-pressed={kind === id} onClick={() => setKind(id)}>{label}</button>)}
      </div>
      {can.write && <Button className="ms-auto shrink-0 px-2! sm:px-4!" onClick={() => setDraft({ hostname: domain })}><Plus weight="bold" aria-hidden />{tr.connectApp}</Button>}
    </div>
    {loading && <QueryState loading error={null} what={tr.what} />}
    {!loading && <Panel>
      {!shown.length ? <Empty title={names.length ? tr.noHosts : tr.none}>
        {names.length ? <Button variant="ghost" onClick={() => { setKind('all'); setQuery('') }}>{tr.allHosts}</Button> : tr.noneHint}
      </Empty> : <>
        <div aria-hidden className={cx('hidden gap-4 border-b border-line bg-bg/50 py-3 ps-4 pe-14 text-xs font-medium text-muted md:grid', columns)}>
          <span className="ps-7">{tr.host}</span><span>{tr.destination}</span><span>DNS</span>
        </div>
        <ul className="divide-y divide-line">
          {shown.map(name => <HostRow key={name} domain={domain} name={name} routes={byHost.get(name) ?? []}
            services={[...(labels.get(name) ?? [])]} onRoute={route => setDraft(route ? { route } : { hostname: name })} />)}
        </ul>
      </>}
    </Panel>}
    <Sheet open={!!draft} onOpenChange={open => !open && setDraft(null)} title={draft?.route ? tr.edit : tr.connectApp} description={tr.addressHint}>
      {draft && <RouteForm draft={draft} submit={tr.connectApp} known={known} onDone={() => setDraft(null)} />}
    </Sheet>
  </div>
}

function HostRow({ domain, name, routes, services, onRoute }: {
  domain: string; name: string; routes: Route[]; services: string[]; onRoute: (route?: Route) => void
}) {
  const tr = useT().routing
  const dns = useQuery(dnsQuery(name))
  const [open, setOpen] = useState(false)
  const child = name !== domain
  const primary = routes.find(r => r.path === '/') ?? routes[0]
  return <li className={cx(open && 'bg-accent/5')}>
    <div className="flex items-center hover:bg-raised">
      <button type="button" aria-expanded={open} onClick={() => setOpen(!open)}
        className={cx('grid min-w-0 flex-1 grid-cols-[minmax(0,1fr)_auto] items-center gap-x-3 gap-y-1 py-3.5 ps-3 text-start md:gap-x-4 md:ps-4', columns)}>
        <span className="col-span-full flex min-w-0 items-center gap-3 md:col-span-1">
          <CaretRight size={14} aria-hidden weight="bold" className={cx('shrink-0 motion-safe:transition-transform', open ? 'rotate-90 text-accent' : 'text-muted rtl:rotate-180')} />
          <span dir="ltr" className="break-all text-sm font-semibold">{child ? name.slice(0, -domain.length - 1) : name}{child && <span className="font-normal text-muted">.{domain}</span>}</span>
        </span>
        <span className="flex min-w-0 items-center gap-2 ps-7 text-xs md:ps-0 md:text-sm">
          {primary ? <Cube size={16} className="shrink-0 text-muted" aria-hidden /> : <HardDrives size={16} className="shrink-0 text-muted" aria-hidden />}
          <span className="truncate">{primary ? primary.app_name : services.join(' · ')}</span>
          {routes.length > 1 && <span className="text-xs text-accent">+{routes.length - 1}</span>}
        </span>
        <span className="flex"><DnsBadge state={dnsState(dns)} /></span>
      </button>
      <span className="flex w-12 shrink-0 justify-center md:w-14">
        {child && <Link to="/domains/$hostname" params={{ hostname: name }} title={tr.manageHost} aria-label={tr.manageHost + ' ' + name}
          className="p-2 text-muted hover:bg-surface hover:text-accent"><ArrowRight size={16} className="rtl:rotate-180" /></Link>}
      </span>
    </div>
    {open && (primary
      ? <HostSection expanded hostname={name} routes={routes} total={routes.length} hidden={0} target="full" onRoute={onRoute} />
      : <div className="flex flex-wrap items-center justify-between gap-3 border-t border-line px-4 py-3">
          <DnsRecords dns={dns} />
          {child && <Link className="text-xs text-accent" to="/domains/$hostname" params={{ hostname: name }}>{tr.manageHost} →</Link>}
        </div>)}
  </li>
}

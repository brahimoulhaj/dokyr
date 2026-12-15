import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useEffect, useRef, useState } from 'react'
import { toast } from '@yusufceng1z/ding-react'
import { api } from '../lib/api'
import { dnsPath, statusKey, zoneKey, usePowerDNS, useZones, type DNSStatus } from '../lib/powerdns'
import { Button, ErrorNote, Field, Panel } from './ui'
import { ConfirmDialog } from './confirm-dialog'
import { Sheet, SheetActions } from './sheet'

export function PowerDNSPanel() {
  const qc = useQueryClient()
  const { data, error } = usePowerDNS()
  const [logs, setLogs] = useState<'container' | 'provisioning' | null>(null)
  const change = useMutation({
    mutationFn: (enabled: boolean) => api<DNSStatus>(dnsPath, { method: 'PUT', body: { enabled } }),
    onSuccess: status => {
      qc.setQueryData(statusKey, status)
      qc.removeQueries({ queryKey: zoneKey })
    },
  })
  const failure = change.error?.message ?? error?.message ?? data?.error
  return <Panel title="PowerDNS" actions={<div className="flex flex-wrap gap-2">
    {data?.operation && <Button variant="ghost" onClick={() => setLogs('provisioning')}>Provisioning log</Button>}
    <Button variant="ghost" onClick={() => setLogs('container')}>PowerDNS logs</Button>
    {data?.running && <ConfirmDialog label="Disable" title="Stop PowerDNS?" message="Delegated domains may stop resolving. Move them to another provider first. Zone data will be kept." confirm="Disable" pending={change.isPending} onConfirm={() => change.mutate(false)} />}
    {!data?.enabled && <Button disabled={!data || !!data.step || change.isPending} onClick={() => change.mutate(true)}>{data?.running ? 'Retry connection' : 'Enable PowerDNS'}</Button>}
  </div>}>
    <div className="space-y-2 p-4 text-sm text-muted">
      <p className="text-fg">{data?.step ?? (data?.enabled ? 'Running' : data?.running ? 'Running · API unavailable' : 'Disabled')}</p>
      <p>Host authoritative DNS on this server. Enabling pulls the image in the background and publishes TCP and UDP port 53. Choose which domains to manage individually.</p>
      {logs && <PowerDNSLogs initial={logs} onClose={() => setLogs(null)} />}
      {failure && <ErrorNote>{failure}</ErrorNote>}
    </div>
  </Panel>
}

type RRSet = { name: string; type: string; ttl: number; records: { content: string; disabled: boolean }[] }
const types = ['A', 'AAAA', 'CNAME', 'MX', 'TXT', 'SRV', 'CAA']
const hints: Record<string, string> = { A: '192.0.2.1', AAAA: '2001:db8::1', CNAME: 'www.example.com.', MX: '10 mail.example.com.', TXT: '"verification=value"', SRV: '0 5 443 server.example.com.', CAA: '0 issue "example.com"' }

export function ZonePanel({ name, mail }: { name: string; mail: boolean }) {
  const qc = useQueryClient()
  const status = usePowerDNS()
  const zones = useZones()
  const [ip, setIP] = useState('')
  const [draft, setDraft] = useState<RRSet | null>(null)
  const path = dnsPath + '/zones?name=' + encodeURIComponent(name)
  const active = !!zones.data?.includes(name)
  const zone = useQuery({
    queryKey: [...zoneKey, name], enabled: active && !!status.data?.enabled,
    queryFn: () => api<{ rrsets: RRSet[] }>(path),
  })
  const save = useMutation({
    mutationFn: ({ action, set }: { action: 'create' | 'mail' | 'DELETE' | 'REPLACE'; set?: RRSet }) => {
      if (action === 'create') return api<{ warning?: string } | null>(path, { method: 'POST', body: { ip: ip.trim() } })
      if (action === 'mail') return api<null>(dnsPath + '/mail?name=' + encodeURIComponent(name), { method: 'POST' })
      return api<null>(path, { method: 'PATCH', body: { ...set, changetype: action } })
    },
    onSuccess: result => {
      setDraft(null)
      if (result?.warning) toast.error(result.warning)
      else toast.success('DNS updated')
    },
    onSettled: () => { void qc.invalidateQueries({ queryKey: zoneKey }) },
  })
  if (!status.data?.enabled) return <Panel title="DNS"><p className="p-4 text-sm text-muted">Manage records with your DNS provider or <Link className="text-accent" to="/domains">enable PowerDNS</Link>.</p></Panel>
  const sets = zone.data?.rrsets ?? []
  const error = zones.error ?? zone.error ?? save.error
  return <Panel title="DNS records" actions={active && <Button onClick={() => {
    save.reset()
    setDraft({ name: '', type: 'A', ttl: 300, records: [] })
  }}>Add record</Button>}>
    {error && <div className="p-4"><ErrorNote>{error.message}</ErrorNote></div>}
    {!active && zones.data && <form className="space-y-4 p-4" onSubmit={e => { e.preventDefault(); save.mutate({ action: 'create' }) }}>
      <p className="text-sm text-muted">Create a zone for {name}. This adds nameserver addresses and any active mail settings. Copy existing records before switching providers.</p>
      <Field name="ip" label="Public IP of this DNS server" value={ip} required onChange={e => setIP(e.target.value)} />
      <Button disabled={save.isPending}>Create zone</Button>
    </form>}
    {zone.data && <>
      <div className="space-y-2 border-b border-line p-4 text-sm">
        <p>Nameservers for your registrar</p>
        {sets.filter(s => s.type === 'NS' && s.name === name + '.').flatMap(s => s.records).map(r =>
          <p key={r.content} className="select-all break-all text-accent" dir="ltr">{r.content.slice(0, -1)} · {sets.filter(s => s.name === r.content && ['A', 'AAAA'].includes(s.type)).flatMap(s => s.records.map(v => v.content)).join(', ')}</p>)}
        <p className="text-xs text-muted">Register these hosts and their IPs as glue at your registrar, then change the domain’s nameservers. Both names start on one server. Some registrars require distinct IPs. For redundancy, configure an independent secondary before delegation.</p>
        {mail && <Button variant="ghost" disabled={save.isPending} onClick={() => save.mutate({ action: 'mail' })}>Sync missing mail records</Button>}
      </div>
      <ul className="divide-y divide-line">{sets.map(set => <li key={set.name + set.type} className="flex flex-wrap items-center gap-3 p-4 text-sm">
        <div className="min-w-0 flex-1 space-y-1 break-all" dir="ltr">
          <p>{set.name} <span className="text-accent">{set.type}</span> <span className="text-xs text-muted">TTL {set.ttl}</span></p>
          {set.records.map(r => <p className="text-xs text-muted" key={r.content}>{r.disabled && <span className="text-warn">Disabled · </span>}{r.content}</p>)}
        </div>
        {types.includes(set.type) && <>
          <Button variant="ghost" onClick={() => { save.reset(); setDraft(set) }}>Edit</Button>
          <ConfirmDialog label="Delete" title="Delete this record set?" message={'Remove all ' + set.type + ' values for ' + set.name} confirm="Delete" disabled={save.isPending} onConfirm={() => save.mutate({ action: 'DELETE', set })} />
        </>}
      </li>)}</ul>
    </>}
    <Sheet open={!!draft} onOpenChange={() => setDraft(null)} title={draft?.name ? 'Edit record set' : 'Add record'}>
      {draft && <RecordForm name={name} initial={draft} sets={sets} pending={save.isPending} error={save.error} submit={set => save.mutate({ action: 'REPLACE', set })} />}
    </Sheet>
  </Panel>
}

function RecordForm({ name, initial, sets, pending, error, submit }: {
  name: string; initial: RRSet; sets: RRSet[]; pending: boolean; error: Error | null; submit: (set: RRSet) => void
}) {
  const [host, setHost] = useState(initial.name || '@')
  const [type, setType] = useState(initial.type)
  const [ttl, setTTL] = useState(initial.ttl)
  const [values, setValues] = useState(initial.records.map(r => r.content).join('\n'))
  const [disabled, setDisabled] = useState(() => new Set(initial.records.filter(r => r.disabled).map(r => r.content)))
  const contents = [...new Set(values.split('\n').map(line => line.trim()).filter(Boolean))]
  const h = host.trim().toLowerCase()
  const fqdn = h === '@' || h === name ? name + '.' : h.endsWith('.') ? h : h.endsWith('.' + name) ? h + '.' : h + '.' + name + '.'
  const duplicate = !initial.name && sets.some(s => s.name === fqdn && s.type === type)
  return <form className="space-y-5 p-5" onSubmit={e => {
    e.preventDefault()
    const records = contents.map(content => ({ content, disabled: disabled.has(content) }))
    submit({ name: fqdn, type, ttl, records })
  }}>
    <Field name="host" label="Name" hint="@ for the domain, or a subdomain such as www" value={host} disabled={!!initial.name} required onChange={e => setHost(e.target.value)} />
    <label className="block text-sm">Type<select className="mt-2 block w-full border border-line bg-bg p-2" value={type} disabled={!!initial.name} onChange={e => setType(e.target.value)}>
      {types.map(t => <option key={t}>{t}</option>)}
    </select></label>
    <Field name="ttl" label="TTL in seconds" type="number" min={1} required value={ttl} onChange={e => setTTL(Number(e.target.value))} />
    <label className="block text-sm">Values in DNS format, one per line<textarea dir="ltr" className="mt-2 block w-full border border-line bg-bg p-2" rows={5} placeholder={hints[type]} required value={values} onChange={e => setValues(e.target.value)} /></label>
    {contents.map(content => <label key={content} className="flex items-center gap-2 text-xs">
      <input type="checkbox" checked={disabled.has(content)} onChange={e => {
        const next = new Set(disabled)
        if (e.target.checked) next.add(content)
        else next.delete(content)
        setDisabled(next)
      }} />
      Disable <span dir="ltr" className="break-all">{content}</span>
    </label>)}
    {duplicate && <ErrorNote>Edit the existing record set to add another value.</ErrorNote>}
    {error && <ErrorNote>{error.message}</ErrorNote>}
    <SheetActions><Button disabled={pending || duplicate || !values.trim()}>Save records</Button></SheetActions>
  </form>
}

type DNSLine = { at: string; text: string }

export function PowerDNSLogs({ initial, onClose }: { initial: 'container' | 'provisioning'; onClose: () => void }) {
  const [source, setSource] = useState(initial)
  const status = usePowerDNS().data
  const op = status?.operation
  const provisioning = source === 'provisioning'
  const box = useRef<HTMLPreElement>(null)
  const follow = useRef(true)
  const log = useQuery({
    queryKey: ['powerdns', 'logs', source, op?.id],
    queryFn: () => api<DNSLine[]>(dnsPath + '/logs' + (provisioning ? '?operation=' + encodeURIComponent(op!.id) : '')),
    enabled: !provisioning || !!op,
    retry: false,
    refetchInterval: provisioning ? status?.step ? 1000 : false : 2500,
  })
  useEffect(() => {
    if (follow.current && box.current) box.current.scrollTop = box.current.scrollHeight
  }, [log.data])
  return <Sheet open onOpenChange={open => { if (!open) onClose() }} title="PowerDNS logs">
    <div className="min-h-0">
      <div className="flex gap-2 border-b border-line p-3">
        <Button variant={provisioning ? 'primary' : 'ghost'} disabled={!op} onClick={() => { follow.current = true; setSource('provisioning') }}>Provisioning</Button>
        <Button variant={!provisioning ? 'primary' : 'ghost'} onClick={() => { follow.current = true; setSource('container') }}>Container</Button>
      </div>
      <p className="px-4 py-2 text-xs text-muted">{provisioning ? status?.step ?? 'Last operation' : 'Last 200 lines · refreshes automatically'}</p>
      {log.error && <ErrorNote>{log.error.message}</ErrorNote>}
      <pre ref={box} dir="ltr" aria-live="polite" onScroll={e => {
        const el = e.currentTarget
        follow.current = el.scrollHeight - el.clientHeight - el.scrollTop < 24
      }} className="min-h-0 flex-1 overflow-auto bg-bg p-4 font-mono text-xs leading-5 whitespace-pre-wrap break-words">
        {log.data?.length ? log.data.map((line, index) => <div key={index}><span className="text-muted">{new Date(line.at).toLocaleTimeString()}  </span>{line.text}</div>)
          : log.isLoading ? 'Loading…' : 'No log entries yet.'}
      </pre>
    </div>
  </Sheet>
}

import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { Button, ConfirmButton, ErrorNote, Field, Panel, QueryState } from '../components/ui'
import { Sheet } from '../components/sheet'
import { api } from '../lib/api'
import { formatBytes } from '../lib/format'
import { useT } from '../lib/i18n'

type Availability = 'active' | 'pause' | 'drain'
type Node = {
  id: string
  version: string
  hostname: string
  address: string
  role: 'manager' | 'worker'
  state: string
  availability: Availability
  cpus: number
  memory_bytes: number
  architecture: string
  engine: string
}

type RuntimeApp = { id: string; name: string; eligible: boolean; swarm: boolean; current: string }
type Plan = { containers: number; overlay: string; resume: boolean }

const nodesKey = ['docker', 'nodes'] as const

export function ServersSettings() {
  const t = useT().servers
  const [snapshot, setSnapshot] = useState('')
  const [joining, setJoining] = useState(false)
  const query = useQuery({
    queryKey: nodesKey,
    queryFn: () => api<{ enabled: boolean; nodes: Node[]; apps: RuntimeApp[] | null }>('/docker/nodes'),
    refetchInterval: 15000,
  })
  if (!query.data || query.error) return <QueryState loading={query.isPending} error={query.error} what={t.title} />
  if (!query.data.enabled) return <Migration onSuccess={setSnapshot} />
  const nodes = query.data.nodes
  return (
    <>
      <Panel title={t.title} actions={<Button type="button" onClick={() => setJoining(true)}>{t.add}</Button>}>
        <p className="border-b border-line px-4 py-3 text-sm text-muted">{t.scope}</p>
        <ul className="divide-y divide-line">
          {nodes.map((node) => <NodeRow key={node.id} node={node} />)}
        </ul>
        <p className="border-t border-line px-4 py-3 text-xs text-muted">{t.help}</p>
      </Panel>
      {snapshot && <p className="break-all text-xs text-muted">{t.snapshot} · <code>{snapshot}</code></p>}
      {query.data.apps && query.data.apps.length > 0 && <Panel title={t.runtimes}>
        <ul className="divide-y divide-line">{query.data.apps.map(app => <RuntimeRow key={app.id} app={app} />)}</ul>
      </Panel>}
      <Sheet open={joining} onOpenChange={setJoining} title={t.add}>
        <div className="space-y-4 text-sm">
          <p>{t.managerStep}</p>
          <pre className="overflow-x-auto border border-line bg-bg p-3 text-xs">sudo docker swarm join-token worker</pre>
          <p>{t.workerStep}</p>
        </div>
      </Sheet>
    </>
  )
}

function NodeRow({ node }: { node: Node }) {
  const t = useT().servers
  const client = useQueryClient()
  const change = useMutation({
    mutationFn: (availability: Availability) => api<void>('/docker/nodes/' + node.id + '/availability', {
      method: 'PUT', body: { availability, version: node.version },
    }),
    onSettled: () => client.invalidateQueries({ queryKey: nodesKey }),
  })
  return (
    <li className="space-y-3 p-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="min-w-0 space-y-1">
          <div className="flex flex-wrap items-center gap-2">
            <strong className="break-all text-sm">{node.hostname || node.id}</strong>
            <span className="border border-line px-1.5 text-xs text-muted">{t[node.role]}</span>
            <span className={node.state === 'ready' ? 'text-xs text-accent' : 'text-xs text-danger'}>{node.state}</span>
            <span className="text-xs text-muted">{t[node.availability]}</span>
          </div>
          <p dir="ltr" className="break-words font-mono text-xs text-muted">
            {node.address} · {node.cpus} CPU · {formatBytes(node.memory_bytes)} · {node.architecture} · Docker {node.engine}
          </p>
        </div>
        {node.role === 'worker' && (
          <div key={node.version} className="flex flex-wrap gap-2">
            {node.availability !== 'active' && <Button type="button" variant="ghost" disabled={change.isPending} onClick={() => change.mutate('active')}>{t.activate}</Button>}
            {node.availability === 'active' && <Button type="button" variant="ghost" disabled={change.isPending} onClick={() => change.mutate('pause')}>{t.pauseAction}</Button>}
            {node.availability !== 'drain' && <ConfirmButton label={t.drainAction} confirm={t.confirm} disabled={change.isPending} pending={change.isPending} onConfirm={() => change.mutate('drain')} />}
          </div>
        )}
      </div>
      {change.error && <ErrorNote>{change.error.message}</ErrorNote>}
    </li>
  )
}

function Migration({ onSuccess }: { onSuccess: (snapshot: string) => void }) {
  const t = useT().servers
  const client = useQueryClient()
  const [address, setAddress] = useState('')
  const [backups, setBackups] = useState(false)
  const check = useMutation({ mutationFn: () => api<Plan>('/docker/migration') })
  const migrate = useMutation({
    mutationFn: () => api<{ snapshot: string }>('/docker/migration', { method: 'POST', body: { address: address.trim(), backups } }),
    onSuccess: async ({ snapshot }) => {
      onSuccess(snapshot)
      await client.invalidateQueries({ queryKey: ['docker'] })
    },
  })
  const containers = useT().dockerMetrics.containers
  const plan = check.data
  return <Panel title={t.title}>
    <div className="max-w-xl space-y-4 p-4 text-sm">
      <p>{t.standalone}</p>
      {plan && !migrate.error && <>
        <p className="text-muted">{t.plan}</p>
        <p className="font-mono text-xs">{plan.overlay} · {containers} {plan.containers}</p>
        <Field label={t.address} value={address} placeholder="10.0.0.5" dir="ltr" onChange={e => setAddress(e.target.value)} />
        <label className="flex items-start gap-2"><input className="mt-1" type="checkbox" checked={backups} onChange={e => setBackups(e.target.checked)} />{t.backups}</label>
        <Button disabled={!address.trim() || !backups || migrate.isPending || migrate.isSuccess} onClick={() => migrate.mutate()}>
          {plan.resume ? t.resume : t.enable}{migrate.isPending && '…'}
        </Button>
      </>}
      {(check.error || migrate.error) && <ErrorNote>{(check.error || migrate.error)?.message}</ErrorNote>}
      {(!plan || migrate.error) && <Button disabled={check.isPending} onClick={() => { migrate.reset(); check.mutate() }}>
        {check.error || migrate.error ? t.retry : t.check}{check.isPending && '…'}
      </Button>}
    </div>
  </Panel>
}

function RuntimeRow({ app }: { app: RuntimeApp }) {
  const t = useT().servers
  const client = useQueryClient()
  const change = useMutation({
    mutationFn: (runtime: string) => api<void>('/docker/runtime/' + app.id, { method: 'PUT', body: { runtime } }),
    onSuccess: () => client.invalidateQueries({ queryKey: nodesKey }),
  })
  return <li className="flex flex-wrap items-center justify-between gap-3 p-4 text-sm">
    <div>
      <strong className="break-all">{app.name}</strong>
      <p className="text-xs text-muted">{t.current} · {app.current === 'swarm' ? 'Swarm' : app.current ? t.container : '—'}</p>
      {!app.eligible && <p className="text-xs text-muted">{t.blocked}</p>}
      {change.error && <ErrorNote>{change.error.message}</ErrorNote>}
    </div>
    <label className="flex flex-wrap items-center gap-2 text-xs">{t.next}
      <select className="border border-line bg-surface p-2" disabled={!app.eligible || change.isPending}
        value={app.swarm ? 'swarm' : 'standalone'} onChange={e => change.mutate(e.target.value)}>
        <option value="standalone">{t.container}</option>
        <option value="swarm">Swarm</option>
      </select>
    </label>
  </li>
}

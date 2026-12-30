import { EditNetwork, NetworkLabel, useCurrentNetwork } from '../components/network'
import { DatabaseHost, useServers } from '../components/app-placement'
import { ResourceMetrics } from '../components/resource-metrics'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link, useNavigate, useParams, useSearch } from '@tanstack/react-router'
import { Fragment, useState } from 'react'
import { ConfirmModal } from '../components/confirm-dialog'
import { Button, CheckOption, ConfirmButton, ErrorNote, Field, PageHeader, Panel, QueryState, cx } from '../components/ui'
import { TabNav } from '../components/tabs'
import { api, projectsQuery } from '../lib/api'
import { databaseCatalogQuery, databaseOperationsQuery, databaseQuery, databasesQuery, engineLabel, nameClash, versionLabel, type DatabaseAccepted, type DatabaseInstance, type DatabaseOperation, type ManagedDatabase } from '../lib/databases'
import { submitDatabaseOperation } from '../lib/database-operations'
import { useT } from '../lib/i18n'
import { withToast } from '../lib/toasts'
import { DatabaseSelect, DatabaseStatus } from './databases'
import { DatabaseBackups } from '../components/database-backups'
import { DatabaseAccess } from '../components/database-access'
import { DatabasePublicAccess, PublicConnection } from '../components/database-public'
import { useCan } from '../lib/roles'
import { databaseTabs, type DatabaseTab } from '../lib/tabs'
import { Editable } from '../components/editable'


export function DatabasePage() {
  const can = useCan()
  const { databaseId } = useParams({ from: '/app/databases/$databaseId' })
  const search = useSearch({ from: '/app/databases/$databaseId' })
  const db = useQuery(databaseQuery(databaseId))
  // Redis has no databases and users to manage, and no backups, Adminer or public port.
  const sql = db.data?.engine !== 'redis'
  // The connection is a password: not for viewers.
  const tabs = databaseTabs.filter((key) => (sql || (key !== 'access' && key !== 'backups')) && (key !== 'connection' || can.write))
  const tab = tabs.find((key) => key === search.tab) ?? 'overview'
  const projects = useQuery(projectsQuery)
  const operations = useQuery(databaseOperationsQuery)
  const t = useT()
  const qc = useQueryClient()
  const action = useMutation({
    mutationFn: (op: 'start' | 'stop' | 'restart') => submitDatabaseOperation(() => api<DatabaseAccepted>(`/databases/${databaseId}/${op}`, { method: 'POST' }), t.databases.operationRunning[op](db.data?.name ?? '')),
    onSettled: () => qc.invalidateQueries({ queryKey: ['databases'] }),
  })
  const d = db.data
  const busy = action.isPending || d?.status === 'provisioning' || d?.status === 'stopping' || operations.data?.some((op) => op.instance_id === databaseId) === true
  const ready = d?.status === 'running' && d.runtime === 'running' && d.desired_state === 'running'
  const active = d && ['running', 'restarting', 'paused'].includes(d.runtime)
  const label = (key: DatabaseTab) => key === 'backups' ? t.databases.backupsTab : t.databases[key]
  return <div className="space-y-6">
    <PageHeader tab={d && `${label(tab)} · ${d.name}`} title={<>{d?.name ?? t.databases.title}{d && <DatabaseStatus value={d.status === 'running' && d.runtime !== 'running' ? d.runtime : d.status} />}</>} crumbs={<Link to="/databases" className="hover:text-fg">{t.databases.title}</Link>}
      subtitle={d && `${engineLabel(d.engine)} ${versionLabel(d.version)}`}
      actions={d && can.write && <>
        <div className="flex items-center gap-2">
          <Button variant="ghost" disabled={busy || ready} onClick={() => action.mutate('start')}>{t.databases.start}</Button>
          <ConfirmButton variant="ghost" label={t.databases.stop} confirm={t.databases.confirmStop} disabled={busy || (!active && d.desired_state === 'stopped')} pending={action.isPending} onConfirm={() => action.mutate('stop')} />
          <ConfirmButton variant="ghost" label={t.databases.restart} confirm={t.databases.confirmRestart} disabled={busy || !active} pending={action.isPending} onConfirm={() => action.mutate('restart')} />
        </div>
        {sql && <div className="border-s border-line ps-3">
          <Button variant="ghost" className="whitespace-nowrap" disabled={busy || !ready} onClick={() => window.open(`/api/databases/${d.id}/adminer/`, '_blank', 'noopener,noreferrer')}>{t.databases.openAdminer}<span aria-hidden="true">↗</span></Button>
        </div>}
      </>} />
    <QueryState loading={db.isPending} error={db.error} what={t.databases.title} />
    {action.error && <ErrorNote>{action.error.message}</ErrorNote>}
    {d?.error && <ErrorNote>{d.error}</ErrorNote>}
    {d && <>
      <TabNav label={t.databases.title} current={tab} className="gap-4">
        {tabs.map((key) => <Link key={key} to="/databases/$databaseId" params={{ databaseId }} search={{ tab: key }} aria-current={tab === key ? 'page' : undefined}
          className={cx('border-b-2 px-1 py-2 text-sm whitespace-nowrap', tab === key ? 'border-accent text-accent' : 'border-transparent text-muted hover:text-fg')}>{label(key)}</Link>)}
      </TabNav>
      {tab === 'overview' && <>
        <Panel title={t.databases.overview}><dl className="grid gap-x-6 gap-y-4 p-4 text-sm sm:grid-cols-2 xl:grid-cols-3">
          <Detail label={t.databases.project}><Link to="/projects/$projectId" params={{ projectId: d.project_id }} className="text-accent hover:underline">{projects.data?.find((p) => p.id === d.project_id)?.name ?? d.project_id}</Link></Detail>
          {sql && <><Detail label={t.databases.database}>{d.database_name}</Detail><Detail label={t.databases.username}>{d.username}</Detail></>}
          <Detail label={t.databases.host}>{d.host}</Detail><Detail label={t.databases.runtime}><DatabaseStatus value={d.runtime} /></Detail>
          <Detail label={t.databases.cpu}>{d.cpu_limit || t.databases.unlimited}</Detail><Detail label={t.databases.memory}>{d.memory_mb || t.databases.unlimited}</Detail>
          <Detail label={t.databases.volume}>{d.volume} <DatabaseHost worker={d.worker_id} /></Detail>
        </dl></Panel>
        <p className="text-xs text-muted">{t.databases.privateHint}{!sql && ` ${t.databases.redisHint}`}</p>
      </>}
      {tab === 'backups' && <DatabaseBackups d={d} busy={!!busy} />}
      {tab === 'connection' && <Connection key={d.id} d={d} busy={busy} />}
      {tab === 'access' && <Editable><DatabaseAccess d={d} busy={busy} /></Editable>}
      {tab === 'logs' && <DatabaseLogs id={d.id} />}
      {tab === 'metrics' && <ResourceMetrics kind="databases" id={d.id} />}
      {tab === 'settings' && <Editable className="space-y-5">
        <RenameDatabase key={`${d.id}:${d.name}`} d={d} busy={busy} />
        <DatabasePlacement d={d} busy={busy} />
        <DatabaseProject key={`${d.id}:${d.project_id}`} d={d} busy={busy} />
        {sql && <DatabasePublicAccess d={d} busy={busy} />}
        {can.remove && <RemoveDatabase d={d} busy={busy} />}
      </Editable>}
    </>}
  </div>
}

function Detail({ label, children }: { label: string; children: React.ReactNode }) {
  return <div className="min-w-0"><dt className="mb-1 text-xs text-muted">{label}</dt><dd className="break-all">{children}</dd></div>
}

function CopyValue({ value }: { value: string }) {
  const t = useT()
  const [copied, setCopied] = useState(false)
  const [failed, setFailed] = useState(false)
  return <div className="space-y-2"><div className="flex items-start gap-2"><code dir="ltr" className="min-w-0 flex-1 break-all border border-line bg-bg p-3 text-xs select-all">{value}</code>
    <Button variant="ghost" onClick={async () => { try { await navigator.clipboard.writeText(value); setCopied(true); setFailed(false) } catch { setFailed(true) } }}>{copied ? t.common.copied : t.common.copy}</Button>
  </div>{failed && <ErrorNote>{t.databases.copyFailed}</ErrorNote>}</div>
}

function Connection({ d, busy }: { d: DatabaseInstance; busy: boolean }) {
  const t = useT()
  const all = useQuery(databasesQuery)
  // Credentials stay in component memory only, not the shared query cache.
  const [details, setDetails] = useState<Record<string, string> | null>(null)
  const reveal = useMutation({ mutationFn: () => api<Record<string, string>>(`/databases/${d.id}/connection`), onSuccess: setDetails, gcTime: 0 })
  return <div className="space-y-5">
    <Panel title={t.databases.reference}><div className="space-y-3 p-4">
      {nameClash(d, all.data ?? []) && <p className="text-xs text-warn">{t.databases.nameClash(d.name)} <Link to="/databases/$databaseId" params={{ databaseId: d.id }} search={{ tab: 'settings' }} className="underline">{t.databases.rename}</Link></p>}
      <p className="text-xs text-muted">{d.shared ? t.databases.sharedReferenceHint : t.databases.referenceHint}</p><CopyValue value={`\${db.${d.name}.URL}`} />
      <p className="text-xs text-muted">{['HOST', 'PORT', 'DATABASE', 'USERNAME', 'PASSWORD'].map((key, i) => <Fragment key={key}>{i > 0 && ' · '}<bdi dir="ltr">{`\${db.${d.name}.${key}}`}</bdi></Fragment>)}</p>
    </div>{d.engine !== 'redis' && <OtherReferences d={d} busy={busy} />}</Panel>
    <Panel title={t.databases.connection}><div className="space-y-4 p-4">
      <p className="text-xs text-muted">{t.databases.revealHint}</p>
      <Button variant="ghost" disabled={reveal.isPending} onClick={() => { if (details) { setDetails(null); reveal.reset() } else reveal.mutate() }}>{details ? t.databases.hide : t.databases.reveal}</Button>
      {reveal.error && <ErrorNote>{reveal.error.message}</ErrorNote>}
      {details && <div className="space-y-4">{Object.entries(details).map(([key, value]) => <div key={key}><p className="mb-1 text-xs text-muted">{key}</p><CopyValue value={value} /></div>)}</div>}
    </div></Panel>
    <PublicConnection d={d} copy={(value) => <CopyValue value={value} />} />
  </div>
}

/** The references of the databases added to the instance after its first one. */
function OtherReferences({ d, busy }: { d: DatabaseInstance; busy: boolean }) {
  const t = useT().databases
  const qc = useQueryClient()
  const catalog = useQuery(databaseCatalogQuery(d.id))
  const [asking, setAsking] = useState(false)
  const [target, setTarget] = useState<ManagedDatabase | null>(null) // kept while the dialog closes
  const user = catalog.data?.users.find((u) => u.initial)
  const give = useMutation({
    mutationFn: (database: string) => submitDatabaseOperation(() => api<{ operation: DatabaseOperation }>(`/databases/${d.id}/grants`, { method: 'PUT', body: { user_id: user?.id, database_id: database, access: 'full' } }), t.operationRunning.grant_update(d.name)),
    onSuccess: () => qc.invalidateQueries({ queryKey: databaseOperationsQuery.queryKey }),
  })
  const others = catalog.data?.databases.filter((db) => db.name !== d.database_name) ?? []
  if (catalog.error) return <div className="border-t border-line p-4"><ErrorNote>{catalog.error.message}</ErrorNote></div>
  if (!others.length) return null
  return <div className="space-y-4 border-t border-line p-4">
    <div className="space-y-1"><h3 className="text-sm">{t.otherReferences}</h3><p className="text-xs text-muted">{t.otherReferencesHint(d.username)}</p></div>
    <ul className="space-y-4">{others.map((db) => <li key={db.id}>
      <p className="mb-1 text-xs text-muted"><bdi>{db.name}</bdi></p>
      {catalog.data?.grants.some((g) => g.user_id === user?.id && g.database_id === db.id)
        ? <CopyValue value={`\${db.${d.name}.${db.name}.URL}`} />
        : <div className="flex flex-wrap items-center justify-between gap-2 border border-line p-3 text-xs">
            <span className="text-warn">{t.referenceNoAccess(d.username)}</span>
            <Button variant="ghost" className="h-8! px-3! text-xs!" disabled={busy || give.isPending || d.status !== 'running' || d.runtime !== 'running'} onClick={() => { setTarget(db); setAsking(true) }}>{t.giveAccess}</Button>
          </div>}
    </li>)}</ul>
    {give.error && <ErrorNote>{give.error.message}</ErrorNote>}
    {target && <ConfirmModal open={asking} onOpenChange={setAsking} tone="primary" title={t.giveAccessTitle(d.username, target.name)} message={t.giveAccessMessage} confirm={t.giveAccess} onConfirm={() => give.mutate(target.id)} />}
  </div>
}

function DatabaseLogs({ id }: { id: string }) {
  const t = useT()
  const logs = useQuery({ queryKey: ['database-logs', id], queryFn: () => api<{ text: string; stream: string; time: string }[]>(`/databases/${id}/logs`), refetchInterval: 3000 })
  return <Panel title={t.databases.logs}>
    <div className="p-4"><QueryState loading={logs.isPending} error={logs.error} what={t.databases.logs} />
      {logs.data && <pre dir="ltr" tabIndex={0} aria-label={t.databases.logs} className="max-h-[32rem] overflow-auto whitespace-pre-wrap break-all text-xs leading-relaxed">{logs.data.length ? logs.data.map((l) => `${l.time} ${l.text}`).join('\n') : t.databases.noLogs}</pre>}
    </div>
  </Panel>
}

function RenameDatabase({ d, busy }: { d: DatabaseInstance; busy: boolean }) {
  const t = useT()
  const qc = useQueryClient()
  const [name, setName] = useState(d.name)
  const save = useMutation({
    mutationFn: () => withToast(() => api<DatabaseInstance>(`/databases/${d.id}`, { method: 'PATCH', body: { name } }), {
      loading: t.databases.renaming, success: t.databases.renamed, error: t.databases.renameFailed,
    }),
    onSuccess: (next) => {
      qc.setQueryData(databaseQuery(d.id).queryKey, next)
      qc.invalidateQueries({ queryKey: ['databases'] })
    },
  })
  return <Panel title={t.databases.renameTitle}><form className="max-w-xl space-y-4 p-4" onSubmit={(e) => { e.preventDefault(); if (name !== d.name) save.mutate() }}>
    <fieldset disabled={busy || save.isPending} className="space-y-4">
      <Field name="rename-database" label={t.common.name} hint={t.databases.nameHint} required maxLength={48} pattern="[a-z][a-z0-9\-]*" autoComplete="off" value={name} onChange={(e) => { setName(e.target.value); save.reset() }} />
      <p className="text-xs text-muted">{t.databases.renameHint(d.name)}</p>
      {save.error && <ErrorNote>{save.error.message}</ErrorNote>}
      <Button disabled={!name || name === d.name}>{save.isPending ? t.common.saving : t.databases.rename}</Button>
    </fieldset>
  </form></Panel>
}

function DatabasePlacement({ d, busy }: { d: DatabaseInstance; busy: boolean }) {
  const current = useCurrentNetwork(d.vpc, d.project_id)
  if (current === undefined) return null
  return <DatabasePlacementForm key={JSON.stringify([d.id, current, d.swarm_service])} d={d} busy={busy} current={current} />
}

function DatabasePlacementForm({ d, busy, current }: { d: DatabaseInstance; busy: boolean; current: string | null }) {
  const t = useT()
  const qc = useQueryClient()
  const servers = useServers()
  const [vpc, setVpc] = useState<string | null | undefined>(current)
  const [swarm, setSwarm] = useState(d.swarm_service)
  const stopped = d.status === 'stopped' && d.desired_state === 'stopped'
  const save = useMutation({
    mutationFn: () => api<DatabaseInstance>(`/databases/${d.id}/placement`, {
      method: 'PUT',
      body: { vpc: vpc === current ? undefined : vpc, swarm_service: swarm === d.swarm_service ? undefined : swarm },
    }),
    onSuccess: updated => {
      qc.setQueryData(databaseQuery(d.id).queryKey, updated)
      qc.invalidateQueries({ queryKey: ['databases'] })
      qc.invalidateQueries({ queryKey: ['vpcs'] })
    },
  })
  return <Panel title={t.project.dbPlacement}>
    <form className="max-w-xl space-y-4 p-4 text-sm" onSubmit={e => { e.preventDefault(); save.mutate() }}>
      <p>{t.servers.current} · {d.swarm_service ? 'Swarm' : t.servers.container} · <NetworkLabel full value={d.vpc} projectId={d.project_id} /></p>
      <EditNetwork value={vpc} onChange={setVpc} projectId={d.project_id} current={current} />
      {servers.owner && <label className="flex items-center gap-2">
        <input type="checkbox" checked={swarm} disabled={!!d.worker_id || !servers.data?.enabled} onChange={e => setSwarm(e.target.checked)} />
        Swarm · {t.servers.manager}
      </label>}
      <p className="text-xs text-muted">{t.project.dbVpcHint}</p>
      {!stopped && <p className="text-xs text-warn">{t.project.stopFirst}</p>}
      {save.error && <ErrorNote>{save.error.message}</ErrorNote>}
      <Button disabled={busy || !stopped || vpc === undefined || save.isPending || (vpc === current && swarm === d.swarm_service)}>{t.common.save}</Button>
    </form>
    <DatabaseSharing d={d} busy={busy} onShared={current === null} />
  </Panel>
}

/** Opens the instance to every project of the team, or closes it: at once, unlike the form above. */
function DatabaseSharing({ d, busy, onShared }: { d: DatabaseInstance; busy: boolean; onShared: boolean }) {
  const t = useT().databases
  const can = useCan()
  const qc = useQueryClient()
  const [asking, setAsking] = useState(false)
  const save = useMutation({
    mutationFn: (shared: boolean) => withToast(() => api<DatabaseInstance>(`/databases/${d.id}/sharing`, { method: 'PUT', body: { shared } }), {
      loading: t.sharedSaving, success: t.sharedSaved, error: t.sharedFailed,
    }),
    onSuccess: (next) => qc.setQueryData(databaseQuery(d.id).queryKey, next),
    // After a failure too: a database that could not be closed again still shows as open.
    onSettled: () => qc.invalidateQueries({ queryKey: ['databases'] }),
  })
  const why = !can.admin ? t.sharedAdmin : d.shared ? '' : d.worker_id ? t.sharedWorker : d.swarm_service ? t.sharedSwarm : onShared ? t.sharedLegacy : ''
  return <div className="border-t border-line p-4 text-sm"><div className="max-w-xl space-y-3">
    <CheckOption label={t.sharedAccess} checked={d.shared} disabled={busy || save.isPending || why !== ''} onChange={() => setAsking(true)} />
    <p className="text-xs text-muted">{t.sharedAccessHint(d.name)}</p>
    <p className="text-xs text-warn">{t.sharedAccessWarn}</p>
    {why && <p className="text-xs text-muted">{why}</p>}
    {save.error && <ErrorNote>{save.error.message}</ErrorNote>}
    <ConfirmModal open={asking} onOpenChange={setAsking} tone={d.shared ? 'danger' : 'primary'} title={d.shared ? t.sharedOffTitle : t.sharedOnTitle}
      message={d.shared ? t.sharedOffMessage : t.sharedOnMessage} confirm={d.shared ? t.sharedOff : t.sharedOn} onConfirm={() => save.mutate(!d.shared)} />
  </div></div>
}

function DatabaseProject({ d, busy }: { d: DatabaseInstance; busy: boolean }) {
  const t = useT()
  const qc = useQueryClient()
  const projects = useQuery(projectsQuery)
  const [projectId, setProjectId] = useState(d.project_id)
  const save = useMutation({
    mutationFn: () => withToast(() => api<DatabaseInstance>(`/databases/${d.id}`, { method: 'PATCH', body: { project_id: projectId } }), {
      loading: t.databases.projectSaving, success: t.databases.projectSaved, error: t.databases.projectSaveFailed,
    }),
    onSuccess: (next) => {
      qc.setQueryData(databaseQuery(d.id).queryKey, next)
      qc.invalidateQueries({ queryKey: ['databases'] })
    },
  })
  return <Panel title={t.databases.project}><form className="max-w-xl space-y-4 p-4" onSubmit={(e) => { e.preventDefault(); if (projectId !== d.project_id) save.mutate() }}>
    <QueryState loading={projects.isPending} error={projects.error} what={t.databases.project} />
    <fieldset disabled={busy || save.isPending} className="space-y-4">
      <DatabaseSelect label={t.databases.project} value={projectId} onChange={(id) => { setProjectId(id); save.reset() }}>
        {!projects.data?.some((p) => p.id === d.project_id) && <option value={d.project_id}>{d.project_id}</option>}
        {projects.data?.map((p) => <option key={p.id} value={p.id}>{p.name}</option>)}
      </DatabaseSelect>
      <p className="text-xs text-muted">{d.vpc == null ? t.databases.projectMoveHint : <NetworkLabel value={d.vpc} projectId={d.project_id} />}</p>
      {save.error && <ErrorNote>{save.error.message}</ErrorNote>}
      <Button disabled={!projects.data?.length || projectId === d.project_id}>{save.isPending ? t.common.saving : t.common.save}</Button>
    </fieldset>
  </form></Panel>
}

function RemoveDatabase({ d, busy }: { d: DatabaseInstance; busy: boolean }) {
  const t = useT()
  const [name, setName] = useState('')
  const qc = useQueryClient()
  const navigate = useNavigate()
  const remove = useMutation({ mutationFn: () => submitDatabaseOperation(() => api<{ operation: DatabaseOperation }>(`/databases/${d.id}`, { method: 'DELETE', body: { name } }), t.databases.operationRunning.delete(d.name)), onSuccess: () => {
    qc.removeQueries({ queryKey: ['databases', d.id] })
    qc.invalidateQueries({ queryKey: ['databases'] })
    navigate({ to: '/databases' })
  } })
  return <Panel title={t.databases.remove}><div className="max-w-xl space-y-4 p-4">
    <p className="text-sm text-muted">{t.databases.deleteHint}</p><code className="block break-all text-xs">{d.volume}</code>
    <form className="space-y-4" onSubmit={(e) => { e.preventDefault(); if (name === d.name) remove.mutate() }}>
      <Field name="confirm-name" label={t.databases.confirmName} placeholder={d.name} autoComplete="off" value={name} onChange={(e) => setName(e.target.value)} />
      {remove.error && <ErrorNote>{remove.error.message}</ErrorNote>}
      <Button variant="danger" disabled={busy || remove.isPending || name !== d.name}>{remove.isPending ? t.common.working : t.databases.remove}</Button>
    </form>
  </div></Panel>
}

import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useMemo, useState } from 'react'
import { toast } from '@yusufceng1z/ding-react'
import { ConfirmDialog } from '../components/confirm-dialog'
import { ListToolbar, Pager, SearchBox, ToolbarSelect, fold, usePages } from '../components/list-controls'
import { Sheet, SheetActions } from '../components/sheet'
import { Badge, Button, CheckOption, Empty, ErrorNote, Field, PageHeader, Panel, QueryState } from '../components/ui'
import { projectsQuery } from '../lib/api'
import { submitDatabaseOperation } from '../lib/database-operations'
import { databasesQuery } from '../lib/databases'
import { useT } from '../lib/i18n'
import { copyDokployDatabase, importDokploy, listDokploy, type DokployConnection, type DokployNote, type DokployService } from '../lib/migrations'
import { withToast } from '../lib/toasts'
import { DatabaseSelect } from './databases'

type Target = { projectId: string; from: DokployConnection }

const kindNames = { postgres: 'PostgreSQL', mysql: 'MySQL', mariadb: 'MariaDB', mongo: 'MongoDB', redis: 'Redis' } as const
const tones = { linked: 'accent', check: 'warn', skipped: 'muted' } as const

/** The API key lives in this component's state only, so leaving the page forgets it. */
export function MigrationsPage() {
  const t = useT().migrations
  const [target, setTarget] = useState<Target | null>(null)
  const [editing, setEditing] = useState(true)
  return (
    <div className="space-y-6">
      <PageHeader title={t.title} subtitle={t.subtitle}
        actions={target && !editing && <Button variant="ghost" onClick={() => setEditing(true)}>{t.change}</Button>} />
      {(editing || !target) && <Connect initial={target} onConnect={(v) => { setTarget(v); setEditing(false) }} />}
      {target && !editing && <Services target={target} />}
    </div>
  )
}

function Connect({ initial, onConnect }: { initial: Target | null; onConnect: (v: Target) => void }) {
  const all = useT()
  const t = all.migrations
  const projects = useQuery(projectsQuery)
  const [project, setProject] = useState(initial?.projectId ?? '')
  const [url, setUrl] = useState(initial?.from.url ?? 'http://dokploy:3000')
  const [key, setKey] = useState(initial?.from.api_key ?? '')
  const [insecure, setInsecure] = useState(initial?.from.insecure_tls ?? false)
  const projectId = project || projects.data?.[0]?.id || ''
  return (
    <Panel title={t.connect}>
      <form className="max-w-xl space-y-5 p-5" autoComplete="off" onSubmit={(e) => { e.preventDefault(); onConnect({ projectId, from: { url: url.trim(), api_key: key.trim(), insecure_tls: insecure } }) }}>
        {!window.isSecureContext && <p role="alert" className="border border-warn px-3 py-2 text-xs text-warn">{t.plainHttp}</p>}
        <QueryState loading={projects.isPending} error={projects.error} what={all.shell.projects} />
        {projects.data?.length === 0
          ? <p className="text-sm text-muted">{t.noProjects} <Link to="/projects" className="text-accent underline">{all.shell.projects}</Link></p>
          : <DatabaseSelect label={t.project} value={projectId} onChange={setProject}>{projects.data?.map((p) => <option key={p.id} value={p.id}>{p.name}</option>)}</DatabaseSelect>}
        <div className="space-y-1.5">
          <Field name="dokploy-url" type="url" dir="ltr" label={t.url} hint={t.urlHint} required value={url} onChange={(e) => setUrl(e.target.value)} />
          <code dir="ltr" className="block overflow-x-auto border border-line bg-bg px-3 py-2 text-xs whitespace-nowrap">docker network connect dokploy-network dokyr</code>
        </div>
        <Field name="dokploy-key" type="password" dir="ltr" autoComplete="off" label={t.apiKey} hint={t.apiKeyHint} required value={key} onChange={(e) => setKey(e.target.value)} />
        <CheckOption checked={insecure} onChange={setInsecure} label={t.insecure} hint={t.insecureHint} />
        <Button type="submit" disabled={!projectId}>{t.load}</Button>
      </form>
    </Panel>
  )
}

function Services({ target }: { target: Target }) {
  const t = useT().migrations
  const [q, setQ] = useState('')
  const [kind, setKind] = useState('all')
  const [copying, setCopying] = useState<DokployService | null>(null)
  // The key of the cache names the server, not the API key.
  const list = useQuery({
    queryKey: ['dokploy', target.projectId, target.from.url] as const,
    queryFn: () => listDokploy(target.projectId, target.from),
    retry: false,
    gcTime: 0,
    refetchOnWindowFocus: false,
  })
  const services = useMemo(() => list.data?.apps ?? [], [list.data])
  const rows = useMemo(() => {
    const needle = fold(q.trim())
    return services.filter((s) => (kind === 'all' || s.kind === kind) && (!needle || fold([s.name, s.service, s.project_name, ...s.domains].join(' ')).includes(needle)))
  }, [services, q, kind])
  const pages = usePages(rows, [q, kind])
  const kinds = [...new Set(services.map((s) => s.kind))]
  const names = new Set(services.map((s) => s.name))
  const others = list.data?.notes.filter((n) => !names.has(n.app)) ?? []

  if (list.isPending) return <p role="status" className="text-sm text-muted">{t.loading}</p>
  if (!list.data) return <div className="space-y-3"><ErrorNote>{list.error?.message}</ErrorNote><Button variant="ghost" onClick={() => list.refetch()}>{t.refresh}</Button></div>
  return <>
    {list.error && <ErrorNote>{list.error.message}</ErrorNote>}
    <Panel title={t.services} actions={<Button variant="ghost" className="h-7 px-2 text-xs" disabled={list.isFetching} onClick={() => list.refetch()}>{t.refresh}</Button>}>
      {services.length === 0 ? <Empty title={t.empty} /> : <>
        <ListToolbar>
          <SearchBox label={t.search} value={q} onChange={setQ} />
          {kinds.length > 1 && <ToolbarSelect label={t.type} value={kind} onChange={setKind}
            options={[{ value: 'all', label: t.allTypes }, ...kinds.map((k) => ({ value: k, label: k === 'application' ? t.application : kindNames[k] }))]} />}
        </ListToolbar>
        {rows.length === 0 ? <Empty title={t.noMatch} /> : (
          <ul className="divide-y divide-line">
            {pages.shown.map((s) => <ServiceRow key={s.source} s={s} target={target} notes={list.data.notes.filter((n) => n.app === s.name)} onCopy={() => setCopying(s)} />)}
          </ul>
        )}
        <Pager {...pages} />
      </>}
    </Panel>
    {others.length > 0 && (
      <Panel title={t.notes}>
        <p className="px-4 pt-3 text-xs text-muted">{t.notesHint}</p>
        <ul className="divide-y divide-line">{others.map((n) => <li key={n.app + n.text} className="px-4 py-3"><span className="text-sm" dir="ltr">{n.app}</span><Notes notes={[n]} /></li>)}</ul>
      </Panel>
    )}
    <Sheet open={!!copying} onOpenChange={(open) => { if (!open) setCopying(null) }} title={copying ? t.copyTitle(copying.name) : ''}>
      {copying?.copy && <CopyForm s={copying} copy={copying.copy} target={target} onDone={() => setCopying(null)} />}
    </Sheet>
  </>
}

function Notes({ notes }: { notes: DokployNote[] }) {
  const kinds = useT().compose.kinds
  return (
    <ul className="space-y-1.5 pt-2">
      {notes.map((n) => (
        <li key={n.kind + n.text} className="flex items-start gap-2">
          <span className="shrink-0"><Badge tone={tones[n.kind]}>{kinds[n.kind]}</Badge></span>
          <span className="min-w-0 text-xs leading-relaxed text-muted [overflow-wrap:anywhere]"><bdi>{n.text}</bdi></span>
        </li>
      ))}
    </ul>
  )
}

function ServiceRow({ s, target, notes, onCopy }: { s: DokployService; target: Target; notes: DokployNote[]; onCopy: () => void }) {
  const t = useT().migrations
  const qc = useQueryClient()
  const refresh = () => {
    qc.invalidateQueries({ queryKey: ['dokploy', target.projectId] })
    qc.invalidateQueries({ queryKey: projectsQuery.queryKey })
  }
  const run = useMutation({
    mutationFn: () => withToast(async () => {
      const result = await importDokploy(target.projectId, target.from, s.source)
      if (result.apps.length === 0) throw new Error(result.notes.find((n) => n.kind === 'skipped')?.text ?? t.notImported)
      return result
    }, { loading: t.importing(s.name), success: t.importDone(s.name), error: t.importFailed }),
    onSettled: refresh,
  })
  const domains = useMutation({
    mutationFn: () => withToast(async () => {
      const result = await importDokploy(target.projectId, target.from, s.source, true)
      const done = [...(result.apps[0]?.routes ?? []), ...(result.apps[0]?.redirects ?? [])].filter((r) => r.status !== 'skipped').length
      const problems = result.notes.filter((n) => n.kind === 'skipped' && s.domains.some((host) => n.text.startsWith(host)))
      if (problems.length > 0) throw new Error(problems.map((n) => n.text).join(' · '))
      return done
    }, { loading: t.domainsAdding, success: t.domainsDone, error: t.domainsFailed }),
    onSettled: refresh,
  })
  const imported = s.status === 'exists'
  const copies = s.copy?.copies ?? []
  const importLabel = s.kind === 'application' ? t.importApp : t.importAsApp
  return (
    <li className="flex flex-col gap-3 px-4 py-3 md:flex-row md:items-start md:justify-between md:gap-6">
      <div className="min-w-0 flex-1">
        <div className="flex flex-wrap items-center gap-2">
          <span className="text-sm [overflow-wrap:anywhere]" dir="ltr">
            {imported && s.id ? <Link to="/projects/$projectId/apps/$appId" params={{ projectId: target.projectId, appId: s.id }} className="text-accent hover:underline">{s.name}</Link> : s.name}
          </span>
          <Badge tone="muted">{s.kind === 'application' ? t.application : kindNames[s.kind]}</Badge>
          {imported && <Badge>{t.imported}</Badge>}
          {!imported && copies.length === 0 && <span className="text-xs text-muted">{t.fresh}</span>}
        </div>
        <p className="mt-1 text-xs text-muted [overflow-wrap:anywhere]">
          {s.project_name} · <span dir="ltr">{s.git_repository ? `${s.git_repository}${s.git_branch ? ` (${s.git_branch})` : ''}` : s.image}</span>
        </p>
        {s.domains.length > 0 && <p className="mt-1 text-xs text-muted [overflow-wrap:anywhere]"><bdi>{s.domains.join(', ')}</bdi></p>}
        {copies.length > 0 && (
          <ul className="mt-1.5 space-y-1.5">
            {copies.map((c) => (
              <li key={c.id} className="flex flex-wrap items-center gap-2 text-xs">
                <Badge tone={c.status === 'succeeded' ? 'accent' : c.status === 'failed' ? 'danger' : 'warn'}>{c.status === 'succeeded' ? t.copied : c.status === 'failed' ? t.copyFailed : t.copyRunning}</Badge>
                <Link to="/databases/$databaseId" params={{ databaseId: c.id }} className="text-accent hover:underline">{c.name}</Link>
              </li>
            ))}
          </ul>
        )}
        {notes.length > 0 && <Notes notes={notes} />}
      </div>
      <div className="flex shrink-0 flex-wrap gap-2">
        {s.copy && <Button variant={copies.length > 0 ? 'ghost' : 'primary'} onClick={onCopy}>{copies.length > 0 ? t.copyAgain : t.copy}</Button>}
        {!imported && <ConfirmDialog tone="primary" label={importLabel} title={t.importConfirm(s.name)} message={s.volumes.length > 0 ? t.importMessage : t.importMessagePlain}
          confirm={importLabel} pending={run.isPending} onConfirm={() => run.mutate()} />}
        {imported && s.domains.length > 0 && <ConfirmDialog tone="primary" label={t.domains} title={t.domainsConfirm(s.name)} message={t.domainsMessage(s.domains.join(', '))}
          confirm={t.domains} pending={domains.isPending} onConfirm={() => domains.mutate()} />}
      </div>
    </li>
  )
}

function CopyForm({ s, copy, target, onDone }: { s: DokployService; copy: NonNullable<DokployService['copy']>; target: Target; onDone: () => void }) {
  const all = useT()
  const t = all.migrations
  const td = all.databases
  const qc = useQueryClient()
  // The oldest version that fits is the source's own whenever the panel supports it.
  const [version, setVersion] = useState(copy.version ? (copy.versions.at(-1) ?? '') : '')
  const [name, setName] = useState(copy.name)
  const [database, setDatabase] = useState(copy.database_name)
  const [user, setUser] = useState(copy.username)
  const [cpu, setCPU] = useState('1')
  const [memory, setMemory] = useState('512')
  const create = useMutation({
    mutationFn: () => submitDatabaseOperation(() => copyDokployDatabase(target.projectId, target.from, {
      source: s.source, name, version, database_name: database, username: user, cpu_limit: Number(cpu), memory_mb: Number(memory),
    }), t.copying(name)),
    onSuccess: (d) => {
      for (const note of d.notes) toast.info(note)
      qc.invalidateQueries({ queryKey: databasesQuery.queryKey })
      qc.invalidateQueries({ queryKey: ['dokploy', target.projectId] })
      onDone()
    },
  })
  return (
    <form className="space-y-5 p-5" onSubmit={(e) => { e.preventDefault(); create.mutate() }}>
      <p className="text-sm leading-relaxed text-muted">{t.copyIntro}</p>
      <p className="border border-warn px-3 py-2 text-xs leading-relaxed text-warn">{t.copySnapshot}</p>
      <Field name="copy-source" label={t.source} readOnly dir="ltr" value={`${s.service} · ${s.image ?? ''}`} />
      <Field name="copy-name" label={all.common.name} hint={td.nameHint} required autoFocus maxLength={48} pattern="[a-z][a-z0-9\-]*" value={name} onChange={(e) => setName(e.target.value)} />
      <DatabaseSelect label={td.version} value={version} onChange={setVersion}>
        {!copy.version && <option value="">{t.sourceVersion}</option>}
        {copy.versions.map((v) => <option key={v} value={v}>{v === copy.version ? `${v} (${t.sourceVersion})` : v}</option>)}
      </DatabaseSelect>
      <div className="grid grid-cols-2 gap-4">
        <Field name="copy-database" label={td.database} required maxLength={48} pattern="[a-z][a-z0-9_]*" value={database} onChange={(e) => setDatabase(e.target.value)} />
        <Field name="copy-user" label={td.username} required maxLength={48} pattern="[a-z][a-z0-9_]*" value={user} onChange={(e) => setUser(e.target.value)} />
        <Field name="copy-cpu" label={td.cpu} type="number" min={0} max={1024} step="0.1" required value={cpu} onChange={(e) => setCPU(e.target.value)} />
        <Field name="copy-memory" label={td.memory} type="number" min={0} max={1048576} required value={memory} onChange={(e) => setMemory(e.target.value)} />
      </div>
      <p className="text-xs text-muted">{td.limitHint}</p>
      <p className="text-xs leading-relaxed text-muted [overflow-wrap:anywhere]">{t.copyConnection(name)}</p>
      {create.error && <ErrorNote>{create.error.message}</ErrorNote>}
      <SheetActions>
        <Button type="submit" disabled={create.isPending}>{create.isPending ? all.common.working : t.copyStart}</Button>
        <Button type="button" variant="ghost" onClick={onDone}>{all.common.cancel}</Button>
      </SheetActions>
    </form>
  )
}

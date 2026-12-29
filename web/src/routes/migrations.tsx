import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useMemo, useState } from 'react'
import { toast } from '@yusufceng1z/ding-react'
import { BulkBar, BulkButton, BulkNames, SelectAll } from '../components/bulk-bar'
import { ConfirmDialog, ConfirmModal } from '../components/confirm-dialog'
import { DatabaseCopies, DatabaseCopyForm } from '../components/database-copy'
import { ListToolbar, Pager, SearchBox, ToolbarSelect, fold, usePages } from '../components/list-controls'
import { Sheet } from '../components/sheet'
import { Badge, Button, CheckOption, Empty, ErrorNote, Field, PageHeader, Panel, QueryState, cx } from '../components/ui'
import { meQuery, projectsQuery } from '../lib/api'
import { useT } from '../lib/i18n'
import { copyDokployDatabase, importDokploy, keepDokploy, keptDokploy, listDokploy, type DokployNote, type DokployService, type DokployTarget } from '../lib/migrations'
import { withToast } from '../lib/toasts'
import { DatabaseSelect } from './databases'

const kindNames = { compose: 'Compose', postgres: 'PostgreSQL', mysql: 'MySQL', mariadb: 'MariaDB', mongo: 'MongoDB', redis: 'Redis' } as const
const tones = { linked: 'accent', check: 'warn', skipped: 'muted' } as const

/** The connection outlives the page, in memory: coming back does not ask for the API key again. */
export function MigrationsPage() {
  const t = useT().migrations
  const userId = useQuery(meQuery).data?.id ?? ''
  const [target, setTarget] = useState(() => keptDokploy(userId))
  const [editing, setEditing] = useState(!target)
  return (
    <div className="space-y-6">
      <PageHeader title={t.pageTitle} subtitle={t.subtitle}
        actions={target && !editing && <Button variant="ghost" onClick={() => setEditing(true)}>{t.change}</Button>} />
      {(editing || !target) && <Connect initial={target} onConnect={(v) => { keepDokploy(userId, v); setTarget(v); setEditing(false) }} />}
      {target && !editing && <Services target={target} />}
    </div>
  )
}

function Connect({ initial, onConnect }: { initial: DokployTarget | null; onConnect: (v: DokployTarget) => void }) {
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

/** Nothing is left to do for it: it is imported, or its data is in a managed database. */
const isDone = (s: DokployService) => s.status === 'exists' || s.copy?.copies.some((c) => c.status === 'succeeded') === true
/** Bulk import leaves out a database that was copied, or is being copied: it would run twice. */
const isPickable = (s: DokployService) => s.status !== 'exists' && !s.copy?.copies.some((c) => c.status !== 'failed')

/** The project a service goes into. */
function ProjectSelect({ value, onChange }: { value: string; onChange: (id: string) => void }) {
  const projects = useQuery(projectsQuery)
  return <DatabaseSelect label={useT().migrations.project} value={value} onChange={onChange}>{projects.data?.map((p) => <option key={p.id} value={p.id}>{p.name}</option>)}</DatabaseSelect>
}

function Services({ target }: { target: DokployTarget }) {
  const all = useT()
  const t = all.migrations
  const qc = useQueryClient()
  // Chosen with each service; the last choice is offered for the next one.
  const [projectId, setProjectId] = useState(target.projectId)
  const [q, setQ] = useState('')
  const [kind, setKind] = useState('all')
  const [onlyNew, setOnlyNew] = useState(true)
  const [picked, setPicked] = useState<ReadonlySet<string>>(new Set())
  const [asking, setAsking] = useState(false)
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
  const matching = useMemo(() => {
    const needle = fold(q.trim())
    return services.filter((s) => (kind === 'all' || s.kind === kind) && (!needle || fold([s.name, s.service, s.project_name, ...s.domains].join(' ')).includes(needle)))
  }, [services, q, kind])
  const rows = useMemo(() => (onlyNew ? matching.filter((s) => !isDone(s)) : matching), [matching, onlyNew])
  const pages = usePages(rows, [q, kind, onlyNew])
  // The selection outlives a search, so services can be found and checked one after another.
  const chosen = services.filter((s) => picked.has(s.source) && isPickable(s))
  const pickable = rows.filter(isPickable)
  const pick = (sources: string[], on: boolean) => {
    // A dialog that closed because nothing was left in it must not come back with this.
    setAsking(false)
    setPicked((old) => {
      const next = new Set(old)
      for (const source of sources) if (on) next.add(source); else next.delete(source)
      return next
    })
  }
  // One request for them all, so the server gives services of the same name different ones.
  const run = useMutation({
    mutationFn: async () => {
      // The list may have been read again while the dialog was open.
      if (chosen.length === 0) return
      const id = toast.loading(t.bulkImporting(chosen.length))
      try {
        const result = await importDokploy(projectId, target.from, chosen.map((s) => s.source))
        const apps = new Map(result.apps.map((a) => [a.source, a]))
        // Someone may have imported it elsewhere since the list was read; it stays there.
        const elsewhere = (s: DokployService) => { const a = apps.get(s.source); return a !== undefined && a.project_id !== projectId }
        const failed = chosen.filter((s) => !apps.has(s.source) || elsewhere(s))
        // Those that failed stay selected.
        setPicked(new Set(failed.map((s) => s.source)))
        if (failed.length === 0) return void toast.success(t.bulkDone(chosen.length), { id })
        toast.error(t.bulkFailed(failed.length, chosen.length), { id, description: failed.map((s) => `${s.name}: ${elsewhere(s) ? t.elsewhere : result.notes.find((n) => n.app === s.name && n.kind === 'skipped')?.text ?? t.notImported}`).join('\n') })
      } catch (e) {
        toast.error(t.importFailed, { id, description: e instanceof Error ? e.message : String(e) })
      }
    },
    onSettled: () => {
      qc.invalidateQueries({ queryKey: ['dokploy'] })
      qc.invalidateQueries({ queryKey: projectsQuery.queryKey })
    },
  })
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
          <label className="flex h-8 cursor-pointer items-center gap-2 px-1 text-xs text-muted">
            <input type="checkbox" className="accent-[var(--color-accent)]" checked={onlyNew} onChange={(e) => setOnlyNew(e.target.checked)} />
            {t.onlyNew}
          </label>
        </ListToolbar>
        {pickable.length > 0 && (
          <div className="border-b border-line px-4 py-2.5">
            <SelectAll checked={pickable.every((s) => picked.has(s.source))} some={pickable.some((s) => picked.has(s.source))} disabled={run.isPending}
              label={chosen.length > 0 ? all.project.selected(chosen.length) : `${all.project.selectAll} (${pickable.length})`} onChange={(on) => pick(pickable.map((s) => s.source), on)} />
          </div>
        )}
        {rows.length === 0 ? (matching.length > 0
          ? <Empty title={t.allDone}><button type="button" className="text-accent hover:underline" onClick={() => setOnlyNew(false)}>{t.showImported(matching.length)}</button></Empty>
          : <Empty title={t.noMatch} />) : (
          <ul className="divide-y divide-line">
            {pages.shown.map((s) => <ServiceRow key={s.source} s={s} target={target} projectId={projectId} onProject={setProjectId}
              picked={picked.has(s.source)} onPick={(on) => pick([s.source], on)} busy={run.isPending} notes={list.data.notes.filter((n) => n.app === s.name)} onCopy={() => setCopying(s)} />)}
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
    <BulkBar label={t.bulkActions} count={chosen.length} busy={run.isPending} onClear={() => setPicked(new Set())}>
      <BulkButton disabled={run.isPending || list.isFetching} onClick={() => setAsking(true)}>{t.importApp}</BulkButton>
    </BulkBar>
    <ConfirmModal open={asking && chosen.length > 0} onOpenChange={setAsking} tone="primary" title={t.bulkConfirm(chosen.length)} confirm={t.importApp} onConfirm={() => run.mutate()}
      message={<>
        {chosen.some((s) => s.volumes.length > 0) ? t.bulkMessage : t.bulkMessagePlain}
        <BulkNames names={chosen.map((s) => s.name)} />
        <span className="mt-4 block"><ProjectSelect value={projectId} onChange={setProjectId} /></span>
      </>} />
    <Sheet open={!!copying} onOpenChange={(open) => { if (!open) setCopying(null) }} title={copying ? t.copyTitle(copying.name) : ''}>
      {copying?.copy && <DatabaseCopyForm offer={copying.copy} source={`${copying.service} · ${copying.image ?? ''}`} intro={t.copyIntro} snapshot={t.copySnapshot} next={t.copyConnection}
        project={<ProjectSelect value={projectId} onChange={setProjectId} />}
        submit={(input) => copyDokployDatabase(projectId, target.from, { source: copying.source, ...input })}
        onCopied={() => qc.invalidateQueries({ queryKey: ['dokploy'] })} onDone={() => setCopying(null)} />}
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

function ServiceRow({ s, target, projectId, onProject, picked, onPick, busy, notes, onCopy }: {
  s: DokployService; target: DokployTarget; projectId: string; onProject: (id: string) => void
  picked: boolean; onPick: (on: boolean) => void
  /** A bulk import is running. */
  busy: boolean
  notes: DokployNote[]; onCopy: () => void
}) {
  const all = useT()
  const t = all.migrations
  const qc = useQueryClient()
  const refresh = () => {
    qc.invalidateQueries({ queryKey: ['dokploy'] })
    qc.invalidateQueries({ queryKey: projectsQuery.queryKey })
  }
  const run = useMutation({
    mutationFn: () => withToast(async () => {
      const result = await importDokploy(projectId, target.from, [s.source])
      if (result.apps.length === 0) throw new Error(result.notes.find((n) => n.kind === 'skipped')?.text ?? t.notImported)
      return result
    }, { loading: t.importing(s.name), success: t.importDone(s.name), error: t.importFailed }),
    onSettled: refresh,
  })
  const domains = useMutation({
    mutationFn: () => withToast(async () => {
      const result = await importDokploy(s.project_id ?? target.projectId, target.from, [s.source], true)
      const done = [...(result.apps[0]?.routes ?? []), ...(result.apps[0]?.redirects ?? [])].filter((r) => r.status !== 'skipped').length
      const problems = result.notes.filter((n) => n.kind === 'skipped' && s.domains.some((host) => n.text.startsWith(host)))
      if (problems.length > 0) throw new Error(problems.map((n) => n.text).join(' · '))
      return done
    }, { loading: t.domainsAdding, success: t.domainsDone, error: t.domainsFailed }),
    onSettled: refresh,
  })
  const imported = s.status === 'exists'
  const copies = s.copy?.copies ?? []
  const importLabel = s.kind === 'application' || s.kind === 'compose' ? t.importApp : t.importAsApp
  return (
    <li className={cx('flex gap-3 px-4 py-3', picked && isPickable(s) && 'bg-raised')}>
      <input type="checkbox" className={cx('mt-1 shrink-0 self-start accent-[var(--color-accent)]', !isPickable(s) && 'invisible')} checked={picked && isPickable(s)}
        disabled={busy || !isPickable(s)} onChange={(e) => onPick(e.target.checked)} aria-label={all.project.selectApp(s.name)} />
      <div className="flex min-w-0 flex-1 flex-col gap-3 md:flex-row md:items-start md:justify-between md:gap-6">
        <div className="min-w-0 flex-1">
          <div className="flex flex-wrap items-center gap-2">
            <span className="text-sm [overflow-wrap:anywhere]" dir="ltr">
              {imported && s.id ? <Link to="/projects/$projectId/apps/$appId" params={{ projectId: s.project_id ?? target.projectId, appId: s.id }} className="text-accent hover:underline">{s.name}</Link> : s.name}
            </span>
            <Badge tone="muted">{s.kind === 'application' ? t.application : kindNames[s.kind]}</Badge>
            {imported && <Badge>{t.imported}</Badge>}
            {!imported && copies.length === 0 && <span className="text-xs text-muted">{t.fresh}</span>}
          </div>
          <p className="mt-1 text-xs text-muted [overflow-wrap:anywhere]">
            {s.project_name} · <span dir="ltr">{s.git_repository ? `${s.git_repository}${s.git_branch ? ` (${s.git_branch})` : ''}` : s.image}</span>
          </p>
          {s.domains.length > 0 && <p className="mt-1 text-xs text-muted [overflow-wrap:anywhere]"><bdi>{s.domains.join(', ')}</bdi></p>}
          <DatabaseCopies copies={copies} />
          {notes.length > 0 && <Notes notes={notes} />}
        </div>
        <div className="flex shrink-0 flex-wrap gap-2">
          {s.copy && <Button variant={copies.length > 0 ? 'ghost' : 'primary'} onClick={onCopy}>{copies.length > 0 ? t.copyAgain : t.copy}</Button>}
          {!imported && <ConfirmDialog tone="primary" label={importLabel} title={t.importConfirm(s.name)}
            message={<>{s.volumes.length > 0 ? t.importMessage : t.importMessagePlain}<span className="mt-4 block"><ProjectSelect value={projectId} onChange={onProject} /></span></>}
            confirm={importLabel} disabled={busy} pending={run.isPending} onConfirm={() => run.mutate()} />}
          {imported && s.domains.length > 0 && <ConfirmDialog tone="primary" label={t.domains} title={t.domainsConfirm(s.name)} message={t.domainsMessage(s.domains.join(', '))}
            confirm={t.domains} pending={domains.isPending} onConfirm={() => domains.mutate()} />}
        </div>
      </div>
    </li>
  )
}

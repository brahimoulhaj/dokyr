import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useState, type ReactNode } from 'react'
import { toast } from '@yusufceng1z/ding-react'
import { appSource } from '../lib/format'
import { api, type App } from '../lib/api'
import { submitDatabaseOperation } from '../lib/database-operations'
import { databasesQuery, userMaxLength, versionLabel, type DatabaseCopied, type DatabaseCopyInput, type DatabaseCopyOffer } from '../lib/databases'
import { useT } from '../lib/i18n'
import { DatabaseSelect } from '../routes/databases'
import { Sheet, SheetActions } from './sheet'
import { Badge, Button, ErrorNote, Field, QueryState } from './ui'
import { useCan } from '../lib/roles'

/** The copies already made of a database, and how each one ended. */
export function DatabaseCopies({ copies }: { copies: DatabaseCopyOffer['copies'] }) {
  const t = useT().migrations
  if (copies.length === 0) return null
  return (
    <ul className="mt-1.5 space-y-1.5">
      {copies.map((c) => (
        <li key={c.id} className="flex flex-wrap items-center gap-2 text-xs">
          <Badge tone={c.status === 'succeeded' ? 'accent' : c.status === 'failed' ? 'danger' : 'warn'}>{c.status === 'succeeded' ? t.copied : c.status === 'failed' ? t.copyFailed : t.copyRunning}</Badge>
          <Link to="/databases/$databaseId" params={{ databaseId: c.id }} className="text-accent hover:underline">{c.name}</Link>
        </li>
      ))}
    </ul>
  )
}

/** Creates a managed instance filled from a database that runs outside the managed ones. */
export function DatabaseCopyForm({ offer, source, intro, snapshot, next, project, submit, onCopied, onDone }: {
  offer: DatabaseCopyOffer
  source: string
  intro: string
  snapshot: string
  /** What to do with the copy, once it is named. */
  next: (name: string) => string
  /** Picks the project it goes into, when that is open. */
  project?: ReactNode
  submit: (input: DatabaseCopyInput) => Promise<DatabaseCopied>
  onCopied: () => void
  onDone: () => void
}) {
  const all = useT()
  const t = all.migrations
  const td = all.databases
  const qc = useQueryClient()
  const [version, setVersion] = useState(offer.suggested)
  const [name, setName] = useState(offer.name)
  const [database, setDatabase] = useState(offer.database_name)
  const [user, setUser] = useState(offer.username)
  const [cpu, setCPU] = useState('1')
  const [memory, setMemory] = useState('512')
  const create = useMutation({
    mutationFn: () => submitDatabaseOperation(() => submit({ name, version, database_name: database, username: user, cpu_limit: Number(cpu), memory_mb: Number(memory) }), t.copying(name)),
    onSuccess: (d) => {
      for (const note of d.notes) toast.info(note)
      qc.invalidateQueries({ queryKey: databasesQuery.queryKey })
      onCopied()
      onDone()
    },
  })
  return (
    <form className="space-y-5 p-5" onSubmit={(e) => { e.preventDefault(); create.mutate() }}>
      <p className="text-sm leading-relaxed text-muted">{intro}</p>
      <p className="border border-warn px-3 py-2 text-xs leading-relaxed text-warn">{snapshot}</p>
      <Field name="copy-source" label={t.source} readOnly dir="ltr" value={source} />
      {project}
      <Field name="copy-name" label={all.common.name} hint={td.nameHint} required autoFocus maxLength={48} pattern="[a-z][a-z0-9\-]*" value={name} onChange={(e) => setName(e.target.value)} />
      <DatabaseSelect label={td.version} value={version} onChange={setVersion} required={false}>
        {!offer.suggested && <option value="">{t.sourceVersion}</option>}
        {offer.versions.map((v) => <option key={v} value={v}>{v === offer.suggested && v.split('-')[0] === offer.version ? `${versionLabel(v)} (${t.sourceVersion})` : versionLabel(v)}</option>)}
      </DatabaseSelect>
      <div className="grid grid-cols-2 gap-4">
        {offer.engine !== 'redis' && <>
          <Field name="copy-database" label={td.database} required maxLength={48} pattern="[a-z][a-z0-9_]*" value={database} onChange={(e) => setDatabase(e.target.value)} />
          <Field name="copy-user" label={td.username} required maxLength={userMaxLength(offer.engine)} pattern="[a-z][a-z0-9_]*" value={user} onChange={(e) => setUser(e.target.value)} />
        </>}
        <Field name="copy-cpu" label={td.cpu} type="number" min={0} max={1024} step="0.1" required value={cpu} onChange={(e) => setCPU(e.target.value)} />
        <Field name="copy-memory" label={td.memory} type="number" min={0} max={1048576} required value={memory} onChange={(e) => setMemory(e.target.value)} />
      </div>
      <p className="text-xs text-muted">{td.limitHint}</p>
      {offer.engine === 'redis' && <p className="text-xs leading-relaxed text-muted">{td.redisHint}</p>}
      <p className="text-xs leading-relaxed text-muted [overflow-wrap:anywhere]">{next(name)}</p>
      {create.error && <ErrorNote>{create.error.message}</ErrorNote>}
      <SheetActions>
        <Button type="submit" disabled={create.isPending}>{create.isPending ? all.common.working : t.copyStart}</Button>
        <Button type="button" variant="ghost" onClick={onDone}>{all.common.cancel}</Button>
      </SheetActions>
    </form>
  )
}

/** On an app that runs a database the panel can manage: copies it into Databases. */
export function MoveToDatabases({ app, className }: { app: App; className?: string }) {
  const t = useT().databases
  const [open, setOpen] = useState(false)
  const can = useCan()
  if (!app.database || !can.write) return null
  return <>
    <Button type="button" variant="ghost" className={className} onClick={() => setOpen(true)} aria-label={`${t.moveApp}: ${app.name}`}>{t.moveApp}</Button>
    <Sheet open={open} onOpenChange={setOpen} title={t.moveAppTitle(app.name)}>
      {open && <MoveForm app={app} onDone={() => setOpen(false)} />}
    </Sheet>
  </>
}

function MoveForm({ app, onDone }: { app: App; onDone: () => void }) {
  const all = useT()
  const t = all.databases
  const qc = useQueryClient()
  const path = `/apps/${app.id}/managed-copy`
  const key = ['managed-copy', app.id] as const
  const offer = useQuery({ queryKey: key, queryFn: () => api<DatabaseCopyOffer>(path), gcTime: 0 })
  if (!offer.data) {
    return <div className="space-y-5 p-5">
      <QueryState loading={offer.isPending} error={offer.error} what={app.name} />
      {offer.error && <Button variant="ghost" onClick={() => offer.refetch()}>{all.migrations.refresh}</Button>}
    </div>
  }
  return <>
    {offer.data.copies.length > 0 && <div className="border-b border-line px-5 py-3"><DatabaseCopies copies={offer.data.copies} /></div>}
    <DatabaseCopyForm offer={offer.data} source={`${app.name} · ${appSource(app)}`} intro={t.moveAppIntro} snapshot={t.moveAppSnapshot} next={t.moveAppNext}
      submit={(input) => api<DatabaseCopied>(path, { method: 'POST', body: input })} onCopied={() => qc.invalidateQueries({ queryKey: key })} onDone={onDone} />
  </>
}

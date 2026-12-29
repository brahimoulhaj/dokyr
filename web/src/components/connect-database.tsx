import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link, useNavigate } from '@tanstack/react-router'
import { useId, useState, type FormEvent, type ReactNode } from 'react'
import { api, appQuery, projectsQuery, templatesQuery, type App, type Template } from '../lib/api'
import { submitDatabaseOperation } from '../lib/database-operations'
import { appDatabasesQuery, databaseCatalogQuery, databaseOperationsQuery, engineLabel, versionLabel, type AppDatabase, type DatabaseInstance, type DatabaseOperation } from '../lib/databases'
import { useT } from '../lib/i18n'
import { connectNext, createOnlyValue, deployNew, wantsDeploy } from '../lib/new-app'
import { useCan } from '../lib/roles'
import { withToast } from '../lib/toasts'
import { DatabaseSelect, DatabaseStatus, NewDatabase } from '../routes/databases'
import { ConfirmDialog, ConfirmModal } from './confirm-dialog'
import { projectNetwork, useNextNetwork } from './network'
import { Sheet, SheetActions } from './sheet'
import { Badge, Button, Empty, ErrorNote, Field, Panel, QueryState } from './ui'

/**
 * Shown on an app made from a template that needs a database, while the variables the
 * database fills are still empty: says so, and opens the sheet that connects one. An app
 * whose variables were written by hand has nothing empty, so nothing shows.
 */
export function DatabasePrompt({ app }: { app: App }) {
  const t = useT()
  const templates = useQuery({ ...templatesQuery, enabled: app.template !== '' })
  // Open at once when the app was just made to use an existing database.
  const [open, setOpen] = useState(() => connectNext.has(app.id))
  const template = templates.data?.find((x) => x.id === app.template)
  if (!template?.database) return null
  const empty = (template.database_variables ?? []).some((k) => app.environment[k] === '')
  if (!empty && !open) return null

  return (
    <>
      {empty && (
        <div role="status" className="flex flex-wrap items-center justify-between gap-3 border border-warn/60 bg-surface px-4 py-3">
          <p className="text-sm">{t.connectDb.needs(template.name, engineLabel(template.database.engine))}</p>
          <Button onClick={() => setOpen(true)}>{t.connectDb.connect}</Button>
        </div>
      )}
      <ConnectSheet app={app} template={template} open={open} onOpenChange={(o) => { setOpen(o); if (!o) connectNext.delete(app.id) }} />
    </>
  )
}

const dbName = /\$\{db\.([a-z][a-z0-9-]*)[.}]/g

/** Settings → Environment: the databases the app's variables name, and the way to add one.
 *  unsaved: the variables are being edited, which connecting would undo. */
export function AppDatabases({ app, unsaved }: { app: App; unsaved: boolean }) {
  const t = useT()
  const [open, setOpen] = useState(false)
  const all = useQuery(appDatabasesQuery(app.id))
  const used = new Map<string, string[]>()
  for (const [key, value] of Object.entries(app.environment)) {
    for (const name of new Set([...value.matchAll(dbName)].map((m) => m[1]))) used.set(name, [...(used.get(name) ?? []), key])
  }
  return (
    <Panel title={t.databases.title} actions={<Button className="h-8! px-3! text-xs!" disabled={unsaved} onClick={() => setOpen(true)}>{t.connectDb.connect}</Button>}>
      {unsaved && <p className="border-b border-line px-4 py-2 text-xs text-warn">{t.connectDb.saveFirst}</p>}
      {used.size === 0 ? <p className="p-4 text-xs text-muted">{t.connectDb.noneConnected}</p> : (
        <ul className="divide-y divide-line">
          {[...used].map(([name, keys]) => {
            const d = all.data?.find((x) => x.name === name && !x.problem)
            return (
              <li key={name} className="space-y-1 px-4 py-3 text-sm">
                <div className="flex flex-wrap items-center gap-2">
                  {d ? <Link to="/databases/$databaseId" params={{ databaseId: d.id }} className="hover:text-accent">{name}</Link> : <span>{name}</span>}
                  {d && <span className="text-xs text-muted">{engineLabel(d.engine)} {versionLabel(d.version)}</span>}
                  {d && d.status !== 'running' && <DatabaseStatus value={d.status} />}
                </div>
                <p dir="ltr" className="font-mono text-xs text-muted [overflow-wrap:anywhere] rtl:text-end">{keys.join(', ')}</p>
                {all.data && !d && <p className="text-xs text-warn">{t.connectDb.lost(name)}</p>}
              </li>
            )
          })}
        </ul>
      )}
      <ConnectSheet app={app} open={open} onOpenChange={setOpen} />
    </Panel>
  )
}

/** Connects a database to an app: picks one, or makes one. With a template, it fills the
 *  variables of the template; otherwise those named in the form. */
function ConnectSheet({ app, template, open, onOpenChange }: { app: App; template?: Template; open: boolean; onOpenChange: (open: boolean) => void }) {
  const t = useT()
  const [creating, setCreating] = useState(false)
  // The instance made from this sheet, picked when the sheet returns to the list.
  const [made, setMade] = useState('')
  const network = useNextNetwork(app)
  const engine = template?.database?.engine
  const label = engine && engineLabel(engine)
  const close = () => { onOpenChange(false); setCreating(false) }
  return (
    <Sheet open={open} onOpenChange={(o) => (o ? onOpenChange(true) : close())} title={creating ? (label ? t.connectDb.newTitle(label) : t.databases.add) : label ? t.connectDb.title(label) : t.connectDb.connect}>
      {open && (creating ? (
        <NewDatabase projectId={app.project_id} engine={engine} defaults={{ vpc: network, name: `${app.name}-db`, database: template?.database?.name }}
          onDone={() => setCreating(false)} onCreated={(d) => { setMade(d.id); setCreating(false) }} />
      ) : (
        <ConnectForm app={app} template={template} preferred={made} onNew={network === undefined ? undefined : () => setCreating(true)} onDone={close} />
      ))}
    </Sheet>
  )
}

const urlName = (engine?: string) => (engine === 'redis' ? 'REDIS_URL' : 'DATABASE_URL')
const prefixName = (engine?: string) => (engine === 'redis' ? 'REDIS_' : 'DB_')
const fieldsOf = (engine?: string) => (engine === 'redis' ? ['HOST', 'PORT', 'USERNAME', 'PASSWORD'] : ['HOST', 'PORT', 'DATABASE', 'USERNAME', 'PASSWORD'])

function ConnectForm({ app, template, preferred, onNew, onDone }: { app: App; template?: Template; preferred: string; onNew?: () => void; onDone: () => void }) {
  const t = useT()
  const tc = t.connectDb
  const queryClient = useQueryClient()
  const navigate = useNavigate()
  const projects = useQuery(projectsQuery)
  const all = useQuery(appDatabasesQuery(app.id))
  const engine = template?.database?.engine
  const rank = (d: AppDatabase) => (d.problem ? 2 : 0) + (d.project_id === app.project_id ? 0 : 1)
  const list = (all.data ?? []).filter((d) => !engine || d.engine === engine).sort((a, b) => rank(a) - rank(b) || a.name.localeCompare(b.name))
  const [picked, setPicked] = useState({ instance: '', database: '', user: '' })
  const instance = list.find((d) => d.id === (picked.instance || preferred)) ?? list.find((d) => !d.problem)
  const usable = instance && !instance.problem ? instance : undefined

  const catalog = useQuery({ ...databaseCatalogQuery(usable?.id ?? ''), enabled: !!usable && usable.engine !== 'redis' })
  // Unless chosen otherwise: the instance's own database, and a user who has access to it.
  const databases = catalog.data?.databases ?? []
  const users = catalog.data?.users.filter((u) => !u.external) ?? []
  const database = databases.find((d) => d.id === picked.database) ?? databases.find((d) => d.name === instance?.database_name) ?? databases[0]
  const allowed = (user?: string) => !!catalog.data?.grants.some((g) => g.user_id === user && g.database_id === database?.id)
  const user = users.find((u) => u.id === picked.user) ?? users.find((u) => u.initial && allowed(u.id)) ?? users.find((u) => allowed(u.id)) ?? users[0]
  const closed = !!catalog.data && !allowed(user?.id)

  // The variables that receive the connection, unless the template has its own.
  const [separate, setSeparate] = useState(false)
  const [typed, setTyped] = useState<{ url?: string; prefix?: string }>({})
  const url = typed.url ?? urlName(usable?.engine)
  const prefix = typed.prefix ?? prefixName(usable?.engine)
  const variables: Record<string, string> = separate ? Object.fromEntries(fieldsOf(usable?.engine).map((f) => [prefix + f, f])) : { [url]: 'URL' }
  const names = Object.keys(variables)
  // A variable that already holds the reference about to be written is left as it is.
  const ref = `db.${usable?.name}${database && database.name !== usable?.database_name ? `.${database.name}` : ''}`
  const same = (k: string) => (!user || user.initial) && app.environment[k]?.trim() === `\${${ref}.${variables[k]}}`
  const taken = template ? [] : names.filter((k) => !same(k) && (!!app.environment[k]?.trim() || !!app.environment_meta?.[k]?.secret))
  const [replacing, setReplacing] = useState<{ deploy: boolean } | null>(null)
  const group = useId()

  const connect = useMutation({
    mutationFn: async ({ deploy, replace }: { deploy: boolean; replace: boolean }) => {
      const body = { instance_id: usable!.id, database_id: database?.id ?? '', user_id: user?.id ?? '', ...(template ? {} : { variables, replace }) }
      const next = await withToast(() => api<App>(`/apps/${app.id}/database`, { method: 'POST', body }), { loading: tc.connect, success: tc.connected(usable!.name), error: tc.failed })
      return { next, deployed: deploy && (await deployNew([app])) }
    },
    onSuccess: ({ next, deployed }) => {
      queryClient.setQueryData(appQuery(app.id).queryKey, (old: App | undefined) => (old ? { ...old, ...next } : next))
      queryClient.invalidateQueries({ queryKey: appQuery(app.id).queryKey })
      onDone()
      if (deployed) navigate({ to: '/projects/$projectId/apps/$appId', params: { projectId: app.project_id, appId: app.id }, search: { tab: 'deployments' } })
    },
  })
  const give = useMutation({
    mutationFn: () => submitDatabaseOperation(() => api<{ operation: DatabaseOperation }>(`/databases/${usable!.id}/grants`, { method: 'PUT', body: { user_id: user!.id, database_id: database!.id, access: 'full' } }), t.databases.operationRunning.grant_update(usable!.name)),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: databaseOperationsQuery.queryKey }),
  })

  function submit(e: FormEvent) {
    e.preventDefault()
    if (!usable) return
    const deploy = wantsDeploy(e)
    if (taken.length) setReplacing({ deploy })
    else connect.mutate({ deploy, replace: false })
  }

  const stopped = !!usable && !['running', 'provisioning'].includes(usable.status)
  const row = (d: AppDatabase) => (
    <li key={d.id}>
      <label className={`flex cursor-pointer items-start gap-3 px-3 py-2.5 ${instance?.id === d.id ? 'bg-raised' : ''}`}>
        <input type="radio" name={group} className="mt-1 accent-[var(--color-accent)]" checked={instance?.id === d.id} onChange={() => { setPicked({ instance: d.id, database: '', user: '' }); connect.reset(); give.reset() }} />
        <span className="min-w-0 flex-1">
          <span className="flex flex-wrap items-center gap-2 text-sm">{d.name}{d.shared && <Badge tone="muted">{t.databases.sharedBadge}</Badge>}{d.status !== 'running' && <DatabaseStatus value={d.status} />}</span>
          <span className="block text-xs text-muted">
            {engineLabel(d.engine)} {versionLabel(d.version)}{d.project_id !== app.project_id && <> · <bdi>{projects.data?.find((p) => p.id === d.project_id)?.name ?? d.project_id}</bdi></>}
          </span>
        </span>
      </label>
    </li>
  )
  const near = list.filter((d) => !d.problem)
  const far = list.filter((d) => d.problem)
  const ready = !!usable && !closed && (usable.engine === 'redis' || !!catalog.data)

  return (
    <form onSubmit={submit} className="space-y-5 p-5">
      <QueryState loading={all.isPending} error={all.error} what={t.databases.title} />
      {all.data && list.length === 0 && <Empty title={engine ? tc.none(engineLabel(engine)) : tc.noneAny} />}
      {near.length > 0 && <ul className="divide-y divide-line border border-line">{near.map(row)}</ul>}
      {onNew
        ? <Button type="button" variant={near.length ? 'ghost' : 'primary'} className="w-full" onClick={onNew}>{tc.newInstance}</Button>
        : <p className="text-xs text-warn">{tc.isolated(app.name)} <NetworkLink app={app} /></p>}
      {far.length > 0 && (
        <div className="space-y-2">
          <h3 className="text-xs text-muted">{tc.outOfReach(app.name)}</h3>
          <ul className="divide-y divide-line border border-line">{far.map(row)}</ul>
        </div>
      )}
      {instance?.problem && <OutOfReach key={instance.id} app={app} d={instance} />}

      {usable && (databases.length > 1 || users.length > 1) && (
        <div className="grid grid-cols-2 gap-4">
          <DatabaseSelect label={tc.database} value={database?.id ?? ''} onChange={(v) => setPicked({ instance: usable.id, database: v, user: '' })}>
            {databases.map((d) => <option key={d.id} value={d.id}>{d.name}</option>)}
          </DatabaseSelect>
          <DatabaseSelect label={tc.user} value={user?.id ?? ''} onChange={(v) => setPicked({ instance: usable.id, database: database?.id ?? '', user: v })}>
            {users.map((u) => <option key={u.id} value={u.id}>{u.name}</option>)}
          </DatabaseSelect>
        </div>
      )}
      {usable && catalog.error && <ErrorNote>{catalog.error.message}</ErrorNote>}
      {usable && closed && user && database && (
        <div className="space-y-3 border border-warn/60 p-3 text-xs">
          <p className="text-warn">{tc.noAccess(user.name, database.name)}</p>
          <ConfirmDialog tone="primary" label={t.databases.giveAccess} title={t.databases.giveAccessTitle(user.name, database.name)} message={user.initial ? t.databases.giveAccessMessage : tc.giveUserMessage}
            confirm={t.databases.giveAccess} pending={give.isPending || give.isSuccess} disabled={usable.status !== 'running'} onConfirm={() => give.mutate()} />
          {give.error && <ErrorNote>{give.error.message}</ErrorNote>}
        </div>
      )}
      {usable && !closed && user && !user.initial && <p className="text-xs text-muted">{tc.copied(user.name)}</p>}

      {usable && !template && (
        <fieldset className="space-y-3">
          <legend className="mb-2 text-xs text-muted">{tc.variables}</legend>
          <Choice name={`${group}-as`} checked={!separate} onChange={() => setSeparate(false)} label={tc.oneVariable}>
            <Field name="connect-url" label={tc.variableName} dir="ltr" required pattern="[A-Za-z_][A-Za-z0-9_.\-]*" autoComplete="off" spellCheck={false} value={url} onChange={(e) => setTyped({ ...typed, url: e.target.value })} />
          </Choice>
          <Choice name={`${group}-as`} checked={separate} onChange={() => setSeparate(true)} label={tc.separateVariables}>
            <div className="space-y-2">
              <Field name="connect-prefix" label={tc.prefix} dir="ltr" pattern="[A-Za-z_][A-Za-z0-9_.\-]*" autoComplete="off" spellCheck={false} value={prefix} onChange={(e) => setTyped({ ...typed, prefix: e.target.value })} />
              <p dir="ltr" className="font-mono text-xs text-muted [overflow-wrap:anywhere] rtl:text-end">{names.join(' ')}</p>
            </div>
          </Choice>
          {taken.length > 0 && <p className="text-xs text-warn">{tc.taken(taken.join(', '))}</p>}
        </fieldset>
      )}
      {stopped && <p className="text-xs text-warn">{tc.stopped(usable.name)} <Link to="/databases/$databaseId" params={{ databaseId: usable.id }} className="underline">{tc.openDatabase}</Link></p>}
      {connect.error && <ErrorNote>{connect.error.message}</ErrorNote>}
      <SheetActions>
        {usable && !stopped && <Button type="submit" disabled={connect.isPending || !ready}>{app.current_deployment_id ? tc.connectRedeploy : tc.connectDeploy}</Button>}
        {usable && <Button type="submit" value={createOnlyValue} variant={stopped ? 'primary' : 'ghost'} disabled={connect.isPending || !ready}>{tc.connectOnly}</Button>}
        <Button type="button" variant="ghost" onClick={onDone}>{t.common.cancel}</Button>
      </SheetActions>
      <ConfirmModal open={!!replacing} onOpenChange={(o) => { if (!o) setReplacing(null) }} title={tc.replaceTitle} message={tc.replaceMessage(taken.join(', '))} confirm={tc.replace}
        onConfirm={() => connect.mutate({ deploy: !!replacing?.deploy, replace: true })} />
    </form>
  )
}

function Choice({ name, checked, onChange, label, children }: { name: string; checked: boolean; onChange: () => void; label: string; children: ReactNode }) {
  return (
    <div>
      <label className="flex cursor-pointer items-center gap-3 text-sm">
        <input type="radio" name={name} className="accent-[var(--color-accent)]" checked={checked} onChange={onChange} />{label}
      </label>
      {checked && <div className="mt-2 ps-7">{children}</div>}
    </div>
  )
}

function NetworkLink({ app }: { app: App }) {
  const t = useT().connectDb
  return <Link to="/projects/$projectId/apps/$appId" params={{ projectId: app.project_id, appId: app.id }} search={{ tab: 'settings', section: 'advanced' }} hash="network" className="underline">{t.appNetwork}</Link>
}

/** Why the app cannot use a database, and what would let it. Each fix changes who reaches
 *  what, so each asks first. */
function OutOfReach({ app, d }: { app: App; d: AppDatabase }) {
  const t = useT()
  const tc = t.connectDb
  const can = useCan()
  const queryClient = useQueryClient()
  const refresh = () => Promise.all([
    queryClient.invalidateQueries({ queryKey: appQuery(app.id).queryKey }),
    queryClient.invalidateQueries({ queryKey: ['databases'] }),
    queryClient.invalidateQueries({ queryKey: ['vpcs'] }),
  ])
  const join = useMutation({ mutationFn: () => api<App>(`/apps/${app.id}/vpc`, { method: 'PUT', body: { vpc: d.join } }), onSuccess: refresh })
  const share = useMutation({
    mutationFn: () => withToast(() => api<DatabaseInstance>(`/databases/${d.id}/sharing`, { method: 'PUT', body: { shared: true } }), { loading: t.databases.sharedSaving, success: t.databases.sharedSaved, error: t.databases.sharedFailed }),
    onSettled: refresh,
  })
  const own = d.join === projectNetwork
  const label = own ? tc.joinProject(app.name) : tc.joinNamed(app.name, d.join ?? '')
  const error = join.error ?? share.error
  const busy = join.isPending || share.isPending
  return (
    <div className="space-y-3 border border-warn/60 p-3 text-xs">
      <p className="text-warn">{d.problem === 'name' ? tc.problemName(d.name) : d.problem === 'shared_network' ? tc.problemShared(app.name) : tc.problemNetwork(app.name, d.name)}</p>
      <div className="flex flex-wrap gap-2">
        {d.join && <ConfirmDialog tone="primary" label={label} title={`${label}?`} message={own ? tc.joinProjectMessage(app.name) : tc.joinNamedMessage(app.name, d.join)} confirm={tc.joinConfirm} pending={join.isPending} disabled={busy} onConfirm={() => join.mutate()} />}
        {d.can_share && can.admin && <ConfirmDialog tone="primary" label={t.databases.sharedOn} title={t.databases.sharedOnTitle} message={t.databases.sharedOnMessage} confirm={t.databases.sharedOn} pending={share.isPending} disabled={busy} onConfirm={() => share.mutate()} />}
      </div>
      {d.can_share && !can.admin && <p className="text-muted">{tc.askAdmin}</p>}
      {error && <ErrorNote>{error.message}</ErrorNote>}
      <p className="text-muted">
        {d.problem === 'shared_network' ? <NetworkLink app={app} /> : <Link to="/databases/$databaseId" params={{ databaseId: d.id }} search={{ tab: 'settings' }} className="underline">{tc.databaseSettings(d.name)}</Link>}
      </p>
    </div>
  )
}

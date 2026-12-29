import { useQuery } from '@tanstack/react-query'
import { useId, useState, type ReactNode } from 'react'
import { api, projectsQuery, type Project } from '../lib/api'
import { useT } from '../lib/i18n'
import { ErrorNote, Field } from './ui'

/** Asks the API for the private network of the project. The server refuses it where there is none. */
export const projectNetwork = '@project'

type Kind = 'project' | 'isolated' | 'named'

/** Whether new apps and databases can join a private network of the project: one from before
 *  those is still on the server's shared network. */
const ownNetwork = (p: Project | undefined) => !p || (p.private_network && !p.network_phase)

/**
 * The network a form's new app or database is put on, and the props of the NetworkChoice
 * that changes it. together says that the form makes several things that must reach each other.
 */
export function useNetwork(projectId: string, together = false) {
  const projects = useQuery(projectsQuery)
  const own = ownNetwork(projects.data?.find((p) => p.id === projectId))
  const [choice, setChoice] = useState<{ kind: Kind; name: string } | null>(null)
  const possible = (k: Kind) => (k === 'project' ? own : k === 'isolated' ? !together : true)
  const kind: Kind = choice && possible(choice.kind) ? choice.kind : own ? 'project' : together ? 'named' : 'isolated'
  const name = choice?.name ?? ''
  return {
    /** The vpc field of the request. */
    vpc: kind === 'project' ? projectNetwork : kind === 'isolated' ? '' : name,
    reset: () => setChoice(null),
    choice: { own, together, kind, name, onChange: (next: { kind?: Kind; name?: string }) => setChoice({ kind, name, ...next }) },
  }
}

/** Folded away while the project's own network is used: it is what nearly every app needs. */
export function NetworkChoice({ own, together, kind, name, onChange }: ReturnType<typeof useNetwork>['choice']) {
  const t = useT()
  const tn = t.project
  const group = useId()
  const [opened, setOpened] = useState(false)
  const option = (value: Kind, label: string, hint: string, children?: ReactNode) => (
    <div>
      <label className="flex cursor-pointer items-start gap-3">
        <input type="radio" name={group} className="mt-1 accent-[var(--color-accent)]" checked={kind === value} onChange={() => onChange({ kind: value })} />
        <span className="min-w-0">
          <span className="block text-sm">{label}</span>
          <span className="block text-xs text-muted">{hint}</span>
        </span>
      </label>
      {kind === value && children}
    </div>
  )
  return (
    // Never folded over a name still to be typed: the browser could not show what is missing.
    <details className="group border border-line" open={opened || kind === 'named'} onToggle={(e) => setOpened(e.currentTarget.open)}>
      <summary onClick={(e) => kind === 'named' && e.preventDefault()} className="flex cursor-pointer items-center justify-between gap-3 px-3 py-2.5 text-sm text-muted hover:text-fg">
        <span>{tn.network}</span>
        <span className="flex min-w-0 items-center gap-3">
          <span className="truncate text-xs">{kind === 'project' ? tn.ownNetwork : kind === 'isolated' ? tn.isolated : name || tn.namedNetwork}</span>
          <span aria-hidden className="text-xs transition-transform group-open:rotate-90">›</span>
        </span>
      </summary>
      <div className="space-y-4 border-t border-line p-3">
        {!own && <p className="text-xs text-warn">{together ? tn.noOwnTogether : tn.noOwnNetwork}</p>}
        {own && option('project', tn.ownNetwork, tn.ownNetworkHint)}
        {!together && option('isolated', tn.isolated, tn.isolatedHint)}
        {option('named', tn.namedNetwork, tn.namedNetworkHint, <NetworkName value={name} onChange={(v) => onChange({ name: v })} />)}
      </div>
    </details>
  )
}

function NetworkName({ value, onChange }: { value: string; onChange: (v: string) => void }) {
  const t = useT().project
  const list = useId()
  const names = useQuery({ queryKey: ['vpcs'], queryFn: () => api<string[]>('/vpcs'), staleTime: 0 })
  return (
    <div className="mt-3 space-y-2 ps-7">
      <Field label={t.networkName} name="vpc" dir="ltr" list={list} required maxLength={48} pattern="[a-z][a-z0-9\-]*" placeholder="production" value={value} onChange={(e) => onChange(e.target.value)} />
      <datalist id={list}>{names.data?.map((name) => <option key={name} value={name} />)}</datalist>
      {names.error && <ErrorNote>{names.error.message}</ErrorNote>}
      {!!names.data?.length && (
        <div className="flex flex-wrap gap-2">
          {names.data.map((name) => (
            <button key={name} type="button" aria-pressed={value === name} className="border border-line px-2 py-1 text-xs hover:border-accent aria-pressed:text-accent" onClick={() => onChange(name)}>{name}</button>
          ))}
        </div>
      )}
    </div>
  )
}

/**
 * The network of an app or a database. In lists it only shows one that is not the project's
 * own; full always names it. value is the vpc of the API, where null is the network of the
 * project: a private one, or the server's shared one in a project from before those.
 */
export function NetworkLabel({ value, projectId, full = false }: { value: string | null; projectId: string; full?: boolean }) {
  const t = useT().project
  const projects = useQuery(projectsQuery)
  const project = projects.data?.find((p) => p.id === projectId)
  if (value === null && project && !project.private_network) return <span className="text-xs text-warn">{t.sharedNetwork}</span>
  if (value === null || value === projectNetwork) return full ? <span className="text-xs text-muted">{t.ownNetwork}</span> : null
  return <span className="text-xs text-muted">{value ? <>{t.network} · <bdi>{value}</bdi></> : t.isolated}</span>
}

/** The value EditNetwork starts from: the network of the project by its name, where it has its
 *  own. undefined until the project is known. */
export function useCurrentNetwork(value: string | null, projectId: string) {
  const projects = useQuery(projectsQuery)
  if (!projects.data) return undefined
  return value === null && ownNetwork(projects.data.find((p) => p.id === projectId)) ? projectNetwork : value
}

/** The network for a database made for this app: the one its next deployment puts it on, or the
 *  project's when it is isolated. undefined when neither would put the two together. */
export function useNextNetwork(app: { vpc: string | null; pending_vpc: string | null; project_id: string }) {
  const projects = useQuery(projectsQuery)
  const next = app.pending_vpc ?? app.vpc
  if (next !== '') return next
  return ownNetwork(projects.data?.find((p) => p.id === app.project_id)) ? projectNetwork : undefined
}

/** Changes the network of something that exists. undefined is a named one without its name
 *  yet, null the server's shared network, kept until another is chosen. */
export function EditNetwork({ value, onChange, projectId, current }: {
  value: string | null | undefined
  onChange: (v: string | null | undefined) => void
  projectId: string
  current: string | null
}) {
  const t = useT().project
  const projects = useQuery(projectsQuery)
  const named = value !== null && value !== '' && value !== projectNetwork
  return <div className="space-y-3">
    <select aria-label={t.network} className="w-full border border-line bg-surface p-2 text-sm"
      value={value === null ? 'shared' : value === '' ? 'isolated' : named ? 'named' : 'project'}
      onChange={(e) => onChange(e.target.value === 'shared' ? null : e.target.value === 'isolated' ? '' : e.target.value === 'project' ? projectNetwork : undefined)}>
      {current === null && <option value="shared">{t.sharedNetwork}</option>}
      {ownNetwork(projects.data?.find((p) => p.id === projectId)) && <option value="project">{t.ownNetwork}</option>}
      <option value="isolated">{t.isolated}</option>
      <option value="named">{t.namedNetwork}</option>
    </select>
    <p className="text-xs text-muted">{value === null ? t.sharedHint : value === '' ? t.isolatedHint : named ? t.namedNetworkHint : t.ownNetworkHint}</p>
    {named && <NetworkName value={value ?? ''} onChange={(v) => onChange(v || undefined)} />}
  </div>
}

import { useEffect, useRef, useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { chime } from '@yusufceng1z/ding'
import { api } from '../lib/api'
import { duration } from '../lib/format'
import { useT } from '../lib/i18n'
import { Button, Panel } from './ui'

/** The last install or turn-off of the mail server; the panel keeps it in memory. */
export type MailOperation = {
  id: string
  action: 'install' | 'enable' | 'disable'
  running: boolean
  error?: string
  step?: string
  started_at: string
  finished_at?: string
}
type LogLine = { at: string; text: string }

export const mailOperationKey = ['mail', 'operation'] as const

export const mailOperationQuery = {
  queryKey: mailOperationKey,
  queryFn: () => api<MailOperation | null>('/mail/server/operation'),
  retry: false,
  refetchInterval: (q: { state: { data?: MailOperation | null } }) => (q.state.data?.running ? 1500 : 5000),
}

/** Shows a just-started operation's toast at once, without waiting for a poll. */
export function watchMailOperation(qc: ReturnType<typeof useQueryClient>) {
  qc.invalidateQueries({ queryKey: mailOperationKey })
}

// A finished operation seen only after the fact still shows if it ended this recently:
// a page reloaded as it ended keeps its toast.
const recentMs = 15_000

/**
 * Mounted once by the shell for admins: the mail server's operation, for the toast stack.
 * A running one shows wherever the user is, also after a reload; one that ended stays a
 * while (a failure until dismissed).
 */
export function useMailOperation(enabled: boolean) {
  const qc = useQueryClient()
  const query = useQuery({ ...mailOperationQuery, enabled })
  const op = enabled ? query.data ?? null : null
  const seen = useRef(new Set<string>()) // seen running on this page
  const ended = useRef(new Set<string>()) // their end is handled
  const timer = useRef<ReturnType<typeof setTimeout>>(undefined)
  const [endShown, setEndShown] = useState<string | null>(null)
  const dismiss = (id: string) => setEndShown((cur) => (cur === id ? null : cur))

  useEffect(() => {
    if (!op) return
    if (op.running) {
      seen.current.add(op.id)
      return
    }
    if (ended.current.has(op.id)) return
    ended.current.add(op.id)
    qc.invalidateQueries({ queryKey: ['mail'] })
    const wasSeen = seen.current.has(op.id)
    if (!wasSeen && Date.now() - new Date(op.finished_at ?? 0).getTime() > recentMs) return
    if (wasSeen) {
      chime(op.error ? 'error' : 'success', 0.5)
    }
    setEndShown(op.id)
    if (!op.error) {
      clearTimeout(timer.current)
      timer.current = setTimeout(() => dismiss(op.id), 8000)
    }
  }, [op, qc])
  useEffect(() => () => clearTimeout(timer.current), [])

  return { operation: op && (op.running || endShown === op.id) ? op : null, dismiss }
}

/** The operation's card in the toast stack, in the look of the deploy cards. */
export function MailOperationCard({ op, onView, onDismiss }: { op: MailOperation; onView: () => void; onDismiss: (id: string) => void }) {
  const t = useT()
  const tm = t.mail
  const title = op.running ? tm.operationRunning[op.action] : op.error ? tm.operationFailed[op.action] : tm.operationDone[op.action]
  const sub = op.running ? op.step : op.error || duration(op.started_at, op.finished_at ?? null)
  return (
    <li className="pointer-events-auto flex animate-[stack-in_220ms_cubic-bezier(.2,.8,.3,1)] items-center gap-3 bg-fg py-2.5 ps-4 pe-2.5 text-bg shadow-lg shadow-black/40 motion-reduce:animate-none">
      <span aria-hidden className="flex size-5 shrink-0 items-center justify-center">
        {op.running ? (
          <span className="size-4 animate-spin rounded-full border-2 border-bg/25 border-t-bg motion-reduce:animate-none" />
        ) : (
          <svg viewBox="0 0 16 16" className={op.error ? 'size-4 text-[#e5484d]' : 'size-4 text-[#12a36b]'} fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round">
            {op.error ? <path d="M4 4l8 8M12 4l-8 8" /> : <path d="M3 8.5l3.2 3.2L13 4.8" />}
          </svg>
        )}
      </span>
      <span className="min-w-0 flex-1">
        <span className="block truncate text-sm font-medium">{title}</span>
        {sub && <span className="line-clamp-2 text-xs break-words text-bg/60" dir="auto">{sub}</span>}
      </span>
      <button type="button" onClick={onView} className="shrink-0 bg-bg px-3 py-1 text-xs font-medium text-fg hover:opacity-85">{tm.viewLog}</button>
      {!op.running && (
        <button type="button" onClick={() => onDismiss(op.id)} aria-label={t.overview.dismiss} title={t.overview.dismiss}
          className="flex size-6 shrink-0 items-center justify-center text-bg/60 hover:bg-bg/10 hover:text-bg">×</button>
      )}
    </li>
  )
}

const time = new Intl.DateTimeFormat(undefined, { hour: '2-digit', minute: '2-digit', second: '2-digit', hour12: false })

/** The last operation's log on the Mail page; open from the start while it runs. */
export function MailOperationLog({ open: openFirst = false }: { open?: boolean }) {
  const tm = useT().mail
  const op = useQuery(mailOperationQuery).data
  const [open, setOpen] = useState(openFirst)
  const running = !!op?.running
  const log = useQuery({
    queryKey: [...mailOperationKey, 'log', op?.id],
    queryFn: () => api<LogLine[]>('/mail/server/operation/log?id=' + encodeURIComponent(op?.id ?? '')),
    retry: false,
    enabled: open && !!op,
    refetchInterval: running ? 1500 : false,
  })
  const box = useRef<HTMLPreElement>(null)
  useEffect(() => {
    if (box.current) box.current.scrollTop = box.current.scrollHeight
  }, [log.data, log.error])
  if (!op) return null
  const state = op.running ? tm.operationRunning[op.action] : op.error ? tm.operationFailed[op.action] : tm.operationDone[op.action]
  return (
    <Panel
      title={tm.setupLog}
      actions={<Button type="button" variant="ghost" className="h-7! px-2! text-xs!" onClick={() => setOpen((o) => !o)}>{open ? tm.hideLog : tm.showLog}</Button>}
    >
      <p className="flex flex-wrap items-center gap-x-2 px-4 py-2 text-xs text-muted">
        {op.running && <span aria-hidden className="size-3 animate-spin rounded-full border-2 border-line border-t-accent motion-reduce:animate-none" />}
        <span className={op.error ? 'text-danger' : undefined}>{state}</span>
        <span>· {time.format(new Date(op.started_at))} · {duration(op.started_at, op.finished_at ?? null)}</span>
      </p>
      {open && (
        <pre ref={box} dir="ltr" aria-live="polite" className="max-h-80 overflow-auto border-t border-line bg-bg px-4 py-3 font-mono text-xs leading-5 whitespace-pre-wrap break-words">
          {log.data?.length
            ? log.data.map((l, i) => (
                <div key={i}>
                  <span className="text-muted select-none">{time.format(new Date(l.at))}  </span>
                  {l.text}
                </div>
              ))
            : !log.error && <span className="text-muted">{log.isPending ? '…' : tm.logEmpty}</span>}
          {log.error && <div className="text-danger">{log.error.message}</div>}
        </pre>
      )}
    </Panel>
  )
}

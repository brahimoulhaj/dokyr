import { useEffect, useRef, useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { ServiceOperationCard, useServiceOperation } from './service-operation'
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

// Asked again only while one runs: the page that starts one calls watchMailOperation, and
// the Mail page looks for one started elsewhere.
export const mailOperationQuery = {
  queryKey: mailOperationKey,
  queryFn: () => api<MailOperation | null>('/mail/server/operation'),
  retry: false,
  refetchInterval: (q: { state: { data?: MailOperation | null } }): number | false => (q.state.data?.running ? 1500 : false),
}

/** Shows a just-started operation's toast at once, without waiting for a poll. */
export function watchMailOperation(qc: ReturnType<typeof useQueryClient>) {
  qc.invalidateQueries({ queryKey: mailOperationKey })
}

/**
 * Mounted once by the shell for admins: the mail server's operation, for the toast stack.
 * A running one shows wherever the user is, also after a reload; one that ended stays a
 * while (a failure until dismissed).
 */
export function useMailOperation(enabled: boolean) {
  const query = useQuery({ ...mailOperationQuery, enabled })
  const op = enabled ? query.data ?? null : null
  return useServiceOperation(op, 'mail')
}

/** The operation's card in the toast stack, in the look of the deploy cards. */
export function MailOperationCard({ op, onView, onDismiss }: { op: MailOperation; onView: () => void; onDismiss: (id: string) => void }) {
  const t = useT()
  const tm = t.mail
  const title = op.running ? tm.operationRunning[op.action] : op.error ? tm.operationFailed[op.action] : tm.operationDone[op.action]
  return <ServiceOperationCard title={title} op={op} onView={onView} onDismiss={onDismiss} />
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

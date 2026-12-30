import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { S3Form } from '../components/s3-form'
import { Button, ConfirmButton, Empty, Panel, QueryState } from '../components/ui'
import { api, s3ConnectionsQuery, type S3Connection } from '../lib/api'
import { dateTime, timeAgo } from '../lib/format'
import { useT } from '../lib/i18n'
import { Sheet } from '../components/sheet'
import { useCan } from '../lib/roles'

/** Settings → Storage: S3-compatible connections — add (checked by writing a small file),
 * test again, remove. */
export function StorageSettings() {
  const conns = useQuery(s3ConnectionsQuery)
  const can = useCan()
  const [adding, setAdding] = useState(false)
  const t = useT().settingsStorage
  return (
    <div className="space-y-3">
      <p className="text-sm text-muted">{t.intro}</p>
      <QueryState loading={conns.isPending} error={conns.error} what={t.what} />
      {conns.data && (
        <Panel
          title={t.what}
          actions={can.share &&
            <Button variant="ghost" onClick={() => setAdding(true)}>
              {t.add}
            </Button>
          }
        >
          {conns.data.length === 0 ? (
            <Empty title={t.empty}>{t.emptyHint}</Empty>
          ) : (
            <ul className="divide-y divide-line">
              {conns.data.map((c) => (
                <S3Row key={c.id} conn={c} />
              ))}
            </ul>
          )}
        </Panel>
      )}
      <Sheet open={adding} onOpenChange={setAdding} title={t.add} description={t.intro}>
        {adding && <S3Form onDone={() => setAdding(false)} onCancel={() => setAdding(false)} />}
      </Sheet>
    </div>
  )
}

function S3Row({ conn }: { conn: S3Connection }) {
  const can = useCan()
  const queryClient = useQueryClient()
  const tt = useT()
  const t = tt.settingsStorage
  const remove = useMutation({
    mutationFn: () => api<void>(`/s3-connections/${conn.id}`, { method: 'DELETE' }),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: s3ConnectionsQuery.queryKey }),
  })
  const test = useMutation({ mutationFn: () => api<{ ok: boolean }>(`/s3-connections/${conn.id}/test`, { method: 'POST' }) })
  const where = `${conn.use_ssl ? 'https' : 'http'}://${conn.endpoint}/${conn.bucket}${conn.prefix ? '/' + conn.prefix : ''}`
  return (
    <li className="flex flex-wrap items-center justify-between gap-x-6 gap-y-2 px-4 py-3">
      <div className="min-w-0">
        <p className="truncate text-sm">{conn.name}</p>
        <p className="text-xs text-muted">
          <span dir="ltr" className="[overflow-wrap:anywhere]">{where}</span> ·{' '}
          <span title={dateTime(conn.created_at)}>{t.added(timeAgo(conn.created_at))}</span>
        </p>
        {test.isSuccess && <p className="text-xs text-accent">{t.testOk}</p>}
        {test.error && <p className="text-xs text-danger">{test.error.message}</p>}
        {remove.error && <p className="text-xs text-danger">{remove.error.message}</p>}
      </div>
      <div className="flex gap-2">
        {can.share && <Button variant="ghost" disabled={test.isPending} onClick={() => test.mutate()}>
          {test.isPending ? t.testing : t.test}
        </Button>}
        {can.remove && <ConfirmButton label={tt.common.remove} confirm={tt.common.yesRemove} pending={remove.isPending} onConfirm={() => remove.mutate()} />}
      </div>
    </li>
  )
}

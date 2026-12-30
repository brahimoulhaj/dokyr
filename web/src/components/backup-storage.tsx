import { useQuery } from '@tanstack/react-query'
import { useState, type ReactNode } from 'react'
import { s3ConnectionsQuery } from '../lib/api'
import { useT } from '../lib/i18n'
import { DatabaseSelect } from '../routes/databases'
import { S3Form } from './s3-form'
import { Sheet } from './sheet'
import { QueryState } from './ui'
import { useCan } from '../lib/roles'

/**
 * A sheet's form that sends something to S3. Without a connection the sheet asks for one
 * first and goes on with it; `picker` chooses among several, or adds one, without losing
 * what the form holds.
 */
export function WithStorage({ initial = '', onCancel, children }: { initial?: string; onCancel: () => void; children: (connection: string, picker: ReactNode) => ReactNode }) {
  const t = useT().backups
  const list = useQuery(s3ConnectionsQuery)
  const can = useCan()
  const [chosen, setChosen] = useState(initial)
  const [adding, setAdding] = useState(false)
  if (!list.data) return <div className="p-5"><QueryState loading={list.isPending} error={list.error} what={t.manageStorage} /></div>
  const none = list.data.length === 0
  const connection = list.data.some((c) => c.id === chosen) ? chosen : list.data[0]?.id ?? ''
  const fill = '[&>form]:flex [&>form]:grow [&>form]:flex-col'
  return <>
    {(none || adding) && (
      <div className={fill}>
        <S3Form intro={t.storageFirst} onCancel={none ? onCancel : () => setAdding(false)} onDone={(c) => { setChosen(c.id); setAdding(false) }} />
      </div>
    )}
    {!none && (
      <div className={fill} hidden={adding}>
        {children(connection, (
          <div className="space-y-1.5">
            <DatabaseSelect label={t.storage} value={connection} onChange={setChosen}>
              {list.data.map((c) => <option key={c.id} value={c.id}>{c.name} · {c.bucket}</option>)}
            </DatabaseSelect>
            {can.share && <button type="button" className="text-xs text-accent hover:underline" onClick={() => setAdding(true)}>{t.anotherStorage}</button>}
          </div>
        ))}
      </div>
    )}
  </>
}

/** The sheet that adds an S3 connection, wherever one is missing. */
export function AddStorage({ open, onOpenChange }: { open: boolean; onOpenChange: (open: boolean) => void }) {
  const t = useT().backups
  const close = () => onOpenChange(false)
  return (
    <Sheet open={open} onOpenChange={onOpenChange} title={t.addStorage} description={t.storageFirst}>
      {open && <S3Form onCancel={close} onDone={close} />}
    </Sheet>
  )
}

import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState, type FormEvent } from 'react'
import { api, s3ConnectionsQuery, type S3Connection } from '../lib/api'
import { useT } from '../lib/i18n'
import { Fold } from './fold'
import { SheetActions } from './sheet'
import { Button, CheckOption, ErrorNote, Field } from './ui'

/** Adds an S3 connection; the server checks it by writing a small file. Four fields are
 * enough for most services, the rest is under Advanced. */
export function S3Form({ intro, onDone, onCancel }: { intro?: string; onDone: (added: S3Connection) => void; onCancel: () => void }) {
  const queryClient = useQueryClient()
  const tt = useT()
  const t = tt.settingsStorage
  const [form, setForm] = useState({ name: '', endpoint: '', region: '', bucket: '', prefix: '', access_key: '', secret_key: '' })
  const [pathStyle, setPathStyle] = useState(false)
  const set = (key: keyof typeof form) => (e: { target: { value: string } }) => setForm({ ...form, [key]: e.target.value })
  const add = useMutation({
    mutationFn: () => api<S3Connection>('/s3-connections', { method: 'POST', body: { ...form, path_style: pathStyle } }),
    onSuccess: (added) => {
      // At once in the list: the form that asked for it goes on with it.
      queryClient.setQueryData<S3Connection[]>(s3ConnectionsQuery.queryKey, (old) => old && [...old.filter((c) => c.id !== added.id), added])
      void queryClient.invalidateQueries({ queryKey: s3ConnectionsQuery.queryKey })
      onDone(added)
    },
  })
  function submit(e: FormEvent) {
    e.preventDefault()
    add.mutate()
  }
  const ready = form.endpoint.trim() && form.bucket.trim() && form.access_key.trim() && form.secret_key
  return (
    <form onSubmit={submit} className="space-y-5 p-5">
      {intro && <p className="text-sm text-muted">{intro}</p>}
      <Field label={t.endpoint} name="s3-endpoint" required dir="ltr" placeholder="s3.amazonaws.com" hintTooltip hint={t.endpointHint}
        value={form.endpoint} onChange={set('endpoint')} autoComplete="off" spellCheck={false} />
      <Field label={t.bucket} name="s3-bucket" required dir="ltr" value={form.bucket} onChange={set('bucket')} autoComplete="off" spellCheck={false} />
      <Field label={t.accessKey} name="s3-access-key" required dir="ltr" value={form.access_key} onChange={set('access_key')} autoComplete="off" spellCheck={false} />
      <Field label={t.secretKey} name="s3-secret-key" type="password" required dir="ltr" value={form.secret_key} onChange={set('secret_key')} autoComplete="new-password" />
      <Fold title={tt.newApp.advanced} note={t.advancedNote} force={!!add.error}>
        <Field label={t.region} name="s3-region" dir="ltr" placeholder="us-east-1" value={form.region} onChange={set('region')} autoComplete="off" spellCheck={false} />
        <Field label={t.prefix} name="s3-prefix" dir="ltr" placeholder="panel/registry" hintTooltip hint={t.prefixHint} value={form.prefix} onChange={set('prefix')} autoComplete="off" spellCheck={false} />
        <Field label={t.name} name="s3-name" maxLength={64} value={form.name} onChange={set('name')} autoComplete="off" />
        <CheckOption checked={pathStyle} onChange={setPathStyle} label={t.pathStyle} hint={t.pathStyleHint} />
      </Fold>
      {add.error && <ErrorNote>{add.error.message}<span className="mt-1 block">{t.checkHelp}</span></ErrorNote>}
      <SheetActions>
        <Button type="submit" disabled={add.isPending || !ready}>{add.isPending ? t.checking : t.save}</Button>
        <Button type="button" variant="ghost" onClick={onCancel}>{tt.common.cancel}</Button>
      </SheetActions>
    </form>
  )
}

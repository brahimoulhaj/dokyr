import type { FormEvent, ReactNode } from 'react'
import { useT } from '../lib/i18n'
import { createOnlyValue } from '../lib/new-app'
import { Button, Panel } from './ui'

/**
 * The new app page: the form and, for a source that makes more than the form says (a Compose
 * file, a template), a card beside it with what it will create, kept in view while the form
 * scrolls. Each source brings its own form and summary.
 */
export function NewAppLayout({ onSubmit, summary, children }: { onSubmit: (e: FormEvent) => void; summary?: ReactNode; children: ReactNode }) {
  const t = useT()
  if (!summary) {
    return (
      <Panel className="max-w-2xl">
        <form onSubmit={onSubmit} className="space-y-5 p-5">{children}</form>
      </Panel>
    )
  }
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] items-start gap-6 lg:grid-cols-[minmax(0,1fr)_22rem]">
      <Panel>
        <form onSubmit={onSubmit} className="space-y-5 p-5">{children}</form>
      </Panel>
      <Panel title={t.newApp.summary} className="lg:sticky lg:top-4">
        {summary}
      </Panel>
    </div>
  )
}

/**
 * The form's buttons, closing its panel. Goes last inside the form. The main one creates
 * and deploys (see wantsDeploy). onlyCreate is the label of the single button of a form
 * whose app cannot be deployed yet.
 */
export function CreateActions({ pending, disabled, onlyCreate, onCancel }: { pending: boolean; disabled?: boolean; onlyCreate?: string; onCancel: () => void }) {
  const t = useT()
  return (
    <div className="-mx-5 -mb-5 flex flex-wrap gap-2 border-t border-line px-5 py-4">
      {onlyCreate ? (
        <Button type="submit" value={createOnlyValue} disabled={disabled || pending}>{pending ? t.common.creating : onlyCreate}</Button>
      ) : (
        <>
          <Button type="submit" disabled={disabled || pending}>{pending ? t.common.creating : t.newApp.createAndDeploy}</Button>
          <Button type="submit" value={createOnlyValue} variant="ghost" disabled={disabled || pending}>{t.newApp.createOnly}</Button>
        </>
      )}
      <Button type="button" variant="ghost" onClick={onCancel}>{t.common.cancel}</Button>
    </div>
  )
}

/** The summary as label and value lines. A row without a value shows a dash: not chosen yet. */
export function SummaryRows({ rows }: { rows: { label: string; value?: ReactNode; ltr?: boolean }[] }) {
  return (
    <dl className="divide-y divide-line">
      {rows.map((r) => (
        <div key={r.label} className="space-y-0.5 px-4 py-2.5">
          <dt className="text-xs text-muted">{r.label}</dt>
          <dd className="text-sm [overflow-wrap:anywhere]" dir={r.ltr ? 'ltr' : undefined}>
            {r.value === undefined || r.value === '' || r.value === null || r.value === false ? <span className="text-muted">—</span> : r.value}
          </dd>
        </div>
      ))}
    </dl>
  )
}

/** Names in a summary value: variables, container paths. */
export function NameList({ names }: { names: string[] }) {
  if (names.length === 0) return null
  return (
    <ul className="space-y-0.5 font-mono text-xs" dir="ltr">
      {names.map((n) => <li key={n} className="[overflow-wrap:anywhere]">{n}</li>)}
    </ul>
  )
}

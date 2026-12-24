import { X } from '@phosphor-icons/react'
import type { ReactNode } from 'react'
import { useT } from '../lib/i18n'
import { cx } from './ui'

/** The bar at the bottom of a list with checked rows: how many, and what can be done with them. */
export function BulkBar({ label, count, busy, onClear, children }: { label: string; count: number; busy: boolean; onClear: () => void; children: ReactNode }) {
  const t = useT()
  if (count === 0) return null
  return (
    <div className="bulk-bar pointer-events-none fixed inset-x-0 bottom-5 z-30 flex justify-center px-4">
      <div
        role="toolbar"
        aria-label={label}
        className="pointer-events-auto flex max-w-full animate-[stack-in_220ms_cubic-bezier(.2,.8,.3,1)] items-stretch border border-line-strong bg-surface shadow-[5px_5px_0_0_rgb(0_0_0/0.3)] motion-reduce:animate-none"
      >
        <span className="flex shrink-0 items-center gap-2.5 bg-accent ps-3 pe-3.5 text-accent-fg" aria-live="polite">
          <span className="font-pixel text-base leading-none tabular-nums">{String(count).padStart(2, '0')}</span>
          <span className="font-pixel text-[10px] uppercase leading-none">{busy ? t.common.working : t.project.selectedLabel}</span>
        </span>
        <div className="flex min-w-0 items-stretch divide-x divide-line overflow-x-auto">{children}</div>
        <button
          type="button"
          disabled={busy}
          onClick={onClear}
          aria-label={t.project.clearSelection}
          title={t.project.clearSelection}
          className="flex w-11 shrink-0 items-center justify-center border-s border-line-strong text-muted transition-colors hover:bg-raised hover:text-fg disabled:opacity-35"
        >
          <X size={15} aria-hidden />
        </button>
      </div>
    </div>
  )
}

export function BulkButton({ danger, ...props }: { danger?: boolean; disabled: boolean; title?: string; onClick: () => void; children: ReactNode }) {
  return (
    <button
      type="button"
      {...props}
      className={cx(
        'h-11 shrink-0 px-3.5 text-sm transition-colors disabled:cursor-not-allowed disabled:opacity-35',
        danger ? 'text-danger enabled:hover:bg-danger enabled:hover:text-bg' : 'text-muted enabled:hover:bg-raised enabled:hover:text-fg',
      )}
    />
  )
}

/** The checkbox above such a list. */
export function SelectAll({ checked, some, disabled, label, onChange }: { checked: boolean; some: boolean; disabled?: boolean; label: string; onChange: (on: boolean) => void }) {
  return (
    <label className={cx('flex items-center gap-3 text-xs text-muted', !disabled && 'cursor-pointer')}>
      <input type="checkbox" className="accent-[var(--color-accent)]" checked={checked} disabled={disabled}
        ref={(el) => { if (el) el.indeterminate = some && !checked }} onChange={(e) => onChange(e.target.checked)} />
      {label}
    </label>
  )
}

/** The names an action applies to, inside its confirmation dialog. */
export function BulkNames({ names }: { names: string[] }) {
  return (
    <span dir="ltr" className="mt-3 block max-h-40 overflow-y-auto border-s-2 border-line-strong ps-3 text-fg">
      {names.map((n, i) => <span key={i} className="block truncate">{n}</span>)}
    </span>
  )
}

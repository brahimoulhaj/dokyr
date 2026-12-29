import { useState, type ReactNode } from 'react'

/**
 * Settings most people leave alone, folded behind their title. note says what is inside or
 * chosen. It opens by itself when a field in it stops the form from being sent: the browser
 * could not show what is wrong with a field it hides.
 */
export function Fold({ title, note, force = false, children }: { title: ReactNode; note?: ReactNode; force?: boolean; children: ReactNode }) {
  const [opened, setOpened] = useState(false)
  return (
    <details
      className="group/fold border border-line"
      open={opened || force}
      onToggle={(e) => e.target === e.currentTarget && setOpened(e.currentTarget.open)}
      onInvalidCapture={(e) => { e.currentTarget.open = true }}
    >
      <summary onClick={(e) => force && e.preventDefault()} className="flex cursor-pointer items-center justify-between gap-3 px-3 py-2.5 text-sm text-muted hover:text-fg">
        <span className="shrink-0">{title}</span>
        <span className="flex min-w-0 items-center gap-3">
          {note && <span className="truncate text-xs">{note}</span>}
          <span aria-hidden className="text-xs transition-transform group-open/fold:rotate-90">›</span>
        </span>
      </summary>
      <div className="space-y-4 border-t border-line p-3">{children}</div>
    </details>
  )
}

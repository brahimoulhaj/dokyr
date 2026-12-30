import type { ReactNode } from 'react'
import { useT } from '../lib/i18n'
import { useCan } from '../lib/roles'
import { cx } from './ui'

/** Settings a viewer may read: for them every field and button inside is disabled, under a
 * line that says why. What opens in a sheet is out of its reach, but the button that opens it is not. */
export function Editable({ children, className }: { children: ReactNode; className?: string }) {
  const t = useT()
  const { write } = useCan()
  if (write) return className ? <div className={className}>{children}</div> : children
  return (
    <fieldset disabled className={cx('min-w-0', className ?? 'space-y-6')}>
      <p className="text-xs text-muted">{t.users.viewOnly}</p>
      {children}
    </fieldset>
  )
}

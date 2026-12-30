import { useLayoutEffect, useRef, type ReactNode } from 'react'
import { cx } from './ui'

/** The row of tabs of a page. On a narrow screen it scrolls, and the open tab is brought
 * into view; current says when another one opens. */
export function TabNav({ label, current, className, children }: { label: string; current: string | undefined; className?: string; children: ReactNode }) {
  const nav = useRef<HTMLElement>(null)
  useLayoutEffect(() => {
    const open = nav.current?.querySelector('[aria-current="page"]')
    if (!nav.current || !open) return
    // Measured on screen, so that it holds from right to left too.
    const row = nav.current.getBoundingClientRect()
    const tab = open.getBoundingClientRect()
    nav.current.scrollLeft += tab.left + tab.width / 2 - (row.left + row.width / 2)
  }, [current])
  return (
    <nav ref={nav} aria-label={label} className={cx('flex overflow-x-auto overflow-y-hidden border-b border-line', className ?? 'gap-1')}>
      {children}
    </nav>
  )
}

/** The sections of a settings page as a drop-down, on a phone only; wider screens list them. */
export function SectionSelect<T extends string>(props: { label: string; value: T; options: { value: T; label: string }[]; onChange: (value: T) => void }) {
  return (
    <select aria-label={props.label} value={props.value} onChange={(e) => props.onChange(e.target.value as T)}
      className="h-10 w-full border border-line bg-surface px-3 text-sm text-fg focus:border-accent focus:outline-none md:hidden">
      {props.options.map((o) => <option key={o.value} value={o.value}>{o.label}</option>)}
    </select>
  )
}

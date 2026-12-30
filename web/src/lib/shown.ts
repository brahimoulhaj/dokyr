/** How long a hidden tab keeps its live connections: a quick look elsewhere costs nothing. */
const KEEP = 10_000

/**
 * Keeps a live connection only while the tab is on screen. Browsers open six connections to
 * one address over plain HTTP, for all tabs together, so tabs left in the background would
 * block the one in front. open runs now, or as soon as the tab is first shown, and again when
 * it comes back after close. Returns what ends it for good.
 */
export function whileShown(open: () => void, close: () => void): () => void {
  let isOpen = false
  let timer = 0
  const set = (value: boolean) => {
    if (value === isOpen) return
    isOpen = value
    if (value) open()
    else close()
  }
  const onChange = () => {
    window.clearTimeout(timer)
    if (document.hidden) timer = window.setTimeout(() => set(false), KEEP)
    else set(true)
  }
  document.addEventListener('visibilitychange', onChange)
  if (!document.hidden) set(true)
  return () => {
    document.removeEventListener('visibilitychange', onChange)
    window.clearTimeout(timer)
    set(false)
  }
}

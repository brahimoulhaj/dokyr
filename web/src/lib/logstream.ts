import { useCallback, useEffect, useState } from 'react'
import { whileShown } from './shown'

export type LogLine = {
  /** Position in this stream; a stable key that survives trimming. */
  n: number
  stream?: 'stdout' | 'stderr'
  time?: string
  text: string
}

/** connecting: opening or re-opening · live: receiving · ended: the server finished · error: refused */
export type StreamState = 'connecting' | 'live' | 'ended' | 'error'

/** Lines kept in memory; older ones are dropped so a chatty container cannot exhaust the tab. */
export const MAX_LINES = 5000

/**
 * Follows a server-sent log stream. The browser reconnects by itself after a network
 * blip and the server resumes after the last line it delivered, so lines are neither
 * lost nor repeated. A hidden tab lets the stream go and picks it up the same way. Lines are appended once per animation frame, not once per line.
 */
export function useLogStream(url: string | null) {
  const [lines, setLines] = useState<LogLine[]>([])
  const [state, setState] = useState<StreamState>('connecting')
  const [end, setEnd] = useState<Record<string, string> | null>(null)
  const [attempt, setAttempt] = useState(0)

  useEffect(() => {
    setLines([])
    setEnd(null)
    if (!url) {
      setState('ended')
      return
    }
    setState('connecting')

    let source: EventSource | null = null
    let last = '' // the id of the last line received
    let done = false
    let pending: LogLine[] = []
    let frame = 0
    let n = 0
    const flush = () => {
      frame = 0
      const batch = pending
      pending = []
      setLines((prev) => {
        const next = prev.concat(batch)
        return next.length > MAX_LINES ? next.slice(next.length - MAX_LINES) : next
      })
    }

    const open = () => {
      if (done) return
      const stream = new EventSource(last ? `${url}${url.includes('?') ? '&' : '?'}after=${encodeURIComponent(last)}` : url)
      source = stream
      stream.onopen = () => setState('live')
      stream.addEventListener('log', (e) => {
        const { data, lastEventId } = e as MessageEvent<string>
        last = lastEventId
        pending.push({ ...(JSON.parse(data) as Omit<LogLine, 'n'>), n: n++ })
        // A hidden tab gets no animation frames; keep the backlog bounded until it is shown again.
        if (pending.length > MAX_LINES) pending = pending.slice(pending.length - MAX_LINES)
        if (!frame) frame = requestAnimationFrame(flush)
      })
      stream.addEventListener('end', (e) => {
        done = true
        setEnd(JSON.parse((e as MessageEvent<string>).data) as Record<string, string>)
        setState('ended')
        stream.close() // otherwise the browser would reconnect and replay the stream
      })
      // CLOSED means the server refused (signed out, no container); otherwise it is retrying.
      stream.onerror = () => setState(stream.readyState === EventSource.CLOSED ? 'error' : 'connecting')
    }
    const stop = whileShown(open, () => source?.close())

    return () => {
      stop()
      if (frame) cancelAnimationFrame(frame)
    }
  }, [url, attempt])

  const reconnect = useCallback(() => setAttempt((a) => a + 1), [])
  return { lines, state, end, reconnect }
}

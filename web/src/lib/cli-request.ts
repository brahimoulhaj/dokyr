/** What the CLI puts in the link it opens: where it listens, and what binds the answer to it. */
export type CliRequest = { port: number; state: string; challenge: string; device: string; code: string }

export function parseCliRequest(s: Record<string, unknown>): CliRequest {
  const text = (v: unknown) => (typeof v === 'string' || typeof v === 'number' ? String(v) : '')
  const port = Number(s.port)
  return { port: Number.isInteger(port) ? port : 0, state: text(s.state), challenge: text(s.challenge), device: text(s.device), code: text(s.code) }
}

export const valid = (r: CliRequest) => r.port >= 1024 && r.port <= 65535 && /^[A-Za-z0-9_-]{16,128}$/.test(r.state) && /^[A-Za-z0-9_-]{43}$/.test(r.challenge)

// A sign-in that had to pass through the sign-in page waits here, in this tab only, so
// it survives every way of signing in (GitHub leaves the page and comes back).
const pendingKey = 'cli-authorize'
const pendingTTL = 10 * 60_000

export function holdCliRequest(r: CliRequest) {
  try {
    sessionStorage.setItem(pendingKey, JSON.stringify({ at: Date.now(), request: r }))
  } catch {
    // Without storage the user opens the link again after signing in.
  }
}

export function takeCliRequest(): CliRequest | null {
  try {
    const raw = sessionStorage.getItem(pendingKey)
    if (!raw) return null
    sessionStorage.removeItem(pendingKey)
    const held = JSON.parse(raw) as { at: number; request: Record<string, unknown> }
    if (Date.now() - held.at > pendingTTL) return null
    const request = parseCliRequest(held.request)
    return valid(request) ? request : null
  } catch {
    return null
  }
}

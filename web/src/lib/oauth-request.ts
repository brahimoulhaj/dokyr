/** The parameters of an OAuth authorization request, as the client put them in the link. */
export type OAuthRequest = {
  response_type: string
  client_id: string
  redirect_uri: string
  state: string
  scope: string
  code_challenge: string
  code_challenge_method: string
  resource: string
}

const keys: (keyof OAuthRequest)[] = ['response_type', 'client_id', 'redirect_uri', 'state', 'scope', 'code_challenge', 'code_challenge_method', 'resource']

export function parseOAuthRequest(s: Record<string, unknown>): OAuthRequest {
  const out = {} as OAuthRequest
  for (const k of keys) out[k] = typeof s[k] === 'string' ? (s[k] as string) : ''
  return out
}

export const complete = (r: OAuthRequest) => r.client_id !== '' && r.redirect_uri !== ''

// A request that had to pass through the sign-in page waits here, in this tab only, like
// a CLI sign-in does.
const pendingKey = 'oauth-authorize'
const pendingTTL = 10 * 60_000

export function holdOAuthRequest(r: OAuthRequest) {
  try {
    sessionStorage.setItem(pendingKey, JSON.stringify({ at: Date.now(), request: r }))
  } catch {
    // Without storage the user starts the connection again after signing in.
  }
}

export function takeOAuthRequest(): OAuthRequest | null {
  try {
    const raw = sessionStorage.getItem(pendingKey)
    if (!raw) return null
    sessionStorage.removeItem(pendingKey)
    const held = JSON.parse(raw) as { at: number; request: Record<string, unknown> }
    if (Date.now() - held.at > pendingTTL) return null
    const request = parseOAuthRequest(held.request)
    return complete(request) ? request : null
  } catch {
    return null
  }
}

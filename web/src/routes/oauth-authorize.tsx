import { useMutation, useQuery, useSuspenseQuery } from '@tanstack/react-query'
import { getRouteApi } from '@tanstack/react-router'
import { useEffect, useState } from 'react'
import { AuthCard, Button, ErrorNote } from '../components/ui'
import { api, meQuery, metaQuery } from '../lib/api'
import { useT } from '../lib/i18n'
import { complete } from '../lib/oauth-request'

const route = getRouteApi('/oauth/authorize')

type Check =
  | { error: string; redirect?: string }
  | { error?: undefined; client_name: string; client_id: string; verified: boolean; redirect_host: string; scope: 'read' | 'write'; role: string }

/** Where an AI application sends the browser to be approved: the signed-in user says
 * whether it may act as them, and with how much access. */
export function OAuthAuthorizePage() {
  const request = route.useSearch()
  const { data: meta } = useSuspenseQuery(metaQuery)
  const { data: me } = useSuspenseQuery(meQuery)
  const t = useT()
  const [readOnly, setReadOnly] = useState(false)

  const check = useQuery({
    queryKey: ['oauth-check', request],
    queryFn: () => api<Check>('/oauth/authorize/check', { method: 'POST', body: request }),
    enabled: complete(request),
    staleTime: Infinity,
    retry: false,
  })
  const answer = useMutation({
    mutationFn: (approve: boolean) =>
      api<{ redirect: string }>('/oauth/authorize', { method: 'POST', body: { ...request, approve, read_only: readOnly } }),
    onSuccess: ({ redirect }) => location.assign(redirect),
  })

  // An error the client must hear about (its redirect is known to be its own) goes back to it.
  const bounce = check.data?.error ? check.data.redirect : undefined
  useEffect(() => {
    if (bounce) location.assign(bounce)
  }, [bounce])

  const problem = !complete(request) ? 'invalid' : check.error ? 'internal' : check.data?.error && !bounce ? check.data.error : null
  if (problem) {
    return (
      <AuthCard product={meta.name} title={t.mcp.badTitle} subtitle={t.mcp.consentSubtitle}>
        <p className="text-sm text-muted">{t.mcp.errors[problem] ?? t.mcp.errors.invalid}</p>
      </AuthCard>
    )
  }
  if (!check.data || bounce) {
    return (
      <AuthCard product={meta.name} title={t.mcp.consentTitle} subtitle={t.mcp.consentSubtitle}>
        <p className="text-sm text-muted">{bounce ? t.mcp.returning : '…'}</p>
      </AuthCard>
    )
  }

  const c = check.data as Extract<Check, { client_name: string }>
  const readOnlyAsked = c.scope === 'read'
  const done = answer.isPending || answer.isSuccess
  return (
    <AuthCard product={meta.name} title={t.mcp.consentTitle} subtitle={t.mcp.consentSubtitle}>
      <dl className="space-y-3 text-sm">
        <div>
          <dt className="text-xs text-muted">{t.mcp.application}</dt>
          <dd className="[overflow-wrap:anywhere] text-accent">{c.client_name}</dd>
          <dd className="text-xs text-muted">{c.verified ? t.mcp.verified : t.mcp.unverified}</dd>
        </div>
        <div>
          <dt className="text-xs text-muted">{t.mcp.returnsTo}</dt>
          <dd className="[overflow-wrap:anywhere]" dir="ltr">{c.redirect_host}</dd>
        </div>
        <div>
          <dt className="text-xs text-muted">{t.mcp.account}</dt>
          <dd className="[overflow-wrap:anywhere]" dir="ltr">{me?.email}</dd>
        </div>
      </dl>

      <fieldset className="mt-5 space-y-2">
        <legend className="mb-2 text-xs text-muted">{t.mcp.access}</legend>
        {readOnlyAsked ? (
          <p className="text-sm">{t.mcp.readOnly} <span className="text-xs text-muted">— {t.mcp.readOnlyAsked}</span></p>
        ) : (
          <>
            <Choice checked={!readOnly} onChange={() => setReadOnly(false)} label={t.mcp.full(c.role)} hint={t.mcp.fullHint} />
            <Choice checked={readOnly} onChange={() => setReadOnly(true)} label={t.mcp.readOnly} hint={t.mcp.readOnlyHint} />
          </>
        )}
      </fieldset>

      <p className="mt-5 mb-5 text-xs text-muted">{t.mcp.check}</p>
      {answer.error && <ErrorNote>{answer.error.message}</ErrorNote>}
      <div className="mt-4 flex gap-3">
        <Button type="button" className="flex-1" disabled={done} onClick={() => answer.mutate(true)}>
          {done ? t.mcp.approving : t.mcp.approve}
        </Button>
        <Button type="button" variant="ghost" disabled={done} onClick={() => answer.mutate(false)}>
          {t.mcp.deny}
        </Button>
      </div>
    </AuthCard>
  )
}

function Choice(props: { checked: boolean; onChange: () => void; label: string; hint: string }) {
  return (
    <label className="flex cursor-pointer gap-3 border border-line p-3 has-[:checked]:border-accent">
      <input type="radio" name="access" className="mt-1 accent-[var(--color-accent)]" checked={props.checked} onChange={props.onChange} />
      <span>
        <span className="block text-sm">{props.label}</span>
        <span className="block text-xs text-muted">{props.hint}</span>
      </span>
    </label>
  )
}

import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { api, mcpInfoQuery, oauthGrantsQuery, type OAuthGrant } from '../lib/api'
import { dateTime, timeAgo } from '../lib/format'
import { useT } from '../lib/i18n'
import { Button, ConfirmButton, Empty, Panel, QueryState } from './ui'

/** How to connect an AI agent over MCP, and the applications connected with OAuth. */
export function McpConnect() {
  const t = useT()
  const info = useQuery(mcpInfoQuery)
  const grants = useQuery(oauthGrantsQuery)

  return (
    <div className="space-y-6">
      <Panel title={t.mcp.title}>
        {!info.data ? (
          <div className="p-4">
            <QueryState loading={info.isPending} error={info.error} what={t.mcp.title} />
          </div>
        ) : (
          <div className="space-y-5 p-4">
            <p className="text-sm text-muted">{t.mcp.intro}</p>
            <div>
              <p className="mb-1 text-xs text-muted">{t.mcp.serverUrl}</p>
              <Copyable text={info.data.url} />
            </div>
            <p className={info.data.oauth ? 'text-xs text-accent' : 'text-xs text-muted'}>{info.data.oauth ? t.mcp.oauthOn : t.mcp.oauthOff}</p>
            {info.data.oauth && (
              <section className="space-y-2">
                <h3 className="text-sm">{t.mcp.withOAuth}</h3>
                <p className="text-xs text-muted">{t.mcp.withOAuthHint}</p>
                <Copyable text={`claude mcp add --transport http ${info.data.name} ${info.data.url}`} />
              </section>
            )}
            <section className="space-y-2">
              <h3 className="text-sm">{t.mcp.withToken}</h3>
              <p className="text-xs text-muted">{t.mcp.withTokenHint}</p>
              <Copyable text={`claude mcp add --transport http ${info.data.name} ${info.data.url} --header "Authorization: Bearer <token>"`} />
              <Copyable
                block
                text={JSON.stringify({ mcpServers: { [info.data.name]: { url: info.data.url, headers: { Authorization: 'Bearer <token>' } } } }, null, 2)}
              />
            </section>
          </div>
        )}
      </Panel>

      <Panel title={t.mcp.connected}>
        {!grants.data ? (
          <div className="p-4">
            <QueryState loading={grants.isPending} error={grants.error} what={t.mcp.what} />
          </div>
        ) : grants.data.length === 0 ? (
          <Empty title={t.mcp.noConnected} />
        ) : (
          <ul className="divide-y divide-line">
            {grants.data.map((g) => (
              <GrantRow key={g.id} grant={g} />
            ))}
          </ul>
        )}
      </Panel>
    </div>
  )
}

/** A value to copy: one line, or a block of text. */
function Copyable({ text, block = false }: { text: string; block?: boolean }) {
  const t = useT()
  const [copied, setCopied] = useState(false)
  async function copy() {
    try {
      await navigator.clipboard.writeText(text)
      setCopied(true)
      setTimeout(() => setCopied(false), 1500)
    } catch {
      setCopied(false)
    }
  }
  return (
    <div className="flex items-start gap-2">
      <pre dir="ltr" className={`min-w-0 flex-1 overflow-x-auto border border-line bg-bg p-2 text-xs ${block ? '' : 'whitespace-pre'}`}>
        {text}
      </pre>
      <Button type="button" variant="ghost" className="h-8 shrink-0 px-2 text-xs" onClick={copy}>
        {copied ? t.common.copied : t.common.copy}
      </Button>
    </div>
  )
}

function GrantRow({ grant }: { grant: OAuthGrant }) {
  const queryClient = useQueryClient()
  const t = useT()
  const revoke = useMutation({
    mutationFn: () => api<void>(`/oauth/grants/${grant.id}`, { method: 'DELETE' }),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: oauthGrantsQuery.queryKey }),
  })
  return (
    <li className="flex flex-wrap items-center justify-between gap-x-6 gap-y-2 px-4 py-3">
      <div className="min-w-0">
        <p className="truncate text-sm">
          {grant.client_name} <span className="text-xs text-muted">· {grant.scope === 'write' ? t.mcp.scopeWrite : t.mcp.scopeRead}</span>
        </p>
        <p className="text-xs text-muted">
          <span title={dateTime(grant.created_at)}>{t.settingsTokens.createdAgo(timeAgo(grant.created_at))}</span>
          {' · '}
          <span title={dateTime(grant.last_used_at)}>
            {grant.last_used_at ? t.settingsTokens.lastUsed(timeAgo(grant.last_used_at)) : t.settingsTokens.neverUsed}
          </span>
        </p>
        {revoke.error && <p className="text-xs text-danger">{revoke.error.message}</p>}
      </div>
      <ConfirmButton label={t.mcp.disconnect} confirm={t.mcp.yesDisconnect} pending={revoke.isPending} onConfirm={() => revoke.mutate()} />
    </li>
  )
}

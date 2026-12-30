import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState, type FormEvent } from 'react'
import { Sheet, SheetActions } from '../components/sheet'
import { Badge, Button, CheckOption, ConfirmButton, Empty, ErrorNote, Field, HelpTip, Panel, QueryState } from '../components/ui'
import { api, gitSourcesQuery, type GitHubManifest, type GitSource } from '../lib/api'
import { dateTime, timeAgo } from '../lib/format'
import { rich, useT } from '../lib/i18n'
import { useCan } from '../lib/roles'

/** Git connections: a GitHub App or a GitLab token, for private repositories. `bare` drops
 * the section title where the page already names it. */
export function GitConnections({ bare = false }: { bare?: boolean }) {
  const sources = useQuery(gitSourcesQuery)
  const can = useCan()
  const [adding, setAdding] = useState<Kind | null>(null)
  // Kept while the sheet closes, so its title does not change during the animation.
  const [kind, setKind] = useState<Kind>('github')
  const open = (k: Kind) => { setKind(k); setAdding(k) }
  const close = () => setAdding(null)
  // GitHub sends the browser back here; a failed connection arrives with its reason.
  const [callbackError] = useState(() => new URLSearchParams(location.search).get('git_error'))
  const t = useT()

  return (
    <Panel
      title={bare ? undefined : <span className="inline-flex items-center gap-2">{t.settingsGit.title}<HelpTip label={t.settingsGit.title}>{t.settingsGit.intro}</HelpTip></span>}
      actions={can.share &&
        <span className="flex gap-2">
          <Button variant="ghost" className="h-7 px-2 text-xs" onClick={() => open('github')}>
            {t.settingsGit.connectGitHub}
          </Button>
          <Button variant="ghost" className="h-7 px-2 text-xs" onClick={() => open('gitlab')}>
            {t.settingsGit.connectGitLab}
          </Button>
          <Button variant="ghost" className="h-7 px-2 text-xs" onClick={() => open('deploy_key')}>
            {t.settingsGit.addDeployKey}
          </Button>
        </span>
      }
    >
      {callbackError && (
        <div className="border-b border-line p-4">
          <ErrorNote>{t.settingsGit.notConnected(callbackError)}</ErrorNote>
        </div>
      )}
      <Sheet
        open={adding !== null}
        onOpenChange={(o) => !o && close()}
        title={kind === 'github' ? t.settingsGit.connectGitHub : kind === 'gitlab' ? t.settingsGit.connectGitLab : t.settingsGit.addDeployKey}
        description={kind === 'deploy_key' ? t.settingsGit.deployKeyIntro : kind === 'github' ? t.settingsGit.intro : undefined}
      >
        {adding === 'github' && <ConnectGitHub onCancel={close} />}
        {adding === 'gitlab' && <ConnectGitLab onDone={close} />}
        {adding === 'deploy_key' && <AddDeployKey onDone={close} />}
      </Sheet>
      {!sources.data && (
        <div className="p-4">
          <QueryState loading={sources.isPending} error={sources.error} what={t.settingsGit.what} />
        </div>
      )}
      {sources.data &&
        (sources.data.length === 0 ? (
          <Empty title={t.settingsGit.empty}>{t.settingsGit.emptyHint}</Empty>
        ) : (
          <ul className="divide-y divide-line">
            {sources.data.map((s) => (
              <SourceRow key={s.id} source={s} />
            ))}
          </ul>
        ))}
    </Panel>
  )
}

type Kind = 'github' | 'gitlab' | 'deploy_key'

/**
 * Creating the app happens on GitHub: the panel prepares a manifest, the browser posts
 * it there, and GitHub returns to the panel, which then sends the user on to choose
 * repositories.
 */
function ConnectGitHub({ onCancel }: { onCancel: () => void }) {
  const t = useT()
  const [organization, setOrganization] = useState('')
  const start = useMutation({
    mutationFn: () =>
      api<GitHubManifest>('/git-sources/github', { method: 'POST', body: { origin: location.origin, organization: organization.trim() } }),
    onSuccess: (m) => {
      const form = document.createElement('form')
      form.method = 'post'
      form.action = m.action_url
      const input = document.createElement('input')
      input.type = 'hidden'
      input.name = 'manifest'
      input.value = m.manifest
      form.appendChild(input)
      document.body.appendChild(form)
      form.submit()
    },
  })

  function submit(e: FormEvent) {
    e.preventDefault()
    start.mutate()
  }

  return (
    <form onSubmit={submit} className="space-y-5 p-5">
      <ol className="list-decimal space-y-1 ps-5 text-xs text-muted">
        <li>{t.settingsGit.step1}</li>
        <li>{t.settingsGit.step2}</li>
        <li>{t.settingsGit.step3}</li>
      </ol>
      <div>
        <Field
          label={t.settingsGit.organization}
          name="github-organization"
          placeholder="my-org"
          dir="ltr"
          hint={t.settingsGit.organizationHint}
          value={organization}
          onChange={(e) => setOrganization(e.target.value)}
          autoComplete="off"
        />
      </div>
      {start.error && <ErrorNote>{start.error.message}</ErrorNote>}
      <SheetActions>
        <Button type="submit" disabled={start.isPending || start.isSuccess}>
          {start.isPending || start.isSuccess ? t.settingsGit.openingGitHub : t.settingsGit.continueOnGitHub}
        </Button>
        <Button type="button" variant="ghost" onClick={onCancel}>
          {t.common.cancel}
        </Button>
      </SheetActions>
    </form>
  )
}

/** A new GitLab connection, or a change of the token and webhooks of `source`. */
function ConnectGitLab({ source, onDone }: { source?: GitSource; onDone: () => void }) {
  const queryClient = useQueryClient()
  const t = useT()
  const [baseUrl, setBaseUrl] = useState('https://gitlab.com')
  const [token, setToken] = useState('')
  const [webhooks, setWebhooks] = useState(source?.webhooks ?? false)
  const add = useMutation({
    mutationFn: () => source
      ? api<GitSource>(`/git-sources/${source.id}/gitlab`, { method: 'PUT', body: { token: token.trim(), webhooks } })
      : api<GitSource>('/git-sources/gitlab', { method: 'POST', body: { base_url: baseUrl.trim(), token: token.trim(), webhooks } }),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: gitSourcesQuery.queryKey })
      onDone()
    },
  })

  function submit(e: FormEvent) {
    e.preventDefault()
    add.mutate()
  }

  return (
    <form onSubmit={submit} className="space-y-5 p-5">
      <p className="text-xs text-muted">
        {rich(webhooks ? t.settingsGit.gitlabIntroWebhooks : t.settingsGit.gitlabIntro, {
          c: (scope) => (
            <code className="text-fg" dir="ltr">
              {scope}
            </code>
          ),
        })}
      </p>
      <div className="space-y-5">
        {!source && (
          <Field
            label={t.settingsGit.gitlabAddress}
            name="gitlab-url"
            type="url"
            required
            pattern="https://.+"
            title={t.settingsGit.httpsUrl}
            dir="ltr"
            value={baseUrl}
            onChange={(e) => setBaseUrl(e.target.value)}
          />
        )}
        <Field
          label={source ? t.settingsGit.newToken : t.settingsGit.accessToken}
          name="gitlab-token"
          type="password"
          required={!source}
          hint={source ? t.settingsGit.newTokenHint : undefined}
          placeholder="glpat-…"
          dir="ltr"
          value={token}
          onChange={(e) => setToken(e.target.value)}
          autoComplete="off"
        />
        <CheckOption checked={webhooks} onChange={setWebhooks} label={t.settingsGit.webhooks} hint={t.settingsGit.webhooksHint} />
      </div>
      {add.error && <ErrorNote>{add.error.message}</ErrorNote>}
      <SheetActions>
        <Button type="submit" disabled={add.isPending || (source ? !token.trim() && webhooks === source.webhooks : !token.trim())}>
          {add.isPending ? t.settingsGit.checkingToken : source ? t.common.save : t.settingsGit.connect}
        </Button>
        <Button type="button" variant="ghost" onClick={onDone}>
          {t.common.cancel}
        </Button>
      </SheetActions>
    </form>
  )
}

/** A new deploy key: only a name; the key pair is made by the panel. */
function AddDeployKey({ onDone }: { onDone: () => void }) {
  const queryClient = useQueryClient()
  const t = useT()
  const [name, setName] = useState('')
  const add = useMutation({
    mutationFn: () => api<GitSource>('/git-sources/deploy-key', { method: 'POST', body: { name } }),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: gitSourcesQuery.queryKey })
      onDone()
    },
  })
  function submit(e: FormEvent) {
    e.preventDefault()
    add.mutate()
  }
  return (
    <form onSubmit={submit} className="space-y-5 p-5">
      <div>
        <Field
          label={t.settingsGit.deployKeyName}
          name="deploy-key-name"
          placeholder="shop-api"
          maxLength={64}
          value={name}
          onChange={(e) => setName(e.target.value)}
          autoComplete="off"
        />
      </div>
      {add.error && <ErrorNote>{add.error.message}</ErrorNote>}
      <SheetActions>
        <Button type="submit" disabled={add.isPending}>
          {add.isPending ? t.settingsGit.creating : t.settingsGit.create}
        </Button>
        <Button type="button" variant="ghost" onClick={onDone}>
          {t.common.cancel}
        </Button>
      </SheetActions>
    </form>
  )
}

/** A deploy key's public half, to copy into a repository's settings. */
function PublicKey({ value }: { value: string }) {
  const t = useT()
  const [copied, setCopied] = useState(false)
  async function copy() {
    try {
      await navigator.clipboard.writeText(value)
      setCopied(true)
    } catch {
      setCopied(false)
    }
  }
  return (
    <div className="mt-2 space-y-1.5">
      <div className="flex flex-col gap-2 sm:flex-row">
        <input
          readOnly
          value={value}
          aria-label={t.settingsGit.publicKey}
          dir="ltr"
          onFocus={(e) => e.target.select()}
          className="block h-8 min-w-0 flex-1 border border-line bg-bg px-2 font-mono text-xs text-fg focus:border-accent focus:outline-none"
        />
        <Button type="button" variant="ghost" className="h-8 px-3 text-xs" onClick={copy}>
          {copied ? t.common.copied : t.common.copy}
        </Button>
      </div>
      <p className="text-xs text-muted">{t.settingsGit.deployKeyWhere}</p>
    </div>
  )
}

/** Where the panel is with the webhooks of a GitLab connection, project by project. */
function Webhooks({ source }: { source: GitSource }) {
  const t = useT()
  if (source.webhook_repos.length === 0) return source.webhooks ? <p className="mt-1 text-xs text-muted">{t.settingsGit.webhooksNone}</p> : null
  return (
    <ul className="mt-2 space-y-1 text-xs text-muted">
      {source.webhook_repos.map((r) => (
        <li key={r.repository} className="flex flex-wrap gap-x-2">
          <span dir="ltr" className="text-fg">{r.repository}</span>
          {r.error ? (
            <span className="text-danger">{r.error}</span>
          ) : r.last_delivery_at ? (
            <span title={dateTime(r.last_delivery_at)}>{t.settingsGit.webhookReports}</span>
          ) : (
            <span>{r.installed ? t.settingsGit.webhookWaiting : t.settingsGit.webhookPending}</span>
          )}
        </li>
      ))}
    </ul>
  )
}

function SourceRow({ source }: { source: GitSource }) {
  const can = useCan()
  const queryClient = useQueryClient()
  const t = useT()
  const github = source.type === 'github_app'
  const deployKey = source.type === 'deploy_key'
  const gitlab = source.type === 'gitlab'
  const [editing, setEditing] = useState(false)
  const remove = useMutation({
    mutationFn: () => api<void>(`/git-sources/${source.id}`, { method: 'DELETE' }),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: gitSourcesQuery.queryKey }),
  })
  return (
    <li className="flex flex-wrap items-center justify-between gap-x-6 gap-y-2 px-4 py-3">
      <div className={deployKey ? 'min-w-0 flex-1' : 'min-w-0'}>
        <p className="flex items-center gap-2 truncate text-sm">
          {source.name} <Badge tone="muted">{github ? 'GitHub App' : deployKey ? t.settingsGit.deployKeyBadge : 'GitLab'}</Badge>
          {source.webhooks && <Badge tone="muted">{t.settingsGit.webhooksOn}</Badge>}
        </p>
        <p className="text-xs text-muted">
          {deployKey ? t.settingsGit.anyHost : <span dir="ltr">{source.base_url.replace(/^https:\/\//, '')}</span>} ·{' '}
          <span title={dateTime(source.created_at)}>{t.settingsGit.connected(timeAgo(source.created_at))}</span>
        </p>
        {github && (
          <p className="mt-1 flex flex-wrap gap-x-4 text-xs">
            {source.install_url && (
              <a href={source.install_url} target="_blank" rel="noreferrer" className="text-accent hover:underline">
                {t.settingsGit.chooseRepos}
              </a>
            )}
            {source.app_url && (
              <a href={source.app_url} target="_blank" rel="noreferrer" className="text-muted hover:text-fg hover:underline">
                {t.settingsGit.appPage}
              </a>
            )}
          </p>
        )}
        {deployKey && source.public_key && <PublicKey value={source.public_key} />}
        {gitlab && <Webhooks source={source} />}
        {remove.error && <p className="text-xs text-danger">{remove.error.message}</p>}
        {github && can.remove && remove.isIdle && (
          <p className="mt-1 text-xs text-muted">{t.settingsGit.removeNote}</p>
        )}
      </div>
      {can.remove && (
        <span className="flex gap-2">
          {gitlab && (
            <Button variant="ghost" onClick={() => setEditing(true)}>
              {t.settingsGit.editGitLab}
            </Button>
          )}
          <ConfirmButton label={t.common.remove} confirm={t.common.yesRemove} pending={remove.isPending} onConfirm={() => remove.mutate()} />
        </span>
      )}
      {gitlab && (
        <Sheet open={editing} onOpenChange={setEditing} title={t.settingsGit.editGitLabTitle}>
          {editing && <ConnectGitLab source={source} onDone={() => setEditing(false)} />}
        </Sheet>
      )}
    </li>
  )
}

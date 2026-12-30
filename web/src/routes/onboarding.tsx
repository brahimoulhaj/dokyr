import { useMutation, useQuery, useQueryClient, useSuspenseQuery } from '@tanstack/react-query'
import { getRouteApi, useNavigate } from '@tanstack/react-router'
import { useState, type FormEvent } from 'react'
import { FirstApp } from '../components/first-app'
import { Button, ErrorNote, Field, HttpOnlyChoice } from '../components/ui'
import { api, ApiError, metaQuery, onboardingQuery, panelSettingsQuery, type PanelSettings } from '../lib/api'
import { useT } from '../lib/i18n'
import { usePageTitle } from '../lib/title'
import { CurrentDomain } from './settings'

const route = getRouteApi('/onboarding')

/**
 * The first run, after the owner is created: the panel's domain or not, then a first app.
 * Everything else that can be set up is the checklist of the Overview.
 */
export function OnboardingPage() {
  const { step } = route.useSearch()
  const { data: meta } = useSuspenseQuery(metaQuery)
  return (
    <main className="flex min-h-full justify-center p-4 md:p-8">
      <div className="w-full max-w-lg space-y-8 md:pt-12">
        <p className="font-pixel text-xl text-accent">{meta.name}</p>
        {step === 0 ? <DomainStep /> : <AppStep />}
      </div>
    </main>
  )
}

function Heading({ title, intro }: { title: string; intro: string }) {
  usePageTitle(title)
  return (
    <div>
      <h1 className="font-pixel text-base uppercase">{title}</h1>
      <p className="mt-2 text-sm text-muted">{intro}</p>
    </div>
  )
}

function DomainStep() {
  const t = useT()
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const settings = useQuery(panelSettingsQuery)
  const [typed, setTyped] = useState<string | null>(null)
  const [httpOnly, setHttpOnly] = useState(false)
  const current = settings.data?.domain ?? ''
  const domain = typed ?? current
  const next = () => navigate({ to: '/onboarding', search: { step: 1 } })
  const save = useMutation({
    mutationFn: () => api<PanelSettings>('/settings/panel', {
      method: 'PUT',
      body: { domain, acme_email: settings.data?.acme_email ?? '', tls_mode: httpOnly ? 'http_only' : 'auto', ip_access: true },
    }),
    onSuccess: (s) => {
      queryClient.setQueryData(panelSettingsQuery.queryKey, s)
      void next()
    },
    onError: (e) => {
      // 503: saved, but the proxy is down; it picks the setting up when it is back.
      if (e instanceof ApiError && e.code === 'proxy_unavailable') void queryClient.invalidateQueries({ queryKey: panelSettingsQuery.queryKey })
    },
  })
  const unchanged = domain.trim().toLowerCase() === current

  function submit(e: FormEvent) {
    e.preventDefault()
    if (unchanged) void next()
    else save.mutate()
  }

  return (
    <>
      <Heading title={t.onboarding.domainTitle} intro={t.onboarding.domainIntro} />
      <form onSubmit={submit} className="space-y-4">
        <Field label={t.settings.domain} name="panel-domain" placeholder="panel.example.com" dir="ltr" autoFocus required
          hint={t.settings.domainHint} value={domain} onChange={(e) => setTyped(e.target.value)} autoComplete="off" autoCapitalize="none" spellCheck={false} />
        {!unchanged && domain.trim() !== '' && <HttpOnlyChoice checked={httpOnly} onChange={setHttpOnly} />}
        {save.error && <ErrorNote>{save.error.message}</ErrorNote>}
        <div className="flex flex-wrap gap-2">
          <Button type="submit" disabled={save.isPending || settings.isPending}>{save.isPending ? t.common.saving : t.onboarding.next}</Button>
          <Button type="button" variant="ghost" disabled={save.isPending} onClick={next}>{t.onboarding.skip}</Button>
        </div>
      </form>
    </>
  )
}

function AppStep() {
  const t = useT()
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const settings = useQuery(panelSettingsQuery)
  const complete = async () => {
    await api<void>('/onboarding/complete', { method: 'POST' })
    await queryClient.fetchQuery({ ...onboardingQuery, staleTime: 0 }) // the app's routes ask whether this is done
  }
  const finish = useMutation({ mutationFn: complete, onSuccess: () => navigate({ to: '/' }) })
  return (
    <>
      {settings.data?.domain && (
        <div className="space-y-1 border border-line bg-surface p-4 text-sm">
          <CurrentDomain domain={settings.data.domain} httpOnly={settings.data.tls_mode === 'http_only'} />
        </div>
      )}
      <Heading title={t.onboarding.deployTitle} intro={t.onboarding.deployIntro} />
      <FirstApp before={complete}>
        <Button type="button" variant="ghost" disabled={finish.isPending} onClick={() => finish.mutate()}>{t.onboarding.goToOverview}</Button>
      </FirstApp>
      {finish.error && <ErrorNote>{finish.error.message}</ErrorNote>}
      <button type="button" className="text-xs text-muted hover:text-fg" onClick={() => navigate({ to: '/onboarding', search: { step: 0 } })}>
        {t.onboarding.back}
      </button>
    </>
  )
}

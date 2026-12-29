import { NetworkChoice, useNetwork } from '../components/network'
import { ServerPicker, nodesKey } from '../components/app-placement'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useNavigate, useParams } from '@tanstack/react-router'
import { useState, type FormEvent } from 'react'
import { NewFromCompose } from '../components/compose'
import { ContextBreadcrumb } from '../components/context-breadcrumb'
import { Fold } from '../components/fold'
import { CreateActions, NewAppLayout } from '../components/new-app-layout'
import { BuildFields, SourceFields, sourceForm, sourceInput, sourceName, type OtherSource, type SourceForm } from '../components/source'
import { NewFromTemplate } from '../components/templates'
import { ErrorNote, Field, HelpTip, PageHeader, QueryState } from '../components/ui'
import { api, appsQuery, projectQuery, projectsQuery, routesQuery, type App, type Route } from '../lib/api'
import { environmentMap, parseEnvironment } from '../lib/environment'
import { useT } from '../lib/i18n'
import { deployNew, wantsDeploy } from '../lib/new-app'
import { withToast } from '../lib/toasts'

/**
 * The page a new app is made on. What it is made from comes first and decides the rest of the
 * form: an image or a Git repository here, which need nothing else, a Compose file or a
 * template in their own components.
 */
export function NewAppPage() {
  const { projectId } = useParams({ strict: false }) as { projectId: string }
  const project = useQuery(projectQuery(projectId))
  const navigate = useNavigate()
  const t = useT()
  if (!project.data) {
    return (
      <div className="space-y-4">
        <ContextBreadcrumb projectId={projectId} />
        <QueryState loading={project.isPending} error={project.error} what={t.project.what} />
      </div>
    )
  }
  return (
    <div className="space-y-6">
      <PageHeader crumbs={<ContextBreadcrumb projectId={projectId} projectName={project.data.name} />} title={t.project.newApp} />
      <NewApp projectId={projectId} onDone={() => navigate({ to: '/projects/$projectId', params: { projectId }, search: { tab: 'apps' } })} />
    </div>
  )
}

/** onDone leaves the page without an app to open: cancelled, or several apps were created. */
function NewApp({ projectId, onDone }: { projectId: string; onDone: () => void }) {
  const queryClient = useQueryClient()
  const navigate = useNavigate()
  const network = useNetwork(projectId)
  const [runtime, setRuntime] = useState('')
  // null until typed: the name then follows the source.
  const [typed, setTyped] = useState<string | null>(null)
  const [source, setSource] = useState(sourceForm())
  const [port, setPort] = useState('') // '' = read from the image
  const [address, setAddress] = useState('')
  const [envText, setEnvText] = useState('')
  const [envError, setEnvError] = useState('')
  const [limits, setLimits] = useState({ cpu: '0', memory: '0' })
  const [other, setOther] = useState<OtherSource | null>(null)
  const t = useT()
  const apps = useQuery(appsQuery(projectId))
  const name = typed ?? sourceName(source, (apps.data ?? []).map((a) => a.name))
  const image = source.source_type === 'image'

  const create = useMutation({
    mutationFn: async ({ environment, deploy }: { environment: Record<string, string>; deploy: boolean }) => {
      const app = await api<App>(`/projects/${projectId}/apps`, {
        method: 'POST',
        body: { name, vpc: network.vpc, runtime: image ? runtime : '', port: Number(port) || 0, ...sourceInput(source), environment, cpu_limit: Number(limits.cpu) || 0, memory_limit_mb: Number(limits.memory) || 0 },
      })
      // The app exists either way; a refused address is fixed on its Routing tab.
      const routed = !address || await withToast(() => api<Route>('/routes', { method: 'POST', body: { hostname: address, app_id: app.id } }),
        { loading: t.routing.adding(address), success: t.routing.added(address), error: t.routing.addFailed }).then(() => true, () => false)
      const deployed = deploy && await deployNew([app])
      return { app, routed, deployed }
    },
    onSuccess: ({ app, routed, deployed }) => {
      queryClient.invalidateQueries({ queryKey: nodesKey })
      queryClient.invalidateQueries({ queryKey: projectsQuery.queryKey })
      queryClient.invalidateQueries({ queryKey: routesQuery.queryKey })
      navigate({ to: '/projects/$projectId/apps/$appId', params: { projectId, appId: app.id }, search: !routed ? { tab: 'routing' } : deployed ? { tab: 'deployments' } : {} })
    },
  })

  function submit(e: FormEvent) {
    e.preventDefault()
    let environment: Record<string, string>
    try { environment = environmentMap(parseEnvironment(envText)) } catch { setEnvError(t.app.environmentInvalid); return }
    setEnvError('')
    create.mutate({ environment, deploy: wantsDeploy(e) })
  }

  if (other) {
    const onSource = (v: SourceForm['source_type'] | OtherSource) => {
      if (v === 'image' || v === 'git') { setSource({ ...source, source_type: v }); setOther(null) } else setOther(v)
    }
    return other === 'template'
      ? <NewFromTemplate projectId={projectId} onDone={onDone} onSource={onSource} />
      : <NewFromCompose projectId={projectId} onDone={onDone} onSource={onSource} />
  }

  return (
    <NewAppLayout onSubmit={submit}>
      <SourceFields form={source} onChange={setSource} onOther={setOther} />
      <Field
        label={t.common.name}
        name="name"
        required
        dir="ltr"
        placeholder="web"
        pattern="[a-z0-9]([a-z0-9\-]{0,38}[a-z0-9])?"
        title={t.project.nameTitle}
        value={name}
        onChange={(e) => setTyped(e.target.value.toLowerCase())}
      />
      <Field label={`${t.routing.address} (${t.common.optional})`} name="address" dir="ltr" placeholder="shop.example.com"
        hint={t.routing.newAppHint} value={address} onChange={(e) => setAddress(e.target.value.trim())} autoComplete="off" autoCapitalize="none" spellCheck={false} />
      <Fold title={t.newApp.advanced} note={image ? t.newApp.advancedImage : t.newApp.advancedGit} force={!!envError}>
        <div className="space-y-1.5">
          <div className="flex items-center gap-1.5 text-xs text-muted">
            <label htmlFor="new-app-env">{t.app.environment}</label>
            <HelpTip label={t.app.environment}>{t.app.environmentFormat}</HelpTip>
          </div>
          <textarea id="new-app-env" dir="ltr" spellCheck={false} value={envText} onChange={(e) => { setEnvText(e.target.value); setEnvError('') }}
            className="min-h-28 w-full resize-y border border-line bg-bg p-3 font-mono text-xs text-fg placeholder:text-muted/60 focus:border-accent focus:outline-none"
            placeholder={'APP_ENV=production\nDATABASE_URL=${db.main.URL}'} />
          {envError && <ErrorNote>{envError}</ErrorNote>}
        </div>
        <Field label={t.project.containerPort} name="port" dir="ltr" type="number" min={1} max={65535} placeholder={t.app.portAuto} hint={t.app.portAutoHint} value={port} onChange={(e) => setPort(e.target.value)} />
        {!image && <BuildFields form={source} onChange={setSource} />}
        <div className="grid gap-4 sm:grid-cols-2">
          <Field label={t.app.cpuLimit} name="cpu" dir="ltr" type="number" min={0} max={256} step="0.05" hintTooltip hint={t.app.zeroUnlimited} value={limits.cpu} onChange={(e) => setLimits({ ...limits, cpu: e.target.value })} />
          <Field label={t.app.memoryLimit} name="memory" dir="ltr" type="number" min={0} step="1" hintTooltip hint={t.app.zeroUnlimited} value={limits.memory} onChange={(e) => setLimits({ ...limits, memory: e.target.value })} />
        </div>
        {image && <ServerPicker value={runtime} onChange={setRuntime} />}
        <NetworkChoice {...network.choice} />
      </Fold>
      {create.error && <ErrorNote>{create.error.message}</ErrorNote>}
      <CreateActions pending={create.isPending} onCancel={onDone} />
    </NewAppLayout>
  )
}


import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { gitBranchesQuery, gitReposQuery, gitSourcesQuery, registriesQuery, registrySettingsQuery, repositoriesQuery, type App, type BuildOptions, type GitSource, type SourceInput } from '../lib/api'
import { repoName } from '../lib/format'
import { rich, useT } from '../lib/i18n'
import { useCan } from '../lib/roles'
import { ComboField, type ComboOption } from './combobox'
import { Fold } from './fold'
import { CheckOption, cx, Field, RadioGroup } from './ui'

/** The source part of an app form, kept as strings while editing. */
export type SourceForm = {
  source_type: 'image' | 'git'
  image: string
  /** Private registry for the image; empty = a public image. */
  registry_id: string
  /** Git connection; empty = a public repository by URL. */
  git_source_id: string
  git_repository: string
  git_branch: string
  builder: Builder
  build_context: string
  dockerfile_path: string
  /** Nixpacks and Static. */
  build_command: string
  /** Static. */
  output_dir: string
  spa: boolean
  /** Buildpacks: the builder image. Static: the image the build command runs in. */
  build_image: string
}

export type Builder = 'auto' | 'dockerfile' | 'railpack' | 'nixpacks' | 'buildpacks' | 'static'

/** Whether a builder reads the Dockerfile path. */
export const usesDockerfile = (b: string) => b === 'auto' || b === 'dockerfile'

/** A builder's name as shown in the interface. */
export function builderLabel(b: string, auto: string): string {
  return { auto, dockerfile: 'Dockerfile', railpack: 'Railpack', nixpacks: 'Nixpacks', buildpacks: 'Buildpacks', static: 'Static' }[b] ?? b
}

/** The options the chosen builder reads; the others are left out, so they do not linger. */
function buildOptions(f: SourceForm): BuildOptions {
  const command = f.build_command.trim()
  switch (f.builder) {
    case 'nixpacks':
      return command ? { build_command: command } : {}
    case 'buildpacks':
      return f.build_image.trim() ? { image: f.build_image.trim() } : {}
    case 'static':
      return {
        ...(command ? { build_command: command } : {}),
        ...(f.output_dir.trim() ? { output_dir: f.output_dir.trim() } : {}),
        ...(f.spa ? { spa: true } : {}),
        ...(command && f.build_image.trim() ? { image: f.build_image.trim() } : {}),
      }
    default:
      return {}
  }
}

export function sourceForm(app?: App): SourceForm {
  return {
    source_type: app?.source_type ?? 'image',
    image: app?.image ?? '',
    registry_id: app?.registry_id ?? '',
    git_source_id: app?.git_source_id ?? '',
    git_repository: app?.git_repository ?? '',
    git_branch: app?.git_branch || 'main',
    builder: (app?.builder as SourceForm['builder']) || 'auto',
    build_context: app?.build_context ?? '',
    dockerfile_path: app?.dockerfile_path || 'Dockerfile',
    build_command: app?.build_options?.build_command ?? '',
    output_dir: app?.build_options?.output_dir ?? '',
    spa: app?.build_options?.spa ?? false,
    build_image: app?.build_options?.image ?? '',
  }
}

/** The request fields for the chosen source; the other source's fields are left out. */
export function sourceInput(f: SourceForm): SourceInput {
  if (f.source_type === 'image') return { source_type: 'image', image: f.image.trim(), registry_id: f.registry_id }
  return {
    source_type: 'git',
    git_source_id: f.git_source_id,
    git_repository: f.git_repository.trim(),
    git_branch: f.git_branch.trim(),
    builder: f.builder,
    build_context: f.build_context.trim(),
    dockerfile_path: f.dockerfile_path.trim(),
    build_options: buildOptions(f),
  }
}

/** A name for an app made from this source, free in its project: the last part of the image or
 *  of the repository. '' while the source does not say. */
export function sourceName(f: SourceForm, taken: string[]): string {
  const path = f.source_type === 'image'
    ? f.image.trim().split('@')[0].replace(/:[^/:]*$/, '')
    : (/^(?:[a-z]+:\/\/)?[^/:]+(?::\d+)?[/:](.+)$/i.exec(f.git_repository.trim())?.[1] ?? '').replace(/\/+$/, '').replace(/\.git$/i, '')
  const base = (path.split('/').pop() ?? '').toLowerCase().replace(/[^a-z0-9]+/g, '-').slice(0, 36).replace(/^-+|-+$/g, '')
  if (!base || !taken.includes(base)) return base
  let n = 2
  while (taken.includes(`${base}-${n}`)) n++
  return `${base}-${n}`
}

/** Whether the form differs from the app's saved source. */
export function sourceChanged(f: SourceForm, app: App): boolean {
  return JSON.stringify(sourceInput(sourceForm(app))) !== JSON.stringify(sourceInput(f))
}

const sourceKind = { github_app: 'GitHub', gitlab: 'GitLab', deploy_key: 'SSH' } as const
const sourceLabel = (s: GitSource) => `${sourceKind[s.type]} · ${s.name}`

/** What a new app can be made from, beyond the two sources an app keeps. */
export type OtherSource = 'compose' | 'template'

/** The source picker: an image, a Git repository and, where a new app is made, a Compose file or a template. */
export function SourceToggle({ value, onChange, withOthers }: { value: SourceForm['source_type'] | OtherSource; onChange: (v: SourceForm['source_type'] | OtherSource) => void; withOthers?: boolean }) {
  const t = useT()
  const choices: { value: SourceForm['source_type'] | OtherSource; label: string }[] = [
    { value: 'image', label: t.source.image },
    { value: 'git', label: t.source.gitRepository },
    ...(withOthers ? [{ value: 'compose' as const, label: t.compose.compose }, { value: 'template' as const, label: t.templates.template }] : []),
  ]
  return (
    <RadioGroup label={t.source.source} className="inline-flex max-w-full overflow-x-auto border border-line">
      {choices.map((c) => (
        <button
          key={c.value}
          type="button"
          role="radio"
          aria-checked={value === c.value}
          onClick={() => onChange(c.value)}
          className={cx(
            'h-8 shrink-0 px-3 text-sm whitespace-nowrap transition-colors',
            value === c.value ? 'bg-accent text-accent-fg' : 'text-muted hover:text-fg',
          )}
        >
          {c.label}
        </button>
      ))}
    </RadioGroup>
  )
}

/** Image or Git repository, and the fields of the chosen one. onOther adds the Compose and
 *  template choices of a new app, whose form shows BuildFields itself. */
export function SourceFields({ form, onChange, onOther }: { form: SourceForm; onChange: (f: SourceForm) => void; onOther?: (v: OtherSource) => void }) {
  const t = useT()
  return (
    <div className="space-y-4">
      <SourceToggle value={form.source_type} withOthers={!!onOther}
        onChange={(v) => (v === 'image' || v === 'git' ? onChange({ ...form, source_type: v }) : onOther?.(v))} />
      {form.source_type === 'image' ? (
        <ImageFields form={form} onChange={onChange} />
      ) : (
        <GitFields form={form} onChange={onChange} />
      )}
      {!onOther && form.source_type === 'git' && (
        <Fold title={t.source.build} note={builderLabel(form.builder, t.source.builderAuto)}>
          <BuildFields form={form} onChange={onChange} />
        </Fold>
      )}
    </div>
  )
}

const BUILTIN = '__builtin'

/** The image, and the registry it is pulled from when it is private. */
function ImageFields({ form, onChange }: { form: SourceForm; onChange: (f: SourceForm) => void }) {
  const t = useT()
  const registries = useQuery(registriesQuery)
  const chosen = registries.data?.find((r) => r.id === form.registry_id)
  // The built-in registry, when on: pulled with the panel's own account, no registry_id.
  const { limited } = useCan()
  const builtin = useQuery({ ...registrySettingsQuery, enabled: !limited, retry: false })
  const domain = builtin.data?.enabled ? builtin.data.domain : ''
  const onBuiltin = domain !== '' && form.registry_id === '' && form.image.startsWith(domain + '/')
  const repos = useQuery({ ...repositoriesQuery, enabled: onBuiltin })
  const options: ComboOption[] = [
    { value: '', label: t.source.publicImage },
    ...(domain ? [{ value: BUILTIN, label: t.source.builtinRegistry(domain) }] : []),
    ...(registries.data ?? []).map((r) => ({ value: r.id, label: `${r.name} · ${r.username}@${r.server}` })),
  ]
  const pushed: ComboOption[] = (repos.data ?? []).flatMap((r) => r.tags.map((tag) => ({ value: `${domain}/${r.name}:${tag.name}`, label: `${r.name}:${tag.name}` })))
  if (form.registry_id && !options.some((o) => o.value === form.registry_id)) {
    options.push({ value: form.registry_id, label: t.source.registryAccess })
  }
  // Without a registry there is nothing to choose: only the way to add one.
  const choice = options.length > 1
  const hint = rich(t.source.registryHint, {
    a: (c) => (
      <Link to="/registry" className="text-accent hover:underline">
        {c}
      </Link>
    ),
  })
  // Docker Hub images carry no host; others start with it.
  const placeholder = chosen && chosen.server !== 'docker.io' ? `${chosen.server}/org/app:1.0` : 'nginx:1.27'
  return (
    <>
      {choice && <ComboField
        label={t.source.registryAccess}
        name="registry_id"
        options={options}
        value={onBuiltin ? BUILTIN : form.registry_id}
        onChange={(id) =>
          id === BUILTIN
            ? onChange({ ...form, registry_id: '', image: form.image.startsWith(domain + '/') ? form.image : domain + '/' })
            : onChange({ ...form, registry_id: id })
        }
        hint={hint}
      />}
      {onBuiltin && pushed.length > 0 && (
        <ComboField
          label={t.source.builtinPick}
          name="builtin_image"
          options={pushed}
          value={pushed.some((o) => o.value === form.image) ? form.image : ''}
          onChange={(image) => onChange({ ...form, image })}
          hint={t.source.builtinHint}
        />
      )}
      <Field
        label={t.source.image}
        name="image"
        required
        dir="ltr"
        placeholder={placeholder}
        hintTooltip
        hint={chosen && chosen.server !== 'docker.io' ? t.source.imageOnRegistry(chosen.server) : t.source.imageHint}
        value={form.image}
        onChange={(e) => onChange({ ...form, image: e.target.value })}
      />
      {!choice && registries.isSuccess && <p className="text-xs text-muted">{hint}</p>}
    </>
  )
}

function GitFields({ form, onChange }: { form: SourceForm; onChange: (f: SourceForm) => void }) {
  const set = (key: keyof SourceForm) => (e: { target: { value: string } }) => onChange({ ...form, [key]: e.target.value })
  const t = useT()
  const sources = useQuery(gitSourcesQuery)
  const connected = form.git_source_id !== ''
  // A deploy key lists nothing: the repository is typed as an SSH URL.
  const deployKey = sources.data?.find((x) => x.id === form.git_source_id)?.type === 'deploy_key'
  const accessOptions: ComboOption[] = [
    { value: '', label: t.source.publicByUrl },
    ...(sources.data ?? []).map((x) => ({ value: x.id, label: sourceLabel(x) })),
  ]
  // The app's connection, while the list is loading or if it could not be loaded.
  if (connected && !accessOptions.some((o) => o.value === form.git_source_id)) {
    accessOptions.push({ value: form.git_source_id, label: t.source.gitConnection })
  }

  // Without a connection there is nothing to choose: only the way to make one.
  const choice = accessOptions.length > 1
  const hint = rich(t.source.accessHint, {
    a: (c) => (
      <Link to="/git" className="text-accent hover:underline">
        {c}
      </Link>
    ),
  })

  return (
    <>
      {choice && <ComboField
        label={t.source.repositoryAccess}
        name="git_source_id"
        options={accessOptions}
        value={form.git_source_id}
        onChange={(id) => id !== form.git_source_id && onChange({ ...form, git_source_id: id, git_repository: '', git_branch: 'main' })}
        searchPlaceholder={t.source.searchConnections}
        hint={hint}
      />}

      {deployKey ? (
        <div className="grid gap-4 sm:grid-cols-[2fr_1fr]">
          <Field
            label={t.source.sshUrl}
            name="git_repository"
            required
            dir="ltr"
            pattern="(ssh://)?[A-Za-z0-9._\-]+@.+"
            placeholder="git@github.com:org/app.git"
            hintTooltip
            hint={t.source.sshUrlHint}
            value={form.git_repository}
            onChange={set('git_repository')}
            autoComplete="off"
            spellCheck={false}
          />
          <Field label={t.source.branch} name="git_branch" required dir="ltr" placeholder="main" value={form.git_branch} onChange={set('git_branch')} />
        </div>
      ) : connected ? (
        <ConnectedRepo form={form} onChange={onChange} />
      ) : (
        <div className="grid gap-4 sm:grid-cols-[2fr_1fr]">
          <Field
            label={t.source.repositoryUrl}
            name="git_repository"
            type="url"
            required
            dir="ltr"
            pattern="https://.+"
            title={t.source.urlTitle}
            placeholder="https://github.com/org/app.git"
            value={form.git_repository}
            onChange={set('git_repository')}
          />
          <Field label={t.source.branch} name="git_branch" required dir="ltr" placeholder="main" value={form.git_branch} onChange={set('git_branch')} />
        </div>
      )}
      {!choice && sources.isSuccess && <p className="text-xs text-muted">{hint}</p>}
    </>
  )
}

/** How a Git app is built. Every field has a default that suits most repositories. */
export function BuildFields({ form, onChange }: { form: SourceForm; onChange: (f: SourceForm) => void }) {
  const set = (key: keyof SourceForm) => (e: { target: { value: string } }) => onChange({ ...form, [key]: e.target.value })
  const t = useT()
  const can = useCan()
  return (
    <>
      <ComboField
        label={t.source.builder}
        name="builder"
        options={[
          { value: 'auto', label: t.source.builderAuto, note: t.source.builderAutoNote },
          { value: 'dockerfile', label: 'Dockerfile' },
          { value: 'railpack', label: 'Railpack', note: t.source.builderRailpackNote },
          { value: 'nixpacks', label: 'Nixpacks', note: t.source.builderNixpacksNote },
          { value: 'buildpacks', label: 'Buildpacks', note: t.source.builderBuildpacksNote },
          { value: 'static', label: 'Static', note: t.source.builderStaticNote },
        ]}
        value={form.builder}
        // The builder image of Buildpacks is for owners and admins to set. A value carried over
        // from another builder (Static uses the field for its build image) would be sent as a
        // Buildpacks image and refused, so a maintainer starts it empty: the default builder.
        onChange={(b) => onChange({ ...form, builder: b as SourceForm['builder'], build_image: b === 'buildpacks' && !can.admin ? '' : form.build_image })}
        hint={t.source.builderHint}
      />

      <div className="grid gap-4 sm:grid-cols-2">
        <Field
          label={t.source.buildContext}
          name="build_context"
          dir="ltr"
          placeholder="."
          hintTooltip hint={t.source.buildContextHint}
          value={form.build_context}
          onChange={set('build_context')}
        />
        {usesDockerfile(form.builder) && (
          <Field
            label="Dockerfile"
            name="dockerfile_path"
            required
            dir="ltr"
            placeholder="Dockerfile"
            hintTooltip hint={t.source.dockerfileHint}
            value={form.dockerfile_path}
            onChange={set('dockerfile_path')}
          />
        )}
        {form.builder === 'static' && (
          <Field
            label={t.source.outputDir}
            name="output_dir"
            dir="ltr"
            placeholder="dist"
            hintTooltip hint={t.source.outputDirHint}
            value={form.output_dir}
            onChange={set('output_dir')}
          />
        )}
        {form.builder === 'buildpacks' && (
          <Field
            label={t.source.builderImage}
            name="build_image"
            dir="ltr"
            placeholder="heroku/builder:24"
            hintTooltip hint={can.admin ? t.source.builderImageHint : t.common.adminOnly}
            readOnly={!can.admin}
            value={form.build_image}
            onChange={set('build_image')}
            autoComplete="off"
            spellCheck={false}
          />
        )}
      </div>
      {(form.builder === 'nixpacks' || form.builder === 'static') && (
        <Field
          label={t.source.buildCommand}
          name="build_command"
          dir="ltr"
          placeholder={form.builder === 'static' ? 'npm ci && npm run build' : 'npm run build'}
          hintTooltip hint={form.builder === 'static' ? t.source.staticBuildCommandHint : t.source.buildCommandHint}
          value={form.build_command}
          onChange={set('build_command')}
          autoComplete="off"
          spellCheck={false}
        />
      )}
      {form.builder === 'static' && form.build_command.trim() !== '' && (
        <Field
          label={t.source.buildImage}
          name="build_image"
          dir="ltr"
          placeholder="node:22-alpine"
          hintTooltip hint={t.source.buildImageHint}
          value={form.build_image}
          onChange={set('build_image')}
          autoComplete="off"
          spellCheck={false}
        />
      )}
      {form.builder === 'static' && (
        <CheckOption checked={form.spa} onChange={(spa) => onChange({ ...form, spa })} label={t.source.spa} hint={t.source.spaHint} />
      )}
    </>
  )
}

/** Repository and branch pickers for a Git connection. */
function ConnectedRepo({ form, onChange }: { form: SourceForm; onChange: (f: SourceForm) => void }) {
  const t = useT()
  const can = useCan()
  const repos = useQuery({ ...gitReposQuery(form.git_source_id), enabled: can.write })
  const selected = repos.data?.find((r) => r.clone_url === form.git_repository)
  const branches = useQuery({ ...gitBranchesQuery(form.git_source_id, selected?.full_name ?? ''), enabled: !!selected })
  // The saved values stay selectable when the lists do not (or no longer) hold them.
  const repoMissing = form.git_repository !== '' && !selected
  const branchMissing = form.git_branch !== '' && !!branches.data && !branches.data.includes(form.git_branch)

  const repoOptions: ComboOption[] = (repos.data ?? []).map((r) => ({
    value: r.clone_url,
    label: r.full_name,
    note: r.private ? undefined : t.source.public,
  }))
  if (repoMissing) repoOptions.unshift({ value: form.git_repository, label: repoName(form.git_repository) })
  const branchOptions: ComboOption[] = (branches.data ?? []).map((b) => ({ value: b, label: b }))
  if (branchMissing) branchOptions.unshift({ value: form.git_branch, label: form.git_branch })

  function pickRepo(cloneUrl: string) {
    if (cloneUrl === form.git_repository) return
    const r = repos.data?.find((x) => x.clone_url === cloneUrl)
    onChange({ ...form, git_repository: cloneUrl, git_branch: r?.default_branch || 'main' })
  }

  return (
    <div className="grid gap-4 sm:grid-cols-[2fr_1fr]">
      <ComboField
        label={t.source.repository}
        name="git_repository"
        required
        options={repoOptions}
        value={form.git_repository}
        onChange={pickRepo}
        placeholder={repos.isPending ? t.source.loadingRepositories : t.source.chooseRepository}
        searchPlaceholder={t.source.searchRepositories}
        empty={t.source.noRepositoryMatches}
        disabled={repos.isPending}
        hint={
          repos.error ? (
            <span className="text-danger">{repos.error.message}</span>
          ) : repos.data?.length === 0 ? (
            rich(t.source.noRepositories, { a: (c) => <Link to="/git" className="text-accent hover:underline">{c}</Link> })
          ) : undefined
        }
      />
      {branches.data ? (
        <ComboField
          label={t.source.branch}
          name="git_branch"
          required
          options={branchOptions}
          value={form.git_branch}
          onChange={(b) => onChange({ ...form, git_branch: b })}
          placeholder={t.source.chooseBranch}
          searchPlaceholder={t.source.searchBranches}
          empty={t.source.noBranchMatches}
        />
      ) : (
        <Field
          label={t.source.branch}
          name="git_branch"
          required
          dir="ltr"
          placeholder="main"
          hint={branches.error ? branches.error.message : undefined}
          value={form.git_branch}
          onChange={(e) => onChange({ ...form, git_branch: e.target.value })}
        />
      )}
    </div>
  )
}

import { Head, Link, router, useForm } from '@inertiajs/react';
import { useQueryClient } from '@tanstack/react-query';
import { type FormEvent, type ReactNode, useState } from 'react';

import { nodesKey, ServerPicker } from '@/components/app-placement';
import { VpcChoice } from '@/components/vpc';
import { CompactCombo, type ComboOption } from '@/components/combobox';
import { NewFromCompose } from '@/components/compose';
import { FormActions, NameList, NewAppLayout, SummaryRows } from '@/components/new-app-layout';
import {
    builderLabel,
    SourceFields,
    sourceForm,
    sourceInput,
    usesDockerfile,
    type GitConnection,
    type OtherSource,
    type Registry,
    type SourceForm,
} from '@/components/source';
import { NewFromTemplate, type Template } from '@/components/templates';
import { Button, ErrorNote, Field, HelpTip, PageHeader } from '@/components/ui';
import { environmentMap, parseEnvironment } from '@/lib/environment';
import { useT } from '@/lib/i18n';

import AppLayout from '@/layouts/AppLayout';

type Props = {
    project: { id: string; name: string };
    projects: { id: string; name: string; app_count: number }[];
    registries: Registry[];
    git_sources: GitConnection[];
    builtin_registry: string;
    templates: Template[];
};

export default function AppCreate({ project, projects, registries, git_sources, builtin_registry, templates }: Props) {
    const t = useT();
    const [other, setOther] = useState<OtherSource | null>(null);
    const [source, setSource] = useState(() => {
        // Coming from the Git page: a repository picked there fills the form.
        const params = new URL(window.location.href).searchParams;
        const connection = git_sources.find((g) => g.id === params.get('git_source_id'));
        const repo = connection ? (params.get('git_repo') ?? '') : '';
        return repo
            ? sourceForm({
                  source_type: 'git',
                  git_source_id: connection!.id,
                  git_repository: repo,
                  git_branch: params.get('git_branch') || 'main',
              })
            : sourceForm();
    });

    const leave = () => router.visit(`/projects/${project.id}`);
    const onSource = (v: SourceForm['source_type'] | OtherSource) => {
        if (v === 'image' || v === 'git') {
            setSource({ ...source, source_type: v });
            setOther(null);
        } else {
            setOther(v);
        }
    };
    const projectOptions: ComboOption[] = projects.map((p) => ({
        value: p.id,
        label: p.name,
        note: t.project.appCount(p.app_count),
    }));

    return (
        <div className="space-y-6">
            <Head title={t.project.newApp} />
            <PageHeader
                crumbs={
                    <nav aria-label={t.shell.projects} className="flex min-w-0 items-center gap-1 text-xs text-muted">
                        <Link href="/projects" className="shrink-0 hover:text-fg">
                            {t.shell.projects}
                        </Link>
                        <span aria-hidden className="text-line-strong">
                            /
                        </span>
                        <CompactCombo
                            label={t.app.project}
                            options={projectOptions}
                            value={project.id}
                            onChange={(id) => router.visit(`/projects/${id}`)}
                        />
                    </nav>
                }
                title={t.project.newApp}
            />
            {other === 'template' ? (
                <NewFromTemplate projectId={project.id} templates={templates} onDone={leave} onSource={onSource} />
            ) : other === 'compose' ? (
                <NewFromCompose projectId={project.id} onDone={leave} onSource={onSource} />
            ) : (
                <NewApp
                    project={project}
                    source={source}
                    setSource={setSource}
                    setOther={setOther}
                    registries={registries}
                    gitSources={git_sources}
                    builtinRegistry={builtin_registry}
                    onDone={leave}
                />
            )}
        </div>
    );
}

/** The image or Git repository form: the fields on one side, a summary of what it will create on the other. */
function NewApp({
    project,
    source,
    setSource,
    setOther,
    registries,
    gitSources,
    builtinRegistry,
    onDone,
}: {
    project: { id: string };
    source: SourceForm;
    setSource: (s: SourceForm) => void;
    setOther: (o: OtherSource) => void;
    registries: Registry[];
    gitSources: GitConnection[];
    builtinRegistry: string;
    onDone: () => void;
}) {
    const t = useT();
    const [name, setName] = useState(() => {
        const repo =
            source.git_repository
                .split('/')
                .pop()
                ?.replace(/\.git$/, '') ?? '';
        return source.source_type === 'git' ? repo.toLowerCase().slice(0, 40) : '';
    });
    const queryClient = useQueryClient();
    const [vpc, setVpc] = useState<string | null>(null);
    const [runtime, setRuntime] = useState('');
    const [port, setPort] = useState('80');
    const [address, setAddress] = useState('');
    const [envText, setEnvText] = useState('');
    const [envError, setEnvError] = useState('');
    const [limits, setLimits] = useState({ cpu: '0', memory: '0' });
    const form = useForm({});

    function submit(e: FormEvent) {
        e.preventDefault();
        let environment: Record<string, string>;
        try {
            environment = environmentMap(parseEnvironment(envText));
        } catch {
            setEnvError(t.app.environmentInvalid);
            return;
        }
        setEnvError('');
        form.transform(() => ({
            name,
            vpc: vpc ?? '',
            runtime: source.source_type === 'image' ? runtime : '',
            port: Number(port),
            ...sourceInput(source),
            environment,
            address,
            cpu_limit: Number(limits.cpu) || 0,
            memory_mb: Number(limits.memory) || 0,
        }));
        form.post(`/projects/${project.id}/apps`, {
            onSuccess: () => void queryClient.invalidateQueries({ queryKey: nodesKey }),
        });
    }

    // What the form says so far, for the summary card. Variable values stay out of it.
    let variables: string[] | null;
    try {
        variables = Object.keys(environmentMap(parseEnvironment(envText)));
    } catch {
        variables = null;
    }
    const image = source.source_type === 'image';
    const rows = [
        { label: t.common.name, value: name, ltr: true },
        { label: t.source.source, value: image ? t.source.image : t.source.gitRepository },
        ...(image
            ? [
                  { label: t.source.image, value: source.image.trim(), ltr: true },
                  {
                      label: t.source.registryAccess,
                      value: registries.find((r) => r.id === source.registry_id)?.name ?? t.source.publicImage,
                  },
              ]
            : [
                  { label: t.source.repositoryUrl, value: source.git_repository.trim(), ltr: true },
                  { label: t.source.branch, value: source.git_branch.trim(), ltr: true },
                  {
                      label: t.source.repositoryAccess,
                      value: gitSources.find((g) => g.id === source.git_source_id)?.name ?? t.source.publicByUrl,
                  },
                  { label: t.source.builder, value: builderLabel(source.builder, t.source.builderAuto) },
                  ...(source.build_context.trim()
                      ? [{ label: t.source.buildContext, value: source.build_context.trim(), ltr: true }]
                      : []),
                  ...(usesDockerfile(source.builder)
                      ? [{ label: 'Dockerfile', value: source.dockerfile_path.trim(), ltr: true }]
                      : []),
                  ...((source.builder === 'nixpacks' || source.builder === 'static') && source.build_command.trim()
                      ? [{ label: t.source.buildCommand, value: source.build_command.trim(), ltr: true }]
                      : []),
                  ...(source.builder === 'static'
                      ? [{ label: t.source.outputDir, value: source.output_dir.trim() || '.', ltr: true }]
                      : []),
                  ...(source.builder === 'buildpacks'
                      ? [
                            {
                                label: t.source.builderImage,
                                value: source.build_image.trim() || 'heroku/builder:24',
                                ltr: true,
                            },
                        ]
                      : []),
              ]),
        { label: t.project.containerPort, value: port, ltr: true },
        ...(address ? [{ label: t.routing.address, value: address, ltr: true }] : []),
        {
            label: t.app.environment,
            value:
                variables === null ? (
                    <span className="text-danger">{t.app.environmentInvalid}</span>
                ) : variables.length === 0 ? (
                    t.newApp.none
                ) : (
                    <NameList names={variables} />
                ),
        },
        {
            label: t.app.settingsSections.resources,
            value: `${Number(limits.cpu) > 0 ? t.app.cpuValue(Number(limits.cpu)) : t.app.cpuUnlimited} · ${Number(limits.memory) > 0 ? t.app.memoryValue(Number(limits.memory)) : t.app.memoryUnlimited}`,
        },
    ];

    const error = Object.values(form.errors as Record<string, string>)[0];

    return (
        <NewAppLayout onSubmit={submit} summary={<SummaryRows rows={rows} />}>
            <div className="grid gap-4 sm:grid-cols-[2fr_1fr]">
                <Field
                    label={t.common.name}
                    name="name"
                    required
                    autoFocus
                    dir="ltr"
                    placeholder="web"
                    pattern="[a-z0-9]([a-z0-9\-]{0,38}[a-z0-9])?"
                    title={t.project.nameTitle}
                    value={name}
                    onChange={(e) => setName(e.target.value.toLowerCase())}
                />
                <Field
                    label={t.project.containerPort}
                    name="port"
                    type="number"
                    required
                    min={1}
                    max={65535}
                    value={port}
                    onChange={(e) => setPort(e.target.value)}
                />
            </div>
            <VpcChoice value={vpc} onChange={setVpc} />
            <SourceFields
                form={source}
                onChange={setSource}
                onOther={setOther}
                context={{ registries, gitSources, builtinRegistry }}
            />
            {image && <ServerPicker value={runtime} onChange={setRuntime} />}
            <Field
                label={`${t.routing.address} (${t.common.optional})`}
                name="address"
                dir="ltr"
                placeholder="shop.example.com"
                hint={t.routing.newAppHint}
                value={address}
                onChange={(e) => setAddress(e.target.value.trim())}
                autoComplete="off"
                autoCapitalize="none"
                spellCheck={false}
            />
            <Optional title={t.app.environment} open={!!envError}>
                <div className="space-y-1.5 border-t border-line p-3">
                    <div className="flex items-center gap-1.5 text-xs text-muted">
                        <label htmlFor="new-app-env" dir="ltr">
                            .env
                        </label>
                        <HelpTip label={t.app.environment}>{t.app.environmentFormat}</HelpTip>
                    </div>
                    <textarea
                        id="new-app-env"
                        dir="ltr"
                        spellCheck={false}
                        value={envText}
                        onChange={(e) => {
                            setEnvText(e.target.value);
                            setEnvError('');
                        }}
                        className="min-h-32 w-full resize-y border border-line bg-bg p-3 font-mono text-xs text-fg placeholder:text-muted/60 focus:border-accent focus:outline-none"
                        placeholder={'APP_ENV=production\nDATABASE_URL=${db.main.URL}'}
                    />
                    {envError && <ErrorNote>{envError}</ErrorNote>}
                </div>
            </Optional>
            <Optional title={t.app.settingsSections.resources}>
                <div className="grid gap-4 border-t border-line p-3 sm:grid-cols-2">
                    <Field
                        label={t.app.cpuLimit}
                        name="cpu"
                        dir="ltr"
                        type="number"
                        min={0}
                        max={256}
                        step="0.05"
                        hintTooltip
                        hint={t.app.zeroUnlimited}
                        value={limits.cpu}
                        onChange={(e) => setLimits({ ...limits, cpu: e.target.value })}
                    />
                    <Field
                        label={t.app.memoryLimit}
                        name="memory"
                        dir="ltr"
                        type="number"
                        min={0}
                        step="1"
                        hintTooltip
                        hint={t.app.zeroUnlimited}
                        value={limits.memory}
                        onChange={(e) => setLimits({ ...limits, memory: e.target.value })}
                    />
                </div>
            </Optional>
            {error && <ErrorNote>{error}</ErrorNote>}
            <FormActions>
                <Button type="submit" disabled={form.processing}>
                    {form.processing ? t.common.creating : t.project.createApp}
                </Button>
                <Button type="button" variant="ghost" onClick={onDone}>
                    {t.common.cancel}
                </Button>
            </FormActions>
        </NewAppLayout>
    );
}

/** A collapsed section of optional settings. */
function Optional({ title, open, children }: { title: string; open?: boolean; children: ReactNode }) {
    const t = useT();
    return (
        <details className="group border border-line" open={open || undefined}>
            <summary className="flex cursor-pointer items-center justify-between px-3 py-2.5 text-sm text-muted hover:text-fg">
                <span>
                    {title} <span className="text-xs">({t.common.optional})</span>
                </span>
                <span aria-hidden className="text-xs transition-transform group-open:rotate-90">
                    ›
                </span>
            </summary>
            {children}
        </details>
    );
}

AppCreate.layout = (page: ReactNode) => <AppLayout>{page}</AppLayout>;

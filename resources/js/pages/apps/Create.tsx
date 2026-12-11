import { Head, Link, useForm } from '@inertiajs/react';
import { type FormEvent, type ReactNode, useMemo, useState } from 'react';

import { Badge, Button, cx, ErrorNote, Field, PageHeader, Panel } from '@legacy/components/ui';
import { useT } from '@legacy/lib/i18n';

import AppLayout from '@/layouts/AppLayout';

type TemplateItem = {
    id: string;
    name: string;
    category: string;
    summary: string;
    image: string;
    port: number;
    has_db: boolean;
};

type Props = {
    project: { id: string; name: string };
    registries: { id: string; name: string; host: string }[];
    git_sources: { id: string; name: string; provider: string }[];
    templates: TemplateItem[];
};

type SourceTab = 'image' | 'git' | 'template';

export default function AppCreate({ project, registries, git_sources, templates }: Props) {
    const t = useT();
    const [tab, setTab] = useState<SourceTab>('image');
    const [tplSearch, setTplSearch] = useState('');
    const form = useForm({
        name: '',
        source_type: 'image' as SourceTab,
        template: '',
        image: '',
        registry_id: '',
        git_repo: '',
        git_branch: 'main',
        git_source_id: '',
        port: 80,
        cpu_limit: 0,
        memory_mb: 0,
    });

    const filteredTemplates = useMemo(() => {
        const needle = tplSearch.trim().toLowerCase();
        if (!needle) return templates;
        return templates.filter((tpl) => `${tpl.name} ${tpl.category} ${tpl.summary}`.toLowerCase().includes(needle));
    }, [templates, tplSearch]);

    function switchTab(next: SourceTab) {
        setTab(next);
        form.setData('source_type', next);
    }

    function pickTemplate(tpl: TemplateItem) {
        form.setData({
            ...form.data,
            source_type: 'template',
            template: tpl.id,
            name: form.data.name || tpl.id,
            port: tpl.port,
        });
    }

    function submit(e: FormEvent) {
        e.preventDefault();
        form.post(`/projects/${project.id}/apps`);
    }

    const error =
        form.errors.name ?? form.errors.image ?? form.errors.git_repo ?? form.errors.template ?? form.errors.port;

    return (
        <div className="max-w-3xl space-y-6">
            <Head title={t.project.newApp} />
            <PageHeader
                crumbs={
                    <nav className="flex items-center gap-1.5 text-xs text-muted">
                        <Link href="/projects" className="hover:text-fg">
                            {t.projects.title}
                        </Link>
                        <span aria-hidden>/</span>
                        <Link href={`/projects/${project.id}`} className="hover:text-fg">
                            {project.name}
                        </Link>
                        <span aria-hidden>/</span>
                        <span className="text-fg">{t.project.newApp}</span>
                    </nav>
                }
                title={t.project.newApp}
            />

            <div className="flex gap-1 border-b border-line">
                {(
                    [
                        ['image', 'Docker image'],
                        ['git', 'Git repository'],
                        ['template', `Templates (${templates.length})`],
                    ] as const
                ).map(([id, label]) => (
                    <button
                        key={id}
                        type="button"
                        onClick={() => switchTab(id)}
                        className={cx(
                            'border-b-2 px-3 py-1.5 text-sm',
                            tab === id ? 'border-accent text-fg' : 'border-transparent text-muted hover:text-fg',
                        )}
                    >
                        {label}
                    </button>
                ))}
            </div>

            <Panel>
                <form onSubmit={submit} className="space-y-4 p-5">
                    {tab === 'template' && (
                        <div className="space-y-3">
                            <Field
                                label={t.command.search}
                                name="tpl_search"
                                value={tplSearch}
                                onChange={(e) => setTplSearch(e.target.value)}
                            />
                            <div className="grid max-h-64 gap-2 overflow-y-auto sm:grid-cols-2">
                                {filteredTemplates.map((tpl) => {
                                    const active = form.data.template === tpl.id;
                                    return (
                                        <button
                                            key={tpl.id}
                                            type="button"
                                            onClick={() => pickTemplate(tpl)}
                                            className={cx(
                                                'border p-3 text-start text-xs hover:bg-raised',
                                                active ? 'border-accent bg-raised' : 'border-line',
                                            )}
                                        >
                                            <div className="flex items-center justify-between gap-2">
                                                <span className="font-medium text-fg">{tpl.name}</span>
                                                <Badge tone="muted">{tpl.category}</Badge>
                                            </div>
                                            <p className="mt-1 line-clamp-2 text-muted">{tpl.summary}</p>
                                        </button>
                                    );
                                })}
                            </div>
                        </div>
                    )}

                    <Field
                        label={t.common.name}
                        name="name"
                        required
                        maxLength={64}
                        value={form.data.name}
                        onChange={(e) => form.setData('name', e.target.value)}
                    />

                    {tab === 'image' && (
                        <>
                            <Field
                                label="Image"
                                name="image"
                                dir="ltr"
                                required
                                placeholder="nginx:alpine"
                                value={form.data.image}
                                onChange={(e) => form.setData('image', e.target.value)}
                            />
                            {registries.length > 0 && (
                                <label className="block space-y-1 text-xs text-muted">
                                    <span>{t.shell.registry}</span>
                                    <select
                                        value={form.data.registry_id}
                                        onChange={(e) => form.setData('registry_id', e.target.value)}
                                        className="block h-9 w-full border border-line bg-bg px-3 text-sm text-fg"
                                    >
                                        <option value="">Public</option>
                                        {registries.map((reg) => (
                                            <option key={reg.id} value={reg.id}>
                                                {reg.name} ({reg.host})
                                            </option>
                                        ))}
                                    </select>
                                </label>
                            )}
                        </>
                    )}

                    {tab === 'git' && (
                        <>
                            <Field
                                label="Repository URL"
                                name="git_repo"
                                dir="ltr"
                                required
                                placeholder="https://github.com/org/repo"
                                value={form.data.git_repo}
                                onChange={(e) => form.setData('git_repo', e.target.value)}
                            />
                            <Field
                                label="Branch"
                                name="git_branch"
                                dir="ltr"
                                value={form.data.git_branch}
                                onChange={(e) => form.setData('git_branch', e.target.value)}
                            />
                            {git_sources.length > 0 && (
                                <label className="block space-y-1 text-xs text-muted">
                                    <span>{t.settingsGit.title}</span>
                                    <select
                                        value={form.data.git_source_id}
                                        onChange={(e) => form.setData('git_source_id', e.target.value)}
                                        className="block h-9 w-full border border-line bg-bg px-3 text-sm text-fg"
                                    >
                                        <option value="">Public repository</option>
                                        {git_sources.map((g) => (
                                            <option key={g.id} value={g.id}>
                                                {g.name} ({g.provider})
                                            </option>
                                        ))}
                                    </select>
                                </label>
                            )}
                        </>
                    )}

                    {tab !== 'template' && (
                        <Field
                            label="Port"
                            name="port"
                            dir="ltr"
                            type="number"
                            min={0}
                            max={65535}
                            value={String(form.data.port)}
                            onChange={(e) => form.setData('port', Number(e.target.value) || 0)}
                        />
                    )}

                    {error && <ErrorNote>{error}</ErrorNote>}

                    <div className="flex gap-2">
                        <Button type="submit" disabled={form.processing}>
                            {form.processing ? t.common.creating : t.project.createApp}
                        </Button>
                        <Link
                            href={`/projects/${project.id}`}
                            className="inline-flex h-9 items-center border border-line px-4 text-sm text-muted hover:text-fg"
                        >
                            {t.common.cancel}
                        </Link>
                    </div>
                </form>
            </Panel>
        </div>
    );
}

AppCreate.layout = (page: ReactNode) => <AppLayout>{page}</AppLayout>;

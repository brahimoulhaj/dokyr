import { Head, Link } from '@inertiajs/react';
import { type ReactNode, useMemo, useState } from 'react';

import { fold, ListToolbar, Pager, SearchBox, ToolbarSelect, usePages } from '@/components/list-controls';
import { NewProjectSheet } from '@/components/NewProjectSheet';
import { Button, cx, Empty, PageHeader, Panel } from '@/components/ui';
import { timeAgo } from '@/lib/format';
import { useT } from '@/lib/i18n';

import AppLayout from '@/layouts/AppLayout';

type Project = {
    id: string;
    name: string;
    description: string;
    app_count: number;
    created_at: string;
    updated_at: string;
    apps_running?: number;
    apps_stopped?: number;
    apps_not_deployed?: number;
    databases?: number;
    domains?: number;
    last_deploy_status?: string;
    last_deploy_app?: string;
    last_deploy_at?: string | null;
};

type Props = {
    projects: Project[];
};

const failedDeploy = (s?: string) => s === 'failed' || s === 'rolled_back';

export default function ProjectsIndex({ projects }: Props) {
    const t = useT();
    const [creating, setCreating] = useState(false);

    return (
        <div className="space-y-6">
            <Head title={t.projects.title} />
            <PageHeader
                title={t.projects.title}
                subtitle={t.projects.subtitle}
                actions={<Button onClick={() => setCreating(true)}>{t.projects.newProject}</Button>}
            />
            <NewProjectSheet open={creating} onOpenChange={setCreating} />
            {projects.length === 0 ? (
                <Panel>
                    <Empty title={t.projects.emptyTitle}>{t.projects.emptyHint}</Empty>
                </Panel>
            ) : (
                <ProjectList projects={projects} />
            )}
        </div>
    );
}

function ProjectList({ projects }: { projects: Project[] }) {
    const t = useT();
    const tl = t.lists;
    const [q, setQ] = useState('');
    const [status, setStatus] = useState('all');
    const [sort, setSort] = useState('name');

    const attention = (p: Project) => failedDeploy(p.last_deploy_status);
    const list = useMemo(() => {
        const needle = fold(q.trim());
        const out = projects.filter(
            (p) =>
                (!needle || fold(`${p.name} ${p.description}`).includes(needle)) &&
                (status === 'all' ||
                    (status === 'empty'
                        ? p.app_count === 0
                        : status === 'attention'
                          ? attention(p)
                          : p.app_count > 0 && !attention(p))),
        );
        const time = (v?: string | null) => (v ? Date.parse(v) : 0);
        return out.sort((a, b) =>
            sort === 'deploy'
                ? time(b.last_deploy_at) - time(a.last_deploy_at)
                : sort === 'created'
                  ? time(b.created_at) - time(a.created_at)
                  : sort === 'apps'
                    ? b.app_count - a.app_count || a.name.localeCompare(b.name)
                    : a.name.localeCompare(b.name, undefined, { sensitivity: 'base' }),
        );
    }, [projects, q, status, sort]);

    const pages = usePages(list, [q, status, sort]);
    const filtered = q !== '' || status !== 'all';

    return (
        <Panel>
            <ListToolbar>
                <SearchBox label={tl.searchProjects} value={q} onChange={setQ} />
                <ToolbarSelect
                    label={tl.filter}
                    value={status}
                    onChange={setStatus}
                    options={['all', 'attention', 'healthy', 'empty'].map((v) => ({
                        value: v,
                        label: tl.projectStatus[v],
                    }))}
                />
                <ToolbarSelect
                    label={tl.sort}
                    value={sort}
                    onChange={setSort}
                    options={['name', 'deploy', 'created', 'apps'].map((v) => ({
                        value: v,
                        label: tl.projectSort[v],
                    }))}
                />
            </ListToolbar>
            {list.length === 0 ? (
                <Empty title={tl.noMatch}>
                    {filtered && (
                        <button
                            type="button"
                            className="text-accent hover:underline"
                            onClick={() => {
                                setQ('');
                                setStatus('all');
                            }}
                        >
                            {tl.clear}
                        </button>
                    )}
                </Empty>
            ) : (
                <ul className="divide-y divide-line">
                    {pages.shown.map((p) => (
                        <ProjectRow key={p.id} p={p} />
                    ))}
                </ul>
            )}
            <Pager {...pages} />
        </Panel>
    );
}

function ProjectRow({ p }: { p: Project }) {
    const t = useT();
    const tl = t.lists;
    const running = p.apps_running ?? 0;

    return (
        <li>
            <Link
                href={`/projects/${p.id}`}
                className="grid gap-x-6 gap-y-2 px-4 py-3 hover:bg-raised md:grid-cols-[minmax(0,1.4fr)_minmax(0,1fr)_minmax(0,1.1fr)] md:items-center"
            >
                <span className="min-w-0">
                    <span className="block truncate text-sm">{p.name}</span>
                    <span className="block truncate text-xs text-muted">
                        {p.description || t.projects.created(timeAgo(p.created_at))}
                    </span>
                </span>
                <span className="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-1 text-xs text-muted">
                    <span className="text-fg">{t.projects.apps(p.app_count)}</span>
                    {running > 0 && <Status tone="accent">{tl.running(running)}</Status>}
                    {(p.apps_stopped ?? 0) > 0 && <Status tone="muted">{tl.stopped(p.apps_stopped!)}</Status>}
                    {(p.apps_not_deployed ?? 0) > 0 && (
                        <Status tone="muted">{tl.notDeployed(p.apps_not_deployed!)}</Status>
                    )}
                    <span className="basis-full">
                        {tl.databases(p.databases ?? 0)} · {tl.domains(p.domains ?? 0)}
                    </span>
                </span>
                <span className="min-w-0 text-xs">
                    <span className="block text-muted">{tl.lastDeploy}</span>
                    {p.last_deploy_at ? (
                        <>
                            <span className="flex min-w-0 items-center gap-1.5">
                                <span
                                    className={cx(
                                        'size-1.5 shrink-0 rounded-full',
                                        failedDeploy(p.last_deploy_status)
                                            ? 'bg-danger'
                                            : p.last_deploy_status === 'succeeded'
                                              ? 'bg-accent'
                                              : 'bg-warn',
                                    )}
                                />
                                <span className="truncate">{p.last_deploy_app}</span>
                            </span>
                            <span
                                className={cx(
                                    'block truncate',
                                    failedDeploy(p.last_deploy_status) ? 'text-danger' : 'text-muted',
                                )}
                            >
                                {tl.deployStatus[p.last_deploy_status ?? ''] ?? p.last_deploy_status} ·{' '}
                                {timeAgo(p.last_deploy_at)}
                            </span>
                        </>
                    ) : (
                        <span className="text-muted">{tl.neverDeployed}</span>
                    )}
                </span>
            </Link>
        </li>
    );
}

function Status({ tone, children }: { tone: 'accent' | 'danger' | 'muted'; children: ReactNode }) {
    return (
        <span className="inline-flex items-center gap-1.5">
            <span
                className={cx(
                    'size-1.5 rounded-full',
                    tone === 'accent' ? 'bg-accent' : tone === 'danger' ? 'bg-danger' : 'bg-muted',
                )}
            />
            <span className={tone === 'danger' ? 'text-danger' : undefined}>{children}</span>
        </span>
    );
}

ProjectsIndex.layout = (page: ReactNode) => <AppLayout>{page}</AppLayout>;

import { Head, Link, router, useForm, usePage } from '@inertiajs/react';
import { type FormEvent, type ReactNode, useState } from 'react';

import { Badge, Button, ConfirmButton, cx, Empty, ErrorNote, Field, PageHeader, Panel } from '@legacy/components/ui';
import { useT } from '@legacy/lib/i18n';

import AppLayout from '@/layouts/AppLayout';
import { useCan } from '@/lib/can';
import type { SharedProps } from '@/types';

const projectTabs = ['apps', 'databases', 'routing', 'environment', 'settings'] as const;
type ProjectTab = (typeof projectTabs)[number];

type Project = {
    id: string;
    name: string;
    description: string;
    app_count: number;
    created_at: string;
    updated_at: string;
};

type AppItem = {
    id: string;
    name: string;
    source_type: string;
    image: string;
    port: number;
    desired_state: string;
    current_deployment_id: string;
};

type DatabaseItem = {
    id: string;
    name: string;
    engine: string;
    version: string;
    status: string;
    database_name: string;
};

type RouteItem = {
    id: string;
    hostname: string;
    path: string;
    app_id: string;
    app_name: string;
    strip_prefix: boolean;
};

type Props = {
    tab: ProjectTab;
    project: Project;
    apps: AppItem[];
    databases: DatabaseItem[];
    routes: RouteItem[];
    env_count: number;
    env_inherit: boolean;
};

export default function ProjectShow({ tab, project, apps, databases, routes, env_count }: Props) {
    const t = useT();
    const tabLabels: Record<ProjectTab, string> = {
        apps: t.project.apps,
        databases: t.databases.title,
        routing: t.routing.title,
        environment: t.project.envTab,
        settings: t.common.settings,
    };

    return (
        <div className="space-y-6">
            <Head title={project.name} />
            <PageHeader
                crumbs={
                    <nav className="flex items-center gap-1.5 text-xs text-muted">
                        <Link href="/projects" className="hover:text-fg">
                            {t.projects.title}
                        </Link>
                        <span aria-hidden>/</span>
                        <span className="text-fg">{project.name}</span>
                    </nav>
                }
                title={project.name}
                subtitle={project.description || undefined}
                actions={
                    tab === 'apps' ? (
                        <Button onClick={() => router.visit(`/projects/${project.id}/new`)}>{t.project.newApp}</Button>
                    ) : undefined
                }
            />

            <nav
                className="flex gap-1 overflow-x-auto overflow-y-hidden border-b border-line"
                aria-label={project.name}
            >
                {projectTabs.map((name) => (
                    <Link
                        key={name}
                        href={`/projects/${project.id}?tab=${name}`}
                        className={cx(
                            'border-b-2 px-3 py-1.5 text-sm whitespace-nowrap',
                            name === tab ? 'border-accent text-fg' : 'border-transparent text-muted hover:text-fg',
                        )}
                        aria-current={name === tab ? 'page' : undefined}
                    >
                        {tabLabels[name]}
                        {name === 'apps' && <span className="ms-1.5 text-xs text-muted">{apps.length}</span>}
                        {name === 'databases' && <span className="ms-1.5 text-xs text-muted">{databases.length}</span>}
                    </Link>
                ))}
            </nav>

            {tab === 'apps' && (
                <Panel>
                    {apps.length === 0 ? (
                        <Empty title={t.project.emptyTitle}>{t.project.emptyHint}</Empty>
                    ) : (
                        <ul className="divide-y divide-line">
                            {apps.map((a) => (
                                <li key={a.id}>
                                    <Link
                                        href={`/projects/${project.id}/apps/${a.id}`}
                                        className="flex flex-wrap items-center justify-between gap-3 px-4 py-3 hover:bg-raised"
                                    >
                                        <div className="min-w-0">
                                            <span className="block truncate text-sm">{a.name}</span>
                                            <span className="block truncate text-xs text-muted">
                                                {a.image || a.source_type}
                                            </span>
                                        </div>
                                        <Badge
                                            tone={
                                                a.current_deployment_id && a.desired_state === 'running'
                                                    ? 'accent'
                                                    : 'muted'
                                            }
                                        >
                                            {a.current_deployment_id ? a.desired_state : t.lists.notDeployed(1)}
                                        </Badge>
                                    </Link>
                                </li>
                            ))}
                        </ul>
                    )}
                </Panel>
            )}

            {tab === 'databases' && (
                <div className="space-y-4">
                    <p className="text-sm text-muted">{t.project.databasesIntro}</p>
                    <Panel>
                        {databases.length === 0 ? (
                            <Empty title={t.databases.empty}>{t.databases.emptyHint}</Empty>
                        ) : (
                            <ul className="divide-y divide-line">
                                {databases.map((d) => (
                                    <li key={d.id}>
                                        <Link
                                            href={`/databases/${d.id}?tab=access`}
                                            className="flex flex-wrap items-center justify-between gap-3 px-4 py-3 hover:bg-raised"
                                        >
                                            <div className="min-w-0">
                                                <span className="block break-words text-sm">{d.name}</span>
                                                <span className="text-xs text-muted">
                                                    {d.engine === 'postgres' ? 'PostgreSQL' : 'MariaDB'} {d.version}
                                                </span>
                                                {d.database_name && (
                                                    <p className="mt-1 text-xs text-muted">
                                                        {t.databases.databasesList}:{' '}
                                                        <span dir="ltr" className="break-words">
                                                            {d.database_name}
                                                        </span>
                                                    </p>
                                                )}
                                            </div>
                                            <Badge tone={d.status === 'running' ? 'accent' : 'muted'}>{d.status}</Badge>
                                        </Link>
                                    </li>
                                ))}
                            </ul>
                        )}
                    </Panel>
                </div>
            )}

            {tab === 'routing' && (
                <div className="space-y-4">
                    <p className="text-sm text-muted">{t.routing.projectIntro}</p>
                    <Panel>
                        {routes.length === 0 ? (
                            <Empty title={t.routing.none} />
                        ) : (
                            <ul className="divide-y divide-line">
                                {routes.map((rt) => (
                                    <li
                                        key={rt.id}
                                        className="flex flex-wrap items-center justify-between gap-3 px-4 py-3 text-sm"
                                    >
                                        <span dir="ltr" className="truncate text-accent">
                                            {rt.hostname}
                                            {rt.path && rt.path !== '/' ? rt.path : ''}
                                        </span>
                                        <Link
                                            href={`/projects/${project.id}/apps/${rt.app_id}`}
                                            className="text-xs text-muted hover:text-fg"
                                        >
                                            {rt.app_name || rt.app_id}
                                        </Link>
                                    </li>
                                ))}
                            </ul>
                        )}
                    </Panel>
                </div>
            )}

            {tab === 'environment' && (
                <Panel title={t.project.envTab}>
                    <div className="p-5 text-sm text-muted">
                        {env_count > 0 ? `${env_count} ${t.project.envTab.toLowerCase()}` : t.project.envTab}
                    </div>
                </Panel>
            )}

            {tab === 'settings' && (
                <Panel title={t.project.settingsTitle}>
                    <ProjectSettings key={project.updated_at} project={project} />
                </Panel>
            )}
        </div>
    );
}

function ProjectSettings({ project }: { project: Project }) {
    const { status } = usePage<SharedProps & { status?: string | null }>().props;
    const t = useT();
    const can = useCan();
    const form = useForm({
        name: project.name,
        description: project.description,
    });
    const [deleting, setDeleting] = useState(false);
    const [deleteError, setDeleteError] = useState<string | null>(null);

    function save(e: FormEvent) {
        e.preventDefault();
        form.patch(`/projects/${project.id}`);
    }

    function remove() {
        setDeleteError(null);
        setDeleting(true);
        router.delete(`/projects/${project.id}`, {
            onError: (errors) => {
                const first = Object.values(errors)[0];
                setDeleteError(typeof first === 'string' ? first : 'Could not delete project.');
            },
            onFinish: () => setDeleting(false),
        });
    }

    const error = form.errors.name ?? form.errors.description;

    return (
        <div className="divide-y divide-line">
            <form onSubmit={save} className="max-w-lg space-y-4 p-5">
                <Field
                    label={t.common.name}
                    name="name"
                    required
                    maxLength={64}
                    value={form.data.name}
                    onChange={(e) => form.setData('name', e.target.value)}
                />
                <Field
                    label={`${t.common.description} (${t.common.optional})`}
                    name="description"
                    maxLength={500}
                    value={form.data.description}
                    onChange={(e) => form.setData('description', e.target.value)}
                />
                {error && <ErrorNote>{error}</ErrorNote>}
                {status === 'project-updated' && <p className="text-xs text-accent">{t.common.saved}</p>}
                <Button type="submit" disabled={form.processing}>
                    {form.processing ? t.common.saving : t.common.save}
                </Button>
            </form>
            {can.remove && (
                <div className="space-y-3 p-5">
                    {deleteError && <ErrorNote>{deleteError}</ErrorNote>}
                    <ConfirmButton
                        label={t.common.delete}
                        confirm={t.common.yesDelete}
                        pending={deleting}
                        onConfirm={remove}
                    />
                </div>
            )}
        </div>
    );
}

ProjectShow.layout = (page: ReactNode) => <AppLayout>{page}</AppLayout>;

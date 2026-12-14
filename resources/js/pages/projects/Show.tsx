import { EnvironmentEditor } from '../apps/Environment';
import { DatabaseStatus, NewDatabaseSheet, type EngineOption } from '@/components/database-controls';
import { AppList } from './AppList';
import { RoutingBoard, type Route, type Group } from './RoutingBoard';
import { Head, Link, router, useForm, usePage } from '@inertiajs/react';
import { type FormEvent, type ReactNode, useState } from 'react';

import { Button, ConfirmButton, cx, Empty, ErrorNote, Field, PageHeader, Panel } from '@/components/ui';
import { useT } from '@/lib/i18n';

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

export type AppItem = {
    git_repository: string;
    git_branch: string;
    runtime_state: string;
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
    database_names: string[];
};

type Props = {
    tab: ProjectTab;
    project: Project;
    apps: AppItem[];
    has_passkey: boolean;
    databases: DatabaseItem[];
    routes: Route[];
    route_targets: Group[] | null;
    route_ports: { http: number; https: number };
    host_modes: Record<string, string>;
    environment: { values: Record<string, string>; order: string[]; inherit: boolean } | null;
    engines: EngineOption[];
};

export default function ProjectShow({
    tab,
    project,
    apps,
    has_passkey,
    databases,
    routes,
    route_targets,
    host_modes,
    route_ports,
    environment,
    engines,
}: Props) {
    const t = useT();
    const [creating, setCreating] = useState(false);
    const exact = routes.filter((r) => !r.hostname.startsWith('*.'));
    const front = exact.find((r) => r.path === '/') ?? exact[0];
    const address = front?.url.replace(/^https?:\/\//, '');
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
                subtitle={
                    (project.description || front) && (
                        <>
                            {project.description && <span className="block">{project.description}</span>}
                            {front && (
                                <a
                                    href={front.url}
                                    target="_blank"
                                    rel="noopener noreferrer"
                                    className="mt-1 inline-flex max-w-full items-center gap-1.5 text-accent hover:underline"
                                    dir="ltr"
                                >
                                    <span className="[overflow-wrap:anywhere]">{address}</span>
                                    <span aria-hidden>↗</span>
                                </a>
                            )}
                        </>
                    )
                }
                actions={
                    tab === 'apps' ? (
                        <Button onClick={() => router.visit(`/projects/${project.id}/new`)}>{t.project.newApp}</Button>
                    ) : tab === 'databases' ? (
                        <Button onClick={() => setCreating(true)}>{t.databases.add}</Button>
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
                        <AppList hasPasskey={has_passkey} projectId={project.id} apps={apps} routes={routes} />
                    )}
                </Panel>
            )}
            {tab === 'databases' && (
                <div className="space-y-4">
                    <p className="text-sm text-muted">{t.project.databasesIntro}</p>
                    <Panel>
                        {databases.length === 0 && <Empty title={t.databases.empty}>{t.databases.emptyHint}</Empty>}
                        {databases.length > 0 && (
                            <ul>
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
                                                <p className="mt-1 text-xs text-muted">
                                                    {t.databases.databasesList}:{' '}
                                                    <span dir="ltr" className="break-words">
                                                        {d.database_names.join(', ')}
                                                    </span>
                                                </p>
                                            </div>
                                            <DatabaseStatus value={d.status} />
                                        </Link>
                                    </li>
                                ))}
                            </ul>
                        )}
                    </Panel>
                </div>
            )}
            {creating && (
                <NewDatabaseSheet
                    fixed
                    creating={creating}
                    setCreating={setCreating}
                    projects={[project]}
                    engines={engines}
                />
            )}
            {tab === 'routing' && (
                <RoutingBoard
                    key={project.id}
                    projectId={project.id}
                    routes={routes}
                    groups={route_targets ?? []}
                    modes={host_modes}
                    ports={route_ports}
                />
            )}

            {tab === 'environment' && environment && (
                <EnvironmentEditor
                    key={project.id}
                    title={t.project.envTitle}
                    hint={t.project.envHint}
                    initial={environment.values}
                    order={environment.order}
                    inherit={environment.inherit}
                    endpoint={`/projects/${project.id}/environment`}
                />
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
        <div>
            <form onSubmit={save} className="space-y-5 p-5">
                <Field
                    label={t.common.name}
                    name="name"
                    required
                    maxLength={64}
                    value={form.data.name}
                    onChange={(e) => form.setData('name', e.target.value)}
                />
                <Field
                    label={t.common.description}
                    name="description"
                    maxLength={500}
                    value={form.data.description}
                    onChange={(e) => form.setData('description', e.target.value)}
                />
                {error && <ErrorNote>{error}</ErrorNote>}
                {status === 'project-updated' && <p className="text-xs text-accent">{t.common.saved}</p>}
                <Button type="submit" disabled={!form.isDirty || form.processing}>
                    {form.processing ? t.common.saving : t.common.save}
                </Button>
            </form>
            {can.remove && (
                <div className="space-y-3 border-t border-danger/30 p-5">
                    <h3 className="font-pixel text-xs text-danger uppercase">{t.project.deleteProject}</h3>
                    <p className="text-xs text-muted">
                        {project.app_count > 0 ? t.project.deleteBlocked : t.project.deleteWarning}
                    </p>
                    {deleteError && <ErrorNote>{deleteError}</ErrorNote>}
                    <ConfirmButton
                        label={t.project.deleteProject}
                        disabled={project.app_count > 0}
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

import { Head, Link, router, useForm, usePage } from '@inertiajs/react';
import { type FormEvent, type ReactNode, useState } from 'react';

import { Badge, Button, ConfirmButton, cx, Empty, ErrorNote, Field, PageHeader, Panel } from '@legacy/components/ui';
import { timeAgo } from '@legacy/lib/format';
import { useT } from '@legacy/lib/i18n';

import AppLayout from '@/layouts/AppLayout';
import { useCan } from '@/lib/can';
import type { SharedProps } from '@/types';

const appTabs = [
    'deployments',
    'logs',
    'environment',
    'mounts',
    'processes',
    'health',
    'routing',
    'metrics',
    'terminal',
    'settings',
] as const;
type AppTab = (typeof appTabs)[number];

type AppData = {
    id: string;
    name: string;
    source_type: string;
    image: string;
    port: number;
    start_command: string;
    cpu_limit: number;
    memory_mb: number;
    desired_state: string;
    current_deployment_id: string;
    mounts: { source: string; target: string; readonly?: boolean }[];
    processes: { name: string; command: string }[];
    env_keys: string[];
    updated_at: string;
};

type DeployItem = {
    id: string;
    status: string;
    trigger: string;
    image: string;
    commit_sha: string;
    error: string;
    created_at: string;
};

type RouteItem = {
    id: string;
    hostname: string;
    path: string;
    strip_prefix: boolean;
};

type HealthCheck = {
    type?: string;
    path?: string;
    interval?: number;
    timeout?: number;
};

type Props = {
    tab: AppTab;
    project: { id: string; name: string };
    app: AppData;
    deployments: DeployItem[];
    routes: RouteItem[];
    health_check: HealthCheck;
};

export default function AppShow({ tab, project, app, deployments, routes, health_check }: Props) {
    const t = useT();
    const can = useCan();
    const { status } = usePage<SharedProps & { status?: string | null }>().props;
    const [deleting, setDeleting] = useState(false);

    const form = useForm({
        name: app.name,
        image: app.image,
        port: app.port,
        start_command: app.start_command,
        cpu_limit: app.cpu_limit,
        memory_mb: app.memory_mb,
    });

    function save(e: FormEvent) {
        e.preventDefault();
        form.patch(`/projects/${project.id}/apps/${app.id}`);
    }

    function remove() {
        setDeleting(true);
        router.delete(`/projects/${project.id}/apps/${app.id}`, {
            onFinish: () => setDeleting(false),
        });
    }

    const tabLabels: Record<AppTab, string> = {
        deployments: 'Deployments',
        logs: 'Logs',
        environment: 'Environment',
        mounts: 'Mounts',
        processes: 'Processes',
        health: 'Health check',
        routing: t.routing.title,
        metrics: 'Metrics',
        terminal: 'Terminal',
        settings: t.common.settings,
    };

    const error = form.errors.name ?? form.errors.image ?? form.errors.port;

    return (
        <div className="space-y-6">
            <Head title={`${app.name} · ${project.name}`} />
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
                        <span className="text-fg">{app.name}</span>
                    </nav>
                }
                title={app.name}
                subtitle={app.image || app.source_type}
            />

            <nav className="flex gap-1 overflow-x-auto overflow-y-hidden border-b border-line" aria-label={app.name}>
                {appTabs.map((name) => (
                    <Link
                        key={name}
                        href={`/projects/${project.id}/apps/${app.id}?tab=${name}`}
                        className={cx(
                            'border-b-2 px-3 py-1.5 text-sm whitespace-nowrap',
                            name === tab ? 'border-accent text-fg' : 'border-transparent text-muted hover:text-fg',
                        )}
                        aria-current={name === tab ? 'page' : undefined}
                    >
                        {tabLabels[name]}
                    </Link>
                ))}
            </nav>

            {tab === 'deployments' && (
                <Panel title="Deployments">
                    {deployments.length === 0 ? (
                        <Empty title={t.lists.neverDeployed} />
                    ) : (
                        <ul className="divide-y divide-line">
                            {deployments.map((d) => (
                                <li
                                    key={d.id}
                                    className="flex flex-wrap items-center justify-between gap-3 px-4 py-3 text-sm"
                                >
                                    <div className="min-w-0">
                                        <span className="font-mono text-xs text-fg">
                                            {d.commit_sha ? d.commit_sha.slice(0, 7) : d.image}
                                        </span>
                                        {d.error && <p className="text-xs text-danger">{d.error}</p>}
                                    </div>
                                    <div className="flex items-center gap-3 text-xs text-muted">
                                        <Badge
                                            tone={
                                                d.status === 'succeeded'
                                                    ? 'accent'
                                                    : d.status === 'failed'
                                                      ? 'danger'
                                                      : 'muted'
                                            }
                                        >
                                            {d.status}
                                        </Badge>
                                        <span>{timeAgo(d.created_at)}</span>
                                    </div>
                                </li>
                            ))}
                        </ul>
                    )}
                </Panel>
            )}

            {tab === 'environment' && (
                <Panel title="Environment">
                    {app.env_keys.length === 0 ? (
                        <Empty title="No environment variables" />
                    ) : (
                        <ul className="divide-y divide-line font-mono text-xs">
                            {app.env_keys.map((k) => (
                                <li key={k} className="px-4 py-2.5 text-fg">
                                    {k}=••••••••
                                </li>
                            ))}
                        </ul>
                    )}
                </Panel>
            )}

            {tab === 'mounts' && (
                <Panel title="Mounts">
                    {app.mounts.length === 0 ? (
                        <Empty title="No mounts configured" />
                    ) : (
                        <ul className="divide-y divide-line font-mono text-xs">
                            {app.mounts.map((m, i) => (
                                <li key={i} className="px-4 py-2.5">
                                    {m.source} → {m.target}
                                </li>
                            ))}
                        </ul>
                    )}
                </Panel>
            )}

            {tab === 'processes' && (
                <Panel title="Processes">
                    {app.processes.length === 0 ? (
                        <Empty title="No extra processes configured" />
                    ) : (
                        <ul className="divide-y divide-line font-mono text-xs">
                            {app.processes.map((proc) => (
                                <li key={proc.name} className="px-4 py-2.5">
                                    <span className="text-accent">{proc.name}</span>: {proc.command}
                                </li>
                            ))}
                        </ul>
                    )}
                </Panel>
            )}

            {tab === 'health' && (
                <Panel title="Health check">
                    <dl className="grid gap-3 p-5 text-sm sm:grid-cols-2">
                        <div>
                            <dt className="text-xs text-muted">Type</dt>
                            <dd>{health_check.type || 'default'}</dd>
                        </div>
                        {health_check.path && (
                            <div>
                                <dt className="text-xs text-muted">Path</dt>
                                <dd dir="ltr">{health_check.path}</dd>
                            </div>
                        )}
                    </dl>
                </Panel>
            )}

            {tab === 'routing' && (
                <Panel title={t.routing.title}>
                    {routes.length === 0 ? (
                        <Empty title={t.routing.appNone}>{t.routing.appNoneHint}</Empty>
                    ) : (
                        <ul className="divide-y divide-line text-sm">
                            {routes.map((rt) => (
                                <li key={rt.id} className="px-4 py-3 text-accent" dir="ltr">
                                    {rt.hostname}
                                    {rt.path && rt.path !== '/' ? rt.path : ''}
                                </li>
                            ))}
                        </ul>
                    )}
                </Panel>
            )}

            {(tab === 'logs' || tab === 'metrics' || tab === 'terminal') && (
                <Panel title={tabLabels[tab]}>
                    <p className="p-5 text-xs text-muted">
                        Live {tab} streaming connects once the runtime executor runs in-process (Phase 4/5).
                    </p>
                </Panel>
            )}

            {tab === 'settings' && (
                <Panel title={t.common.settings}>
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
                                label="Image"
                                name="image"
                                dir="ltr"
                                value={form.data.image}
                                onChange={(e) => form.setData('image', e.target.value)}
                            />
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
                            <Field
                                label="Start command"
                                name="start_command"
                                dir="ltr"
                                value={form.data.start_command}
                                onChange={(e) => form.setData('start_command', e.target.value)}
                            />
                            {error && <ErrorNote>{error}</ErrorNote>}
                            {status === 'app-updated' && <p className="text-xs text-accent">{t.common.saved}</p>}
                            <Button type="submit" disabled={form.processing}>
                                {form.processing ? t.common.saving : t.common.save}
                            </Button>
                        </form>
                        {can.remove && (
                            <div className="p-5">
                                <ConfirmButton
                                    label={t.common.delete}
                                    confirm={t.common.yesDelete}
                                    pending={deleting}
                                    onConfirm={remove}
                                />
                            </div>
                        )}
                    </div>
                </Panel>
            )}
        </div>
    );
}

AppShow.layout = (page: ReactNode) => <AppLayout>{page}</AppLayout>;

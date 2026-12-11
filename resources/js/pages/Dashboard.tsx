import { Head, Link, usePage } from '@inertiajs/react';
import type { ReactNode } from 'react';

import { Badge, cx, Empty, PageHeader, Panel } from '@legacy/components/ui';
import { duration, timeAgo } from '@legacy/lib/format';
import { useT } from '@legacy/lib/i18n';

import { EventList, type PanelEvent } from '@/components/EventList';
import AppLayout from '@/layouts/AppLayout';
import type { SharedProps } from '@/types';

type ProjectItem = {
    id: string;
    name: string;
    description: string;
    app_count: number;
};

type ActiveDeployment = {
    id: string;
    app_id: string;
    app_name: string;
    project_id: string;
    status: string;
    image?: string;
    commit_sha?: string;
    created_at: string;
    started_at?: string | null;
};

type Props = {
    projects: ProjectItem[];
    active_deployments: ActiveDeployment[];
    events: PanelEvent[];
};

export default function Dashboard({ projects, active_deployments, events }: Props) {
    const { name, auth } = usePage<SharedProps>().props;
    const t = useT();
    const apps = projects.reduce((n, p) => n + p.app_count, 0);

    return (
        <div className="space-y-6">
            <Head title={t.overview.title} />
            <PageHeader title={t.overview.title} subtitle={t.overview.signedInAs(auth.user?.email ?? '')} />

            {active_deployments.length > 0 && (
                <div role="status" aria-live="polite" className="space-y-2">
                    {active_deployments.map((d) => {
                        const running = d.status === 'running';
                        const ref = d.commit_sha ? d.commit_sha.slice(0, 7) : d.image || '';
                        return (
                            <div
                                key={d.id}
                                className="flex flex-wrap items-center gap-x-4 gap-y-2 border border-warn/60 bg-warn/10 px-4 py-3"
                            >
                                <span
                                    aria-hidden
                                    className={cx(
                                        'size-2 shrink-0 rounded-full',
                                        running ? 'animate-pulse bg-warn motion-reduce:animate-none' : 'bg-muted',
                                    )}
                                />
                                <span className="min-w-0 flex-1">
                                    <span className="block truncate text-sm">
                                        {running
                                            ? t.overview.deployingApp(d.app_name)
                                            : t.overview.queuedApp(d.app_name)}
                                    </span>
                                    <span className="block truncate text-xs text-muted">
                                        {[
                                            ref,
                                            running
                                                ? t.overview.runningFor(duration(d.started_at ?? d.created_at, null))
                                                : t.overview.queuedFor(timeAgo(d.created_at)),
                                        ]
                                            .filter(Boolean)
                                            .join(' · ')}
                                    </span>
                                </span>
                                <Link
                                    href={`/projects/${d.project_id}/apps/${d.app_id}?tab=deployments`}
                                    className="inline-flex h-8 items-center border border-warn/60 px-3 text-sm hover:bg-warn hover:text-bg"
                                >
                                    {t.overview.viewDeployment}
                                </Link>
                            </div>
                        );
                    })}
                </div>
            )}

            {projects.length === 0 ? (
                <Panel>
                    <Empty title={t.overview.ready(name)}>
                        <p>{t.overview.readyHint}</p>
                        <Link
                            href="/projects"
                            className="mt-4 inline-flex h-9 items-center border border-accent bg-accent px-4 text-sm font-medium text-accent-fg hover:bg-transparent hover:text-accent"
                        >
                            {t.overview.createFirst}
                        </Link>
                    </Empty>
                </Panel>
            ) : (
                <Panel
                    title={t.projects.title}
                    actions={
                        <span className="text-xs text-muted">
                            {t.projects.count(projects.length)} · {t.projects.apps(apps)}
                        </span>
                    }
                >
                    <ul className="divide-y divide-line">
                        {projects.map((p) => (
                            <li key={p.id}>
                                <Link
                                    href={`/projects/${p.id}`}
                                    className="flex items-center justify-between gap-4 px-4 py-2.5 hover:bg-raised"
                                >
                                    <span className="truncate text-sm">{p.name}</span>
                                    <Badge tone="muted">{t.projects.apps(p.app_count)}</Badge>
                                </Link>
                            </li>
                        ))}
                    </ul>
                </Panel>
            )}

            <Panel
                title={t.overview.recentActivity}
                actions={
                    <Link href="/activity" className="text-xs text-muted hover:text-fg">
                        {t.overview.allActivity}
                    </Link>
                }
            >
                <EventList events={events} />
            </Panel>
        </div>
    );
}

Dashboard.layout = (page: ReactNode) => <AppLayout>{page}</AppLayout>;

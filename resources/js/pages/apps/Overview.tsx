import { Link } from '@inertiajs/react';
import type { ReactNode } from 'react';

import { AppPlacement } from '@/components/app-placement';
import { Badge, cx, Empty, Panel } from '@/components/ui';
import { dateTime, deploymentVersion, repoName, timeAgo } from '@/lib/format';
import { rich, useT } from '@/lib/i18n';

import { builderLabel } from './SourceSettings';

import { type App, type AppRoute, type Deployment, isActive } from './detail-types';

export function AppOverview({
    app,
    latest,
    current,
    routes,
    base,
}: {
    app: App;
    latest: Deployment | null;
    current: Deployment | null;
    routes: AppRoute[];
    base: string;
}) {
    const t = useT();
    // A Git deployment does not record the settings it was built with; only the port is compared.
    const pending =
        current && ((app.source_type === 'image' && current.image !== app.image) || current.port !== app.port);

    return (
        <div className="space-y-6">
            {!app.current_deployment_id && !(latest && isActive(latest)) && (
                <Panel>
                    <Empty title={t.app.neverDeployed}>
                        {app.source_type === 'git'
                            ? rich(t.app.pressDeployGit, {
                                  repo: () => (
                                      <span className="text-fg" dir="ltr">
                                          {repoName(app.git_repository)}
                                      </span>
                                  ),
                                  branch: () => (
                                      <span className="text-fg" dir="ltr">
                                          {app.git_branch}
                                      </span>
                                  ),
                              })
                            : rich(t.app.pressDeployImage, {
                                  image: () => (
                                      <span className="text-fg" dir="ltr">
                                          {app.image}
                                      </span>
                                  ),
                              })}
                        {latest?.status === 'failed' && ` ${t.app.lastAttemptFailed}`}
                    </Empty>
                </Panel>
            )}
            {pending && (
                <p className="border border-warn/60 px-3 py-2 text-xs text-warn">
                    {t.app.settingsChanged(deploymentVersion(current), current.port)}
                </p>
            )}
            {latest?.status === 'failed' && app.current_deployment_id && (
                <p className="border border-danger/60 px-3 py-2 text-xs text-danger">
                    {rich(t.app.deployFailed, {
                        err: () => latest.error,
                        a: (c) => (
                            <Link className="underline" href={`${base}?tab=deployments`}>
                                {c}
                            </Link>
                        ),
                    })}
                </p>
            )}
            <AppPlacement app={app} />
            <Panel title={t.app.summary}>
                <dl className="grid gap-px bg-line sm:grid-cols-2">
                    {app.health && (
                        <Fact label={t.app.health}>
                            <span className="flex flex-wrap items-center gap-2">
                                <Badge
                                    tone={
                                        app.health.status === 'healthy'
                                            ? 'accent'
                                            : app.health.status === 'unknown'
                                              ? 'muted'
                                              : 'danger'
                                    }
                                >
                                    {t.app.healthStatus[app.health.status as keyof typeof t.app.healthStatus] ??
                                        app.health.status}
                                </Badge>
                                <span className="text-xs text-muted">
                                    {t.app.healthChecked(timeAgo(app.health.checked_at), app.health.probe)}
                                    {app.health.restarts > 0 && ` · ${t.app.healthRestarts(app.health.restarts)}`}
                                </span>
                            </span>
                            {app.health.reason && (
                                <span
                                    className={cx(
                                        'mt-1 block text-xs',
                                        app.health.status === 'healthy' ? 'text-warn' : 'text-danger',
                                    )}
                                >
                                    {app.health.reason}
                                </span>
                            )}
                        </Fact>
                    )}
                    {app.source_type === 'git' ? (
                        <>
                            <Fact label={t.app.repository}>
                                <a
                                    href={app.git_repository}
                                    target="_blank"
                                    rel="noreferrer"
                                    className="text-accent hover:underline"
                                    dir="ltr"
                                >
                                    {repoName(app.git_repository)}
                                </a>{' '}
                                · <span dir="ltr">{app.git_branch}</span>
                            </Fact>
                            <Fact label={t.source.builder}>
                                {builderLabel(app.builder, t.source.builderAuto)}
                                {['auto', 'dockerfile', ''].includes(app.builder) && (
                                    <>
                                        {' · '}
                                        <span dir="ltr">
                                            {[app.build_context, app.dockerfile_path].filter(Boolean).join('/')}
                                        </span>
                                    </>
                                )}
                            </Fact>
                        </>
                    ) : (
                        <Fact label={t.app.image}>
                            <span dir="ltr">{app.image}</span>
                        </Fact>
                    )}
                    {app.start_command && (
                        <Fact label={t.app.startCommand}>
                            <code dir="ltr" className="[overflow-wrap:anywhere]">
                                {app.start_command}
                            </code>
                        </Fact>
                    )}
                    {(app.process_states ?? []).map((p) => (
                        <Fact key={p.name} label={p.name}>
                            {p.state === 'none' ? '—' : p.state}
                        </Fact>
                    ))}
                    <Fact label={t.app.containerPort}>{app.port}</Fact>
                    <Fact label={t.app.strategy}>
                        <span title={app.strategy === 'recreate' ? t.app.recreateNote : undefined}>
                            {app.strategy === 'recreate' ? t.app.strategyRecreate : t.app.strategyRolling}
                        </span>
                    </Fact>
                    <Fact label={t.app.limits}>
                        {app.cpu_limit > 0 ? t.app.cpuValue(app.cpu_limit) : t.app.cpuUnlimited} ·{' '}
                        {app.memory_mb > 0 ? t.app.memoryValue(app.memory_mb) : t.app.memoryUnlimited}
                    </Fact>
                    <Fact label={t.app.container}>
                        {app.runtime_state && app.runtime_state !== 'none' ? app.runtime_state : '—'}
                    </Fact>
                    <Fact label={t.app.runningVersion}>
                        {current ? (
                            <span title={dateTime(current.finished_at)}>
                                {t.app.deployedAgo(deploymentVersion(current), timeAgo(current.finished_at))}
                            </span>
                        ) : (
                            '—'
                        )}
                    </Fact>
                    <Fact label={t.app.tabs.routing}>
                        {routes.length ? (
                            <span className="flex flex-col items-start">
                                {routes.map((r) => (
                                    <a
                                        key={r.id}
                                        href={r.hostname.startsWith('*.') ? undefined : r.url}
                                        target="_blank"
                                        rel="noopener noreferrer"
                                        className="text-accent hover:underline [overflow-wrap:anywhere]"
                                        dir="ltr"
                                    >
                                        {r.url.replace(/^https?:\/\//, '')}
                                    </a>
                                ))}
                            </span>
                        ) : (
                            <span className="text-muted">{t.app.noDomains}</span>
                        )}
                        <Link href={`${base}?tab=routing`} className="mt-1 block text-xs text-muted hover:text-fg">
                            {t.app.manageDomains}
                        </Link>
                    </Fact>
                </dl>
            </Panel>
        </div>
    );
}

function Fact({ label, children }: { label: string; children: ReactNode }) {
    return (
        <div className="bg-surface px-4 py-3">
            <dt className="text-xs text-muted">{label}</dt>
            <dd className="mt-0.5 text-sm [overflow-wrap:anywhere]">{children}</dd>
        </div>
    );
}

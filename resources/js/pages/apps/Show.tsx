import { useLiveReload } from '@/lib/live';
import { Head, Link, router, usePage } from '@inertiajs/react';
import { useQueryClient } from '@tanstack/react-query';
import { lazy, Suspense, type ReactNode, useEffect, useState } from 'react';

import { CompactCombo } from '@/components/combobox';
import { ResourceMetrics } from '@/components/resource-metrics';
import { nodesKey } from '@/components/app-placement';
import { Badge, Button, cx, ErrorNote, PageHeader } from '@/components/ui';
import AppLayout from '@/layouts/AppLayout';
import { appSource, appStatus } from '@/lib/format';
import { useT } from '@/lib/i18n';
import type { SharedProps } from '@/types';

import { DatabasePrompt } from './DatabasePrompt';
import { AppDeployments, RuntimeLogs } from './Deployments';
import { AppOverview } from './Overview';
import { AppRouting } from './Routing';
import { AppSettings } from './Settings';
import { type AppDetails, appTabs, isActive } from './detail-types';

const ContainerTerminal = lazy(() => import('@/components/container-terminal'));

export default function AppShow(props: AppDetails) {
    return <AppDetail key={props.app.id} {...props} />;
}

function AppDetail(props: AppDetails) {
    const {
        app,
        project,
        project_options,
        app_options,
        routes,
        deployments,
        latest_deployment,
        current_deployment,
        tab,
    } = props;
    const t = useT();
    const { status } = usePage<SharedProps & { status?: string | null }>().props;
    const base = `/projects/${project.id}/apps/${app.id}`;
    const [pending, setPending] = useState('');
    const [selection, setSelection] = useState<string | null | undefined>();
    const [terminalLoaded, setTerminalLoaded] = useState(tab === 'terminal');
    const isDeploying = !!latest_deployment && isActive(latest_deployment);
    const deployed = !!app.current_deployment_id;
    const state = appStatus(app, isDeploying);
    const busy = pending !== '' || isDeploying;
    const mainUrl = routes.find((route) => !route.hostname.startsWith('*.'))?.url;

    useEffect(() => {
        if (tab === 'terminal') setTerminalLoaded(true);
    }, [tab]);

    const queryClient = useQueryClient();
    useEffect(() => {
        if (latest_deployment?.status === 'succeeded') void queryClient.invalidateQueries({ queryKey: nodesKey });
    }, [latest_deployment?.id, latest_deployment?.status, queryClient]);

    useLiveReload('apps', 'app deployments latest_deployment current_deployment deployment_pages');
    useLiveReload('databases', 'database_prompt', !!props.database_prompt);
    function action(name: 'deploy' | 'start' | 'stop' | 'restart') {
        setPending(name);
        router.post(
            `${base}/${name}`,
            {},
            {
                preserveScroll: true,
                onSuccess: () => {
                    if (name === 'deploy') setSelection(undefined);
                },
                onFinish: () => setPending(''),
            },
        );
    }

    return (
        <div className="space-y-6">
            <Head title={`${app.name} · ${project.name}`} />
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
                            options={project_options}
                            value={project.id}
                            onChange={(value) => router.visit(`/projects/${value}?tab=apps`)}
                        />
                        <span aria-hidden className="text-line-strong">
                            /
                        </span>
                        <CompactCombo
                            label={t.project.apps}
                            options={app_options}
                            value={app.id}
                            onChange={(value) => router.visit(`/projects/${project.id}/apps/${value}?tab=${tab}`)}
                        />
                    </nav>
                }
                title={
                    <>
                        {app.name} <Badge tone={state.tone}>{state.label}</Badge>
                    </>
                }
                subtitle={
                    <>
                        <span className="block">{appSource(app)}</span>
                        {mainUrl && (
                            <a
                                href={mainUrl}
                                target="_blank"
                                rel="noopener noreferrer"
                                title={t.app.primaryDomain}
                                className="mt-1 inline-flex max-w-full items-center gap-1.5 text-accent hover:underline"
                                dir="ltr"
                            >
                                <span className="[overflow-wrap:anywhere]">{mainUrl.replace(/^https?:\/\//, '')}</span>
                                <span aria-hidden="true">↗</span>
                            </a>
                        )}
                    </>
                }
                actions={
                    <>
                        {app.needs_redeploy && !isDeploying && (
                            <span
                                title={t.app.pendingChangesHint}
                                className="inline-flex items-center gap-1.5 text-xs text-warn"
                            >
                                <span aria-hidden className="size-1.5 rounded-full bg-warn" />
                                {t.app.pendingChanges}
                            </span>
                        )}
                        {deployed && app.desired_state === 'running' && (
                            <>
                                <Button variant="ghost" disabled={busy} onClick={() => action('restart')}>
                                    {t.app.restart}
                                </Button>
                                <Button variant="ghost" disabled={busy} onClick={() => action('stop')}>
                                    {t.app.stop}
                                </Button>
                            </>
                        )}
                        {deployed && app.desired_state === 'stopped' && (
                            <Button variant="ghost" disabled={busy} onClick={() => action('start')}>
                                {t.app.start}
                            </Button>
                        )}
                        <Button disabled={busy} onClick={() => action('deploy')}>
                            {isDeploying || pending === 'deploy'
                                ? t.app.deploying
                                : deployed
                                  ? t.app.redeploy
                                  : t.app.deploy}
                        </Button>
                    </>
                }
            />
            {status?.startsWith('deploy-error: ') && <ErrorNote>{status.slice('deploy-error: '.length)}</ErrorNote>}
            {props.database_prompt?.instances && (
                <DatabasePrompt base={base} data={props.database_prompt} app={app} project={project} />
            )}
            <nav
                className="flex gap-1 overflow-x-auto overflow-y-hidden border-b border-line"
                aria-label={t.app.sections}
            >
                {appTabs.map((name) => (
                    <Link
                        key={name}
                        href={`${base}?tab=${name}`}
                        aria-current={name === tab ? 'page' : undefined}
                        className={cx(
                            'border-b-2 px-3 py-1.5 text-sm whitespace-nowrap capitalize',
                            name === tab ? 'border-accent text-fg' : 'border-transparent text-muted hover:text-fg',
                        )}
                    >
                        {name === 'terminal' ? t.terminal.title : t.app.tabs[name]}
                    </Link>
                ))}
            </nav>
            {tab === 'overview' && (
                <AppOverview
                    app={app}
                    latest={latest_deployment}
                    current={current_deployment}
                    routes={routes}
                    base={base}
                />
            )}
            {tab === 'deployments' && (
                <AppDeployments
                    base={base}
                    list={deployments}
                    page={props.deployment_page}
                    pages={props.deployment_pages}
                    currentId={app.current_deployment_id}
                    busy={busy}
                    git={app.source_type === 'git'}
                    selection={selection}
                    onOpen={setSelection}
                />
            )}
            {tab === 'routing' && <AppRouting base={base} routes={routes} />}
            {tab === 'logs' && <RuntimeLogs app={app} base={base} />}
            {tab === 'metrics' && <ResourceMetrics endpoint={`${base}/metrics`} />}
            {(tab === 'terminal' || terminalLoaded) && (
                <div hidden={tab !== 'terminal'}>
                    <Suspense fallback={<p className="p-4 text-sm text-muted">{t.terminal.connecting}</p>}>
                        <ContainerTerminal app={app} visible={tab === 'terminal'} />
                    </Suspense>
                </div>
            )}
            {tab === 'settings' && <AppSettings base={base} details={props} />}
        </div>
    );
}

AppShow.layout = (page: ReactNode) => <AppLayout>{page}</AppLayout>;

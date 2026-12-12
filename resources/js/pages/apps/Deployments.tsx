import { router } from '@inertiajs/react';
import { Tooltip } from '@base-ui/react/tooltip';
import { useState } from 'react';

import { DeploymentTimeline } from '@/components/deployment-timeline';
import { LogViewer } from '@/components/logviewer';
import { Badge, Button, ConfirmButton, cx, Empty, Panel } from '@/components/ui';
import { commitSubject, dateTime, deploymentVersion, duration, timeAgo, type Tone } from '@/lib/format';
import { useT } from '@/lib/i18n';

import { type App, type Deployment, isActive } from './detail-types';

const deployTone: Record<Deployment['status'], Tone> = {
    queued: 'muted',
    running: 'warn',
    succeeded: 'accent',
    failed: 'danger',
    cancelled: 'muted',
    rolled_back: 'warn',
};

export function AppDeployments({
    base,
    list,
    page,
    pages,
    currentId,
    busy,
    git,
    selection,
    onOpen,
}: {
    base: string;
    list: Deployment[];
    page: number;
    pages: number;
    currentId: string;
    busy: boolean;
    git: boolean;
    selection: string | null | undefined;
    onOpen: (id: string | null | undefined) => void;
}) {
    const t = useT();
    const selected = selection === undefined ? list[0]?.id : selection;
    return (
        <Panel title={t.app.tabs.deployments}>
            {list.length === 0 ? (
                <Empty title={t.app.noDeployments}>{t.app.noDeploymentsHint}</Empty>
            ) : (
                <ul className="divide-y divide-line">
                    {list.map((d) => {
                        const open = d.id === selected;
                        return (
                            <li key={d.id}>
                                <button
                                    type="button"
                                    onClick={() => onOpen(open ? null : d.id)}
                                    aria-expanded={open}
                                    className={cx(
                                        'flex w-full flex-wrap items-center gap-x-4 gap-y-1 px-4 py-2.5 text-start hover:bg-raised',
                                        open && 'bg-raised',
                                    )}
                                >
                                    <span className="w-24 shrink-0">
                                        <Badge tone={deployTone[d.status]}>{t.app.deployStatus[d.status]}</Badge>
                                    </span>
                                    <span className="min-w-0 flex-1 truncate text-sm">
                                        <DeploymentLabel d={d} />
                                        {d.status === 'running' && d.phase && (
                                            <span className="ms-2 text-xs text-warn">{t.app.phase[d.phase]}…</span>
                                        )}
                                        {d.rollback_of && (
                                            <span className="ms-2 text-xs text-muted">↩ {t.app.rollbackOf}</span>
                                        )}
                                        {d.id === currentId && (
                                            <span className="ms-2 text-xs text-accent">{t.app.live}</span>
                                        )}
                                    </span>
                                    <span className="shrink-0 text-xs text-muted" title={dateTime(d.created_at)}>
                                        {t.app.took(
                                            timeAgo(d.created_at),
                                            duration(d.started_at, isActive(d) ? null : d.finished_at),
                                        )}
                                    </span>
                                    <span
                                        aria-hidden
                                        className={cx(
                                            'shrink-0 text-xs text-muted transition-transform',
                                            open && 'rotate-90',
                                        )}
                                    >
                                        ›
                                    </span>
                                </button>
                                {open && (
                                    <DeploymentDetails
                                        base={base}
                                        deployment={d}
                                        busy={busy}
                                        git={git}
                                        onRolledBack={() => onOpen(undefined)}
                                    />
                                )}
                            </li>
                        );
                    })}
                </ul>
            )}
            {pages > 1 && (
                <nav
                    className="flex items-center justify-between gap-2 border-t border-line px-4 py-2 text-xs text-muted"
                    aria-label={t.app.pagination}
                >
                    <Button
                        variant="ghost"
                        className="h-7 px-3"
                        disabled={page <= 1}
                        onClick={() => {
                            onOpen(null);
                            router.get(`${base}?tab=deployments&page=${page - 1}`, {}, { preserveScroll: true });
                        }}
                    >
                        {t.app.newer}
                    </Button>
                    <span className="tabular-nums">{t.app.pageOf(page, pages)}</span>
                    <Button
                        variant="ghost"
                        className="h-7 px-3"
                        disabled={page >= pages}
                        onClick={() => {
                            onOpen(null);
                            router.get(`${base}?tab=deployments&page=${page + 1}`, {}, { preserveScroll: true });
                        }}
                    >
                        {t.app.older}
                    </Button>
                </nav>
            )}
        </Panel>
    );
}

/** DeploymentLabel names a deployment in the list: a Git commit by the first line of its
 * message (the whole message in a tooltip), anything else by its version. */
function DeploymentLabel({ d }: { d: Deployment }) {
    const subject = commitSubject(d.commit_message);
    if (!subject) return <>{deploymentVersion(d)}</>;
    return (
        <Tooltip.Provider delay={300}>
            <Tooltip.Root>
                <Tooltip.Trigger render={<span />}>
                    {subject}
                    <span className="ms-2 font-mono text-xs text-muted" dir="ltr">
                        {d.commit_sha.slice(0, 7)}
                    </span>
                </Tooltip.Trigger>
                <Tooltip.Portal>
                    <Tooltip.Positioner side="bottom" align="start" sideOffset={6} className="z-50">
                        <Tooltip.Popup className="max-h-80 max-w-[min(32rem,calc(100vw-2rem))] overflow-auto border border-line bg-raised px-3 py-2 text-xs leading-relaxed whitespace-pre-wrap text-fg shadow-sm [overflow-wrap:anywhere]">
                            {d.commit_message}
                            <span className="mt-2 block font-mono text-muted" dir="ltr">
                                {d.commit_sha}
                            </span>
                        </Tooltip.Popup>
                    </Tooltip.Positioner>
                </Tooltip.Portal>
            </Tooltip.Root>
        </Tooltip.Provider>
    );
}

/** DeploymentDetails is what opens under a deployment's row: its actions, timeline and log. */
function DeploymentDetails({
    base,
    deployment,
    busy,
    git,
    onRolledBack,
}: {
    base: string;
    deployment: Deployment;
    busy: boolean;
    git: boolean;
    onRolledBack: () => void;
}) {
    const t = useT();
    const [pending, setPending] = useState<'cancel' | 'rollback' | null>(null);

    function action(name: 'cancel' | 'rollback') {
        setPending(name);
        router.post(
            `${base}/deployments/${deployment.id}/${name}`,
            {},
            {
                preserveScroll: true,
                onSuccess: name === 'rollback' ? onRolledBack : undefined,
                onFinish: () => setPending(null),
            },
        );
    }

    const actions = isActive(deployment) || deployment.can_roll_back;
    return (
        <div className="border-t border-line bg-bg">
            {actions && (
                <div className="flex flex-wrap items-center justify-between gap-2 border-b border-line px-4 py-2">
                    <p className="min-w-0 flex-1 text-xs text-muted">
                        {deployment.can_roll_back && (
                            <>
                                {t.app.rollBackHint}
                                {git && ` ${t.app.rollBackGitNote}`}
                            </>
                        )}
                    </p>
                    <div className="flex items-center gap-2">
                        {isActive(deployment) && (
                            <Button
                                variant="ghost"
                                type="button"
                                title={t.app.cancelDeploymentHint}
                                disabled={pending !== null}
                                onClick={() => action('cancel')}
                            >
                                {t.app.cancelDeployment}
                            </Button>
                        )}
                        {deployment.can_roll_back && (
                            <ConfirmButton
                                variant="ghost"
                                label={t.app.rollBack}
                                confirm={t.app.rollBackConfirm}
                                disabled={busy}
                                pending={pending === 'rollback'}
                                onConfirm={() => action('rollback')}
                            />
                        )}
                    </div>
                </div>
            )}
            {deployment.error && (
                <p
                    className={cx(
                        'border-b border-line px-4 py-2 text-xs',
                        deployment.status === 'cancelled' ? 'text-muted' : 'text-danger',
                    )}
                >
                    {deployment.error}
                </p>
            )}
            <DeploymentTimeline deployment={deployment} />
            {/* The key reopens the stream when another deployment is opened. */}
            <LogViewer key={deployment.id} url={`/deployments/${deployment.id}/log/stream`} />
        </div>
    );
}

// ---- runtime logs ----

export function RuntimeLogs({ app, base }: { app: App; base: string }) {
    const t = useT();
    const [picked, setPicked] = useState(''); // '' = the main container
    if (!app.current_deployment_id) {
        return (
            <Panel>
                <Empty title={t.app.noContainer}>{t.app.noContainerHint}</Empty>
            </Panel>
        );
    }
    // A new deployment, or a stopped container starting again, is a new stream.
    const names = (app.processes ?? []).map((p) => p.name);
    const process = names.includes(picked) ? picked : '';
    const run = `${app.current_deployment_id}:${app.runtime_state === 'running'}:${process}`;
    return (
        <Panel
            title={t.app.containerOutput}
            actions={
                names.length > 0 && (
                    <select
                        aria-label={t.app.processLogSource}
                        value={process}
                        onChange={(e) => setPicked(e.target.value)}
                        className="h-8 border border-line bg-bg px-2 text-xs text-fg"
                    >
                        <option value="">{t.app.processMain}</option>
                        {names.map((n) => (
                            <option key={n} value={n}>
                                {n}
                            </option>
                        ))}
                    </select>
                )
            }
        >
            <LogViewer
                key={run}
                url={`${base}/logs/stream${process ? `?process=${encodeURIComponent(process)}` : ''}`}
                refused={t.app.containerGone}
            />
        </Panel>
    );
}

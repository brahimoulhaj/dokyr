import { Link } from '@inertiajs/react';
import { useQuery } from '@tanstack/react-query';
import { useEffect, useRef, useState } from 'react';

import type { PanelJob } from '@/types';
import { cx } from '@/components/ui';
import { duration, timeAgo } from '@/lib/format';
import { useT } from '@/lib/i18n';
import { agentOperationsQuery, agentOperationTitle } from '@/lib/agents';
import { usePowerDNS } from '@/lib/powerdns';

export type QueueDeployment = {
    id: string;
    app_id: string;
    app_name: string;
    project_id: string;
    status: 'queued' | 'running' | 'succeeded' | 'failed' | 'cancelled' | 'rolled_back';
    image?: string;
    commit_sha?: string;
    error?: string;
    created_at: string;
    started_at?: string | null;
    finished_at?: string | null;
};

function QueueIcon() {
    return (
        <svg
            viewBox="0 0 16 16"
            className="size-4"
            fill="none"
            stroke="currentColor"
            strokeWidth="1.25"
            strokeLinecap="round"
            aria-hidden
        >
            <path d="M2.5 3.5l2.5 1.5-2.5 1.5z" fill="currentColor" stroke="none" />
            <path d="M7.5 5h6M2.5 10h11M2.5 13h8" />
        </svg>
    );
}

export type DatabaseOperation = {
    id: string;
    instance_id: string;
    instance_name: string;
    action: keyof ReturnType<typeof useT>['databases']['operationRunning'];
    status: PanelJob['status'];
    finished_at?: string | null;
    error?: string;
    created_at: string;
    started_at?: string | null;
    engine: string;
    version: string;
};
export function databaseJob(op: DatabaseOperation, t: ReturnType<typeof useT>): PanelJob {
    const tab = ['backup', 'restore'].includes(op.action)
        ? 'backups'
        : ['start', 'stop', 'create', 'restart'].includes(op.action)
          ? 'logs'
          : 'access';
    const labels = op.status === 'succeeded' ? t.databases.operationSucceeded : t.databases.operationRunning;
    const label =
        op.status === 'failed'
            ? t.databases.operationFailed + ' · ' + op.instance_name
            : (labels[op.action]?.(op.instance_name) ?? op.instance_name);
    const step =
        op.status === 'failed'
            ? op.error || t.databases.operationFailed
            : op.status === 'succeeded'
              ? duration(op.started_at ?? null, op.finished_at ?? null)
              : op.engine + ' ' + op.version;
    return {
        ...op,
        kind: 'database.' + op.action,
        label,
        step,
        started_at: op.started_at ?? undefined,
        href: op.action === 'delete' ? '/databases' : `/databases/${op.instance_id}?tab=${tab}`,
    };
}
export function QueueMenu({
    deployments,

    jobs = [],
}: {
    deployments: QueueDeployment[];

    jobs?: PanelJob[];
}) {
    const t = useT();
    const [open, setOpen] = useState(false);
    const wrap = useRef<HTMLDivElement>(null);
    const [, tick] = useState(0);

    useEffect(() => {
        if (!open) return;
        const id = window.setInterval(() => tick((n) => n + 1), 1000);
        const onDown = (e: MouseEvent) => {
            if (wrap.current && !wrap.current.contains(e.target as Node)) setOpen(false);
        };
        const onKey = (e: KeyboardEvent) => {
            if (e.key === 'Escape') setOpen(false);
        };
        document.addEventListener('mousedown', onDown);
        document.addEventListener('keydown', onKey);
        return () => {
            window.clearInterval(id);
            document.removeEventListener('mousedown', onDown);
            document.removeEventListener('keydown', onKey);
        };
    }, [open]);

    const dns = usePowerDNS().data;
    const op = dns?.operation;
    if (op)
        jobs = [
            {
                id: 'dns-' + op.id,
                kind: 'powerdns',
                label: op.enable ? 'Start PowerDNS' : 'Stop PowerDNS',
                href: '/domains',
                step: op.error ?? dns.step ?? '',
                status: !op.finished_at ? 'running' : op.error ? 'failed' : 'succeeded',
                created_at: op.started_at,
                started_at: op.started_at,
            },
            ...jobs,
        ];
    const agents = (useQuery(agentOperationsQuery).data ?? []).filter((o) => o.running);
    jobs = [
        ...jobs,
        ...agents.map((o) => ({
            id: 'agent-' + o.id,
            kind: 'agent.' + o.action,
            label: agentOperationTitle(o),
            href: `/agents/${o.agent_id}`,
            step: o.step || 'Working…',
            status: 'running' as const,
            created_at: o.started_at,
            started_at: o.started_at,
        })),
    ];
    const recent = jobs.filter((j) => j.status === 'succeeded' || j.status === 'failed');
    const entries = [
        ...jobs.filter((j) => j.status === 'running' || j.status === 'queued').map((j) => ({ ...j, ref: j.step })),
        ...deployments.map((d) => ({
            ...d,
            label: d.app_name,
            ref: d.commit_sha ? d.commit_sha.slice(0, 7) : d.image || '',
            href: `/projects/${d.project_id}/apps/${d.app_id}?tab=deployments`,
        })),
    ];
    const count = entries.length;
    const running = entries.some((d) => d.status === 'running');
    const ordered = entries.sort(
        (a, b) =>
            Number(b.status === 'running') - Number(a.status === 'running') || a.created_at.localeCompare(b.created_at),
    );
    let waiting = 0;

    return (
        <div ref={wrap} className="relative">
            <button
                type="button"
                onClick={() => setOpen((v) => !v)}
                aria-expanded={open}
                aria-label={count ? t.shell.queueCount(count) : t.shell.queue}
                title={t.shell.queue}
                className={cx(
                    'relative flex size-8 items-center justify-center border text-muted hover:border-line hover:text-fg',
                    open ? 'border-line text-fg' : 'border-transparent',
                    running && !open && 'text-warn',
                )}
            >
                <QueueIcon />
                {count > 0 && (
                    <span
                        aria-hidden
                        className={cx(
                            'absolute -top-0.5 -end-0.5 flex h-3.5 min-w-3.5 items-center justify-center px-0.5 font-pixel text-[9px] leading-none text-bg',
                            running ? 'bg-warn' : 'bg-muted',
                        )}
                    >
                        {count > 9 ? '9+' : count}
                    </span>
                )}
            </button>
            {open && (
                <div className="absolute end-0 top-10 z-50 w-96 max-w-[calc(100vw-2rem)] border border-line-strong bg-surface text-fg shadow-lg shadow-black/30">
                    <div className="flex items-center justify-between border-b border-line px-4 py-2">
                        <span className="font-pixel text-xs text-muted uppercase">{t.shell.queue}</span>
                        <span className="text-xs text-muted">{count ? t.shell.queueCount(count) : ''}</span>
                    </div>
                    {ordered.length === 0 && recent.length === 0 ? (
                        <p className="px-4 py-6 text-center text-sm text-muted">{t.shell.queueEmpty}</p>
                    ) : (
                        <ul className="max-h-96 divide-y divide-line overflow-y-auto">
                            {ordered.map((d) => {
                                const isRunning = d.status === 'running';
                                const position = isRunning ? 0 : ++waiting;
                                const ref = d.ref;
                                return (
                                    <li key={d.id}>
                                        <Link
                                            href={d.href}
                                            onClick={() => setOpen(false)}
                                            className="flex items-center gap-3 px-4 py-2.5 hover:bg-raised focus-visible:bg-raised focus-visible:outline-none"
                                        >
                                            <span className="flex w-5 shrink-0 justify-center" aria-hidden>
                                                {isRunning ? (
                                                    <span className="size-3 animate-spin rounded-full border-2 border-warn border-t-transparent motion-reduce:animate-none" />
                                                ) : (
                                                    <span className="font-pixel text-xs text-muted">{position}</span>
                                                )}
                                            </span>
                                            <span className="min-w-0 flex-1">
                                                <span className="block truncate text-sm">{d.label}</span>
                                                <span className="block truncate text-xs text-muted">
                                                    {[
                                                        ref,
                                                        isRunning
                                                            ? t.overview.runningFor(
                                                                  duration(d.started_at ?? d.created_at, null),
                                                              )
                                                            : t.overview.queuedFor(timeAgo(d.created_at)),
                                                    ]
                                                        .filter(Boolean)
                                                        .join(' · ')}
                                                </span>
                                            </span>
                                            <span aria-hidden className="shrink-0 text-xs text-muted rtl:-scale-x-100">
                                                ›
                                            </span>
                                        </Link>
                                    </li>
                                );
                            })}
                            {recent.map((j) => (
                                <li key={j.id}>
                                    <Link
                                        href={j.href}
                                        onClick={() => setOpen(false)}
                                        className="block px-4 py-2.5 hover:bg-raised"
                                    >
                                        <span className="block truncate text-sm">{j.label}</span>
                                        <span
                                            className={cx(
                                                'block text-xs',
                                                j.status === 'failed' ? 'text-danger' : 'text-accent',
                                            )}
                                        >
                                            {j.step} · {timeAgo(j.created_at)}
                                        </span>
                                    </Link>
                                </li>
                            ))}
                        </ul>
                    )}
                </div>
            )}
        </div>
    );
}

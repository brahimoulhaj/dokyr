import { Link } from '@inertiajs/react';
import { useEffect, useRef, useState } from 'react';

import { cx } from '@legacy/components/ui';
import { duration, timeAgo } from '@legacy/lib/format';
import { useT } from '@legacy/lib/i18n';

import type { QueueDeployment } from '@/components/QueueMenu';

type Ended = { d: QueueDeployment; done: QueueDeployment };

const endedMs: Partial<Record<QueueDeployment['status'], number>> = {
    succeeded: 8000,
    cancelled: 5000,
};

export function DeployToasts({ deployments }: { deployments: QueueDeployment[] }) {
    const t = useT();
    const seen = useRef(new Map<string, QueueDeployment>());
    const [ended, setEnded] = useState<Ended[]>([]);

    const dismiss = (id: string) => setEnded((list) => list.filter((e) => e.d.id !== id));

    useEffect(() => {
        const now = new Set(deployments.map((d) => d.id));
        for (const d of deployments) seen.current.set(d.id, d);
        for (const [id, d] of seen.current) {
            if (now.has(id)) continue;
            seen.current.delete(id);
            fetch(`/queue/deployments/${id}`, {
                credentials: 'same-origin',
                headers: { Accept: 'application/json' },
            })
                .then(async (res) => {
                    if (!res.ok) return null;
                    return (await res.json()) as QueueDeployment;
                })
                .then((done) => {
                    if (!done) return;
                    setEnded((list) => [...list.filter((e) => e.d.id !== id), { d, done }]);
                    const ms = endedMs[done.status];
                    if (ms) window.setTimeout(() => dismiss(id), ms);
                })
                .catch(() => undefined);
        }
    }, [deployments]);

    if (deployments.length === 0 && ended.length === 0) return null;

    return (
        <aside
            aria-label={t.overview.toasts}
            className="pointer-events-none fixed inset-x-0 bottom-4 z-40 flex flex-col items-center gap-2 px-4"
        >
            {deployments.map((d) => (
                <div
                    key={d.id}
                    className="pointer-events-auto flex w-full max-w-md items-center gap-3 border border-line-strong bg-surface px-4 py-2.5 text-sm text-fg shadow-lg"
                >
                    <span
                        aria-hidden
                        className={cx(
                            'size-2 shrink-0 rounded-full',
                            d.status === 'running' ? 'animate-pulse bg-warn motion-reduce:animate-none' : 'bg-muted',
                        )}
                    />
                    <div className="min-w-0 flex-1">
                        <p className="truncate font-medium">{d.app_name}</p>
                        <p className="truncate text-xs text-muted">
                            {d.status === 'running'
                                ? t.overview.runningFor(duration(d.started_at ?? d.created_at, null))
                                : t.overview.queuedFor(timeAgo(d.created_at))}
                        </p>
                    </div>
                    <Link
                        href={`/projects/${d.project_id}/apps/${d.app_id}?tab=deployments`}
                        className="shrink-0 text-xs text-accent hover:underline"
                    >
                        {t.overview.viewDeployment}
                    </Link>
                </div>
            ))}
            {ended.map(({ d, done }) => {
                const ok = done.status === 'succeeded';
                const failed = done.status === 'failed';
                return (
                    <div
                        key={d.id}
                        className="pointer-events-auto flex w-full max-w-md items-center gap-3 border border-line-strong bg-surface px-4 py-2.5 text-sm text-fg shadow-lg"
                    >
                        <span
                            aria-hidden
                            className={cx(
                                'size-2 shrink-0 rounded-full',
                                ok ? 'bg-accent' : failed ? 'bg-danger' : 'bg-muted',
                            )}
                        />
                        <div className="min-w-0 flex-1">
                            <p className="truncate font-medium">{d.app_name}</p>
                            <p className="truncate text-xs text-muted">{done.error || done.status}</p>
                        </div>
                        <button
                            type="button"
                            onClick={() => dismiss(d.id)}
                            className="shrink-0 text-xs text-muted hover:text-fg"
                        >
                            {t.overview.dismiss}
                        </button>
                    </div>
                );
            })}
        </aside>
    );
}

import { useLiveReload } from '@/lib/live';
import { useState } from 'react';
import { Link, router } from '@inertiajs/react';
import { X } from '@phosphor-icons/react/dist/csr/X';
import { ConfirmModal } from '@/components/confirm-dialog';
import { ServerBadges, useServers } from '@/components/app-placement';
import { VpcLabel } from '@/components/vpc';
import { Badge, Field, cx } from '@/components/ui';
import { useCan } from '@/lib/can';
import { useT } from '@/lib/i18n';
import { appStatus, appSource } from '@/lib/format';
import { postJSON, confirmWithPasskey } from '@/lib/passkeys';
import type { AppItem as App } from './Show';
import type { Route } from './RoutingBoard';
type BulkAction = 'deploy' | 'start' | 'stop' | 'restart' | 'delete';

/** The project's apps, with checkboxes to act on several at once. */
export function AppList({
    projectId,
    apps,
    routes,
    hasPasskey,
}: {
    hasPasskey: boolean;
    projectId: string;
    apps: App[];
    routes: Route[];
}) {
    const servers = useServers();
    const t = useT();
    const can = useCan();
    useLiveReload('apps', 'apps');

    const [asking, setAsking] = useState<BulkAction | null>(null);
    const [busy, setBusy] = useState(false);
    const [password, setPassword] = useState('');
    const [report, setReport] = useState('');
    const [picked, setPicked] = useState<ReadonlySet<string>>(new Set());
    // An app deleted meanwhile leaves the selection with the list.
    const chosen = apps.filter((a) => picked.has(a.id));
    const running = chosen.filter((a) => a.current_deployment_id && a.desired_state === 'running');
    // What each action applies to: an app never deployed has nothing to start or stop.
    const targets: Record<BulkAction, App[]> = {
        deploy: chosen,
        restart: running,
        stop: running,
        start: chosen.filter((a) => a.current_deployment_id && a.desired_state === 'stopped'),
        delete: chosen,
    };

    async function run(name: BulkAction, passkey = false) {
        if (busy) return;
        setBusy(true);
        setPassword('');
        setAsking(null);
        const list = targets[name];
        const failed: App[] = [];
        if (name === 'delete') {
            try {
                if (passkey) await confirmWithPasskey();
                const result = await postJSON<{ failed: string[] }>(
                    `/projects/${projectId}/apps`,
                    { ids: list.map((a) => a.id), password: passkey ? '' : password },
                    'DELETE',
                );
                failed.push(...list.filter((a) => result.failed.includes(a.id)));
            } catch (err) {
                setReport(err instanceof Error ? err.message : t.project.bulk.delete.fail(list.length, list.length));
                setBusy(false);
                return;
            }
        } else
            for (const app of list) {
                const base = `/projects/${projectId}/apps/${app.id}`;
                try {
                    await postJSON(base + '/' + name + '?bulk=1');
                } catch {
                    failed.push(app);
                }
            }
        const m = t.project.bulk[name];
        setReport(
            failed.length
                ? m.fail(failed.length, list.length) + ' ' + failed.map((a) => a.name).join(', ')
                : m.done(list.length),
        );
        setPicked(new Set(failed.map((a) => a.id)));
        router.reload({ onFinish: () => setBusy(false) });
    }
    const toggle = (id: string, on: boolean) =>
        setPicked((old) => {
            const next = new Set(old);
            if (on) next.add(id);
            else next.delete(id);
            return next;
        });
    const all = chosen.length === apps.length;

    const names = (list: App[]) => (
        <span dir="ltr" className="mt-3 block max-h-40 overflow-y-auto border-s-2 border-line-strong ps-3 text-fg">
            {list.map((a) => (
                <span key={a.id} className="block truncate">
                    {a.name}
                </span>
            ))}
        </span>
    );
    const act = (name: BulkAction, label: string) => (
        <button
            type="button"
            disabled={busy || targets[name].length === 0}
            onClick={() => setAsking(name)}
            className={cx(
                'h-11 shrink-0 px-3.5 text-sm transition-colors disabled:cursor-not-allowed disabled:opacity-35',
                name === 'delete'
                    ? 'text-danger enabled:hover:bg-danger enabled:hover:text-bg'
                    : 'text-muted enabled:hover:bg-raised enabled:hover:text-fg',
            )}
        >
            {label}
        </button>
    );
    const ask = asking && asking !== 'delete' ? asking : null;

    return (
        <>
            {report && (
                <p role="status" className="px-4 py-2 text-sm">
                    {report}
                </p>
            )}
            <label className="flex cursor-pointer items-center gap-3 border-b border-line px-4 py-2.5 text-xs text-muted">
                <input
                    type="checkbox"
                    className="accent-[var(--color-accent)]"
                    checked={all}
                    ref={(el) => {
                        if (el) el.indeterminate = chosen.length > 0 && !all;
                    }}
                    onChange={(e) => setPicked(new Set(e.target.checked ? apps.map((a) => a.id) : []))}
                />
                {chosen.length > 0 ? t.project.selected(chosen.length) : t.project.selectAll}
            </label>
            <ul className="divide-y divide-line">
                {apps.map((a) => (
                    <AppRow
                        projectId={projectId}
                        servers={servers.error ? undefined : servers.data}
                        key={a.id}
                        app={a}
                        routes={routes.filter((r) => r.app_id === a.id)}
                        picked={picked.has(a.id)}
                        onPick={(on) => toggle(a.id, on)}
                    />
                ))}
            </ul>

            {chosen.length > 0 && (
                <div className="bulk-bar pointer-events-none fixed inset-x-0 bottom-5 z-30 flex justify-center px-4">
                    <div
                        role="toolbar"
                        aria-label={t.project.bulkActions}
                        className="pointer-events-auto flex max-w-full animate-[stack-in_220ms_cubic-bezier(.2,.8,.3,1)] items-stretch border border-line-strong bg-surface shadow-[5px_5px_0_0_rgb(0_0_0/0.3)] motion-reduce:animate-none"
                    >
                        <span
                            className="flex shrink-0 items-center gap-2.5 bg-accent ps-3 pe-3.5 text-accent-fg"
                            aria-live="polite"
                        >
                            <span className="font-pixel text-base leading-none tabular-nums">
                                {String(chosen.length).padStart(2, '0')}
                            </span>
                            <span className="font-pixel text-[10px] uppercase leading-none">
                                {busy ? t.common.working : t.project.selectedLabel}
                            </span>
                        </span>
                        <div className="flex min-w-0 items-stretch divide-x divide-line overflow-x-auto">
                            {act(
                                'deploy',
                                chosen.every((a) => a.current_deployment_id) ? t.app.redeploy : t.app.deploy,
                            )}
                            {act('restart', t.app.restart)}
                            {act('stop', t.app.stop)}
                            {act('start', t.app.start)}
                            {can.remove && act('delete', t.project.bulkDelete)}
                        </div>
                        <button
                            type="button"
                            disabled={busy}
                            onClick={() => setPicked(new Set())}
                            aria-label={t.project.clearSelection}
                            title={t.project.clearSelection}
                            className="flex w-11 shrink-0 items-center justify-center border-s border-line-strong text-muted transition-colors hover:bg-raised hover:text-fg disabled:opacity-35"
                        >
                            <X size={15} aria-hidden />
                        </button>
                    </div>
                </div>
            )}

            {ask && (
                <ConfirmModal
                    open
                    onOpenChange={(open) => {
                        if (!open) setAsking(null);
                    }}
                    title={t.project.bulkConfirm[ask].title(targets[ask].length)}
                    message={
                        <>
                            {t.project.bulkConfirm[ask].hint}
                            {names(targets[ask])}
                        </>
                    }
                    confirm={
                        ask === 'deploy'
                            ? chosen.every((a) => a.current_deployment_id)
                                ? t.app.redeploy
                                : t.app.deploy
                            : t.app[ask]
                    }
                    tone={ask === 'stop' ? 'danger' : 'primary'}
                    onConfirm={() => void run(ask)}
                />
            )}
            {asking === 'delete' && (
                <ConfirmModal
                    open
                    onOpenChange={(open) => {
                        if (!open) {
                            setAsking(null);
                            setPassword('');
                        }
                    }}
                    title={t.project.bulkDeleteTitle(targets.delete.length)}
                    confirm={t.project.bulkDeleteConfirm(targets.delete.length)}
                    message={
                        <>
                            {t.project.bulkDeleteHint}
                            {names(targets.delete)}
                            <Field
                                type="password"
                                name="password"
                                label={t.common.password}
                                value={password}
                                onChange={(e) => setPassword(e.target.value)}
                            />
                            {hasPasskey && (
                                <button
                                    type="button"
                                    className="text-accent underline"
                                    onClick={() => void run('delete', true)}
                                >
                                    {t.security.confirmWithPasskey}
                                </button>
                            )}
                        </>
                    }
                    onConfirm={() => void run('delete')}
                />
            )}
        </>
    );
}
function AppRow({
    projectId,
    app,
    routes,
    picked,
    onPick,
    servers,
}: {
    servers: ReturnType<typeof useServers>['data'];
    projectId: string;
    app: App;
    routes: Route[];
    picked: boolean;
    onPick: (on: boolean) => void;
}) {
    const t = useT();
    const status = appStatus(app, false);
    return (
        <li className={cx('flex items-center gap-2 pe-4', picked && 'bg-raised')}>
            <label className="flex cursor-pointer items-center self-stretch ps-4">
                <input
                    type="checkbox"
                    className="accent-[var(--color-accent)]"
                    checked={picked}
                    onChange={(e) => onPick(e.target.checked)}
                    aria-label={t.project.selectApp(app.name)}
                />
            </label>
            <Link
                href={`/projects/${projectId}/apps/${app.id}`}
                className="flex min-w-0 flex-1 flex-wrap items-center justify-between gap-x-6 gap-y-1 px-4 py-3 hover:bg-raised"
            >
                <span className="min-w-0">
                    <span className="flex flex-wrap items-center gap-2">
                        <span className="truncate text-sm">{app.name}</span>
                        <VpcLabel value={app.vpc} />
                        <ServerBadges data={servers} id={app.id} />
                    </span>
                    <span className="block truncate text-xs text-muted">
                        <span dir="ltr">{appSource(app)}</span> · {t.project.port(app.port)}
                    </span>
                    {routes.length > 0 && (
                        <span dir="ltr" className="block truncate text-xs text-muted">
                            {routes.map((r) => r.url.replace(/^https?:\/\//, '')).join('  ·  ')}
                        </span>
                    )}
                </span>
                <Badge tone={status.tone}>{status.label}</Badge>
            </Link>
            <Link
                href={`/projects/${projectId}/apps/${app.id}?tab=terminal`}
                className="shrink-0 border border-line px-2 py-1.5 text-xs text-muted hover:border-accent hover:text-accent"
                aria-label={`${t.terminal.title}: ${app.name}`}
            >
                <span aria-hidden className="me-1 font-mono">
                    &gt;_
                </span>
                {t.terminal.title}
            </Link>
        </li>
    );
}

import { router } from '@inertiajs/react';
import { useEffect, useState } from 'react';

import { ActionsMenu } from '@/components/actions-menu';
import { ConfirmModal } from '@/components/confirm-dialog';
import { Badge, Button, ErrorNote, Panel } from '@/components/ui';
import { useCan } from '@/lib/can';
import { dateTime, formatBytes, timeAgo } from '@/lib/format';
import { useT } from '@/lib/i18n';

type VolumeBackup = {
    id: string;
    volume: string;
    s3_connection_id: string;
    size: number;
    status: string;
    error: string;
    created_at: string;
};
export type VolumeBackups = { volumes: string[]; backups: VolumeBackup[]; storage: { id: string; name: string }[] };

/** Backups of the app's named volumes: take one, restore one, delete one. */
export function VolumeBackupsPanel({ base, data }: { base: string; data: VolumeBackups }) {
    const t = useT();
    const tv = t.volumeBackups;
    const can = useCan();
    const { volumes, storage, backups } = data;
    const [volume, setVolume] = useState('');
    const [connection, setConnection] = useState('');
    const [restoring, setRestoring] = useState<VolumeBackup | null>(null);
    const [removing, setRemoving] = useState<VolumeBackup | null>(null);
    const [pending, setPending] = useState(false);
    const [error, setError] = useState('');
    const chosenVolume = volume || volumes[0] || '';
    const chosenConnection = connection || storage[0]?.id || '';
    const running = backups.some((b) => b.status === 'running');
    useEffect(() => {
        if (!running) return;
        const timer = window.setInterval(() => router.reload({ only: ['volume_backups'], showProgress: false }), 3000);
        return () => window.clearInterval(timer);
    }, [running]);
    function action(method: 'post' | 'delete', path: string, body: Record<string, string> = {}) {
        setPending(true);
        setError('');
        router.visit(`${base}/volume-backups${path}?section=volumes`, {
            method,
            data: body,
            preserveScroll: true,
            onError: (errors) => setError(Object.values(errors)[0] ?? ''),
            onFinish: () => setPending(false),
        });
    }
    const select = 'block h-9 w-full border border-line bg-bg px-3 text-sm text-fg';
    return (
        <Panel title={tv.title}>
            {error && (
                <div className="p-4">
                    <ErrorNote>{error}</ErrorNote>
                </div>
            )}
            <p className="border-b border-line px-4 py-3 text-xs text-muted">{tv.intro}</p>
            {volumes.length === 0 ? (
                <p className="px-4 py-6 text-center text-sm text-muted">{tv.noVolumes}</p>
            ) : storage.length === 0 ? (
                <p className="px-4 py-6 text-center text-sm text-muted">{tv.noStorage}</p>
            ) : (
                <div className="flex flex-wrap items-end gap-3 border-b border-line px-4 py-3">
                    <label className="min-w-40 flex-1 space-y-1.5 text-xs text-muted">
                        <span>{tv.volume}</span>
                        <select
                            dir="ltr"
                            className={select}
                            value={chosenVolume}
                            onChange={(e) => setVolume(e.target.value)}
                        >
                            {volumes.map((v) => (
                                <option key={v} value={v}>
                                    {v}
                                </option>
                            ))}
                        </select>
                    </label>
                    <label className="min-w-40 flex-1 space-y-1.5 text-xs text-muted">
                        <span>{tv.storage}</span>
                        <select
                            className={select}
                            value={chosenConnection}
                            onChange={(e) => setConnection(e.target.value)}
                        >
                            {storage.map((c) => (
                                <option key={c.id} value={c.id}>
                                    {c.name}
                                </option>
                            ))}
                        </select>
                    </label>
                    <Button
                        type="button"
                        disabled={pending}
                        onClick={() => action('post', '', { volume: chosenVolume, s3_connection_id: chosenConnection })}
                    >
                        {pending ? tv.starting : tv.backUp}
                    </Button>
                </div>
            )}
            {backups.length === 0 ? (
                volumes.length > 0 &&
                storage.length > 0 && <p className="px-4 py-6 text-center text-sm text-muted">{tv.none}</p>
            ) : (
                <div className="overflow-x-auto">
                    <table className="w-full text-sm">
                        <thead className="text-xs text-muted">
                            <tr className="border-b border-line">
                                <th className="px-4 py-2 text-start font-normal">{tv.volume}</th>
                                <th className="px-4 py-2 text-start font-normal">{tv.made}</th>
                                <th className="px-4 py-2 text-end font-normal">{tv.size}</th>
                                <th className="px-4 py-2">
                                    <span className="sr-only">{tv.actions}</span>
                                </th>
                            </tr>
                        </thead>
                        <tbody>
                            {backups.map((b) => (
                                <tr key={b.id} className="border-b border-line last:border-0">
                                    <td className="max-w-[16rem] px-4 py-2">
                                        <span className="flex flex-wrap items-center gap-2">
                                            <code dir="ltr" className="truncate text-xs">
                                                {b.volume}
                                            </code>
                                            <Badge
                                                tone={
                                                    b.status === 'failed'
                                                        ? 'danger'
                                                        : b.status === 'running'
                                                          ? 'warn'
                                                          : 'muted'
                                                }
                                            >
                                                {tv.status[b.status as keyof typeof tv.status] ?? b.status}
                                            </Badge>
                                        </span>
                                        {b.error && (
                                            <p className="mt-0.5 text-xs text-danger [overflow-wrap:anywhere]">
                                                {b.error}
                                            </p>
                                        )}
                                    </td>
                                    <td className="px-4 py-2 text-muted" title={dateTime(b.created_at)}>
                                        {timeAgo(b.created_at)}
                                    </td>
                                    <td className="px-4 py-2 text-end text-muted">
                                        {b.status === 'ready' ? formatBytes(b.size) : '—'}
                                    </td>
                                    <td className="px-4 py-2 text-end">
                                        {can.remove && b.status !== 'running' && (
                                            <ActionsMenu
                                                label={tv.actions}
                                                ariaLabel={`${tv.actions}: ${b.volume} ${dateTime(b.created_at)}`}
                                                items={[
                                                    ...(b.status === 'ready'
                                                        ? [
                                                              {
                                                                  label: tv.restore,
                                                                  danger: true,
                                                                  onSelect: () => setRestoring(b),
                                                              },
                                                          ]
                                                        : []),
                                                    { label: tv.remove, danger: true, onSelect: () => setRemoving(b) },
                                                ]}
                                            />
                                        )}
                                    </td>
                                </tr>
                            ))}
                        </tbody>
                    </table>
                </div>
            )}
            {restoring && (
                <ConfirmModal
                    open
                    onOpenChange={(o) => {
                        if (!o) setRestoring(null);
                    }}
                    title={tv.restoreTitle}
                    confirm={tv.restoreConfirm}
                    message={tv.restoreMessage(restoring.volume, timeAgo(restoring.created_at))}
                    onConfirm={() => action('post', `/${restoring.id}/restore`)}
                />
            )}
            {removing && (
                <ConfirmModal
                    open
                    onOpenChange={(o) => {
                        if (!o) setRemoving(null);
                    }}
                    title={tv.removeTitle}
                    confirm={tv.remove}
                    message={tv.removeMessage(removing.volume, timeAgo(removing.created_at))}
                    onConfirm={() => action('delete', `/${removing.id}`)}
                />
            )}
        </Panel>
    );
}

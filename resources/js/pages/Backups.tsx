import { Head, Link, useForm, usePage, router } from '@inertiajs/react';
import { useEffect, useState, type FormEvent, type ReactNode } from 'react';
import { ActionsMenu } from '@/components/actions-menu';
import { ConfirmDialog, ConfirmModal } from '@/components/confirm-dialog';
import { Sheet, SheetActions } from '@/components/sheet';
import { Button, CheckOption, Empty, ErrorNote, Field, Panel, PageHeader } from '@/components/ui';
import { dateTime, formatBytes, timeAgo } from '@/lib/format';
import { useT } from '@/lib/i18n';
import { requestJob } from '@/lib/json';
import { DatabaseSelect } from './databases/Index';
import AppLayout from '@/layouts/AppLayout';
type Props = {
    backup: PanelBackup;
    connections: { id: string; name: string; bucket: string }[];
    files: BackupObject[] | null;
    list_error: string;
    owner: boolean;
    orphans: Orphan[];
};
type Status = {
    last_run_at: string | null;
    last_success_at: string | null;
    last_error: string;
    last_key: string;
    last_size: number;
};
type PanelBackup = {
    enabled: boolean;
    s3_connection_id: string;
    schedule: string;
    keep: number;
    has_passphrase: boolean;
    configured: boolean;
    next_run_at: string | null;
    status: Status;
    running: boolean;
};
type BackupObject = { key: string; name: string; size: number; last_modified: string };
type RestoreInfo = {
    name: string;
    created_at: string;
    panel_version: string;
    schema_version: number;
    restarting: boolean;
};

const presets = { daily: '0 3 * * *', sixHours: '0 */6 * * *', weekly: '0 3 * * 0' } as const;
type Preset = keyof typeof presets | 'custom';

/** Backs up the panel's own database and key to S3, on a schedule or on demand. */
export default function Backups({ backup: data, connections, files, list_error, owner: isOwner, orphans }: Props) {
    const t = useT();
    const tb = t.settingsBackup;
    const run = useForm({});

    useEffect(() => {
        if (!data.running) return;
        const timer = setInterval(() => router.reload({ only: ['backup', 'files', 'list_error'] }), 2000);
        return () => clearInterval(timer);
    }, [data.running]);
    const [editing, setEditing] = useState(false);
    const [restoring, setRestoring] = useState(false);
    const [restoreTarget, setRestoreTarget] = useState<BackupObject | null>(null);
    const connection = connections.find((s) => s.id === data?.s3_connection_id);
    const noStorage = connections.length === 0;

    return (
        <div className="space-y-6">
            <Head title={tb.title} />
            <PageHeader title={tb.title} />
            {run.hasErrors && <ErrorNote>{(Object.values(run.errors) as string[])[0]}</ErrorNote>}
            <Panel
                title={tb.panelTitle}
                actions={
                    data && (
                        <div className="flex flex-wrap gap-2">
                            {data.configured && (
                                <Button type="button" variant="ghost" onClick={() => setRestoring(true)}>
                                    {tb.restore}
                                </Button>
                            )}
                            <Button type="button" variant="ghost" disabled={noStorage} onClick={() => setEditing(true)}>
                                {data.configured ? tb.edit : tb.setUp}
                            </Button>
                            {data.configured && (
                                <Button
                                    type="button"
                                    disabled={run.processing || data.running}
                                    onClick={() => run.post('/backups/run')}
                                >
                                    {run.processing || data.running ? t.common.working : tb.runNow}
                                </Button>
                            )}
                        </div>
                    )
                }
            >
                {!data.configured ? (
                    <div className="p-4 text-sm text-muted">
                        {noStorage ? (
                            <Link className="text-accent" href="/storage?tab=connections">
                                {tb.noStorage}
                            </Link>
                        ) : (
                            tb.notSetUp
                        )}
                    </div>
                ) : (
                    <dl className="grid gap-x-6 gap-y-3 p-4 text-sm sm:grid-cols-2">
                        <Row label={tb.storage}>{connection ? `${connection.name} · ${connection.bucket}` : '—'}</Row>
                        <Row label={tb.schedule}>
                            {data.enabled ? (
                                <>
                                    <code dir="ltr">{data.schedule}</code> UTC
                                    {data.next_run_at && (
                                        <span className="text-muted">
                                            {' '}
                                            · {tb.nextRun} {dateTime(data.next_run_at)}
                                        </span>
                                    )}
                                </>
                            ) : (
                                tb.scheduleOff
                            )}
                        </Row>
                        <Row label={tb.keep}>{tb.keepValue(data.keep)}</Row>
                        <Row label={tb.lastBackup}>
                            {data.status.last_success_at ? (
                                <span title={dateTime(data.status.last_success_at)}>
                                    {timeAgo(data.status.last_success_at)} · {formatBytes(data.status.last_size)}
                                </span>
                            ) : (
                                tb.never
                            )}
                        </Row>
                        {data.status.last_error && data.status.last_run_at !== data.status.last_success_at && (
                            <div className="sm:col-span-2">
                                <ErrorNote>
                                    {tb.lastFailed} ({timeAgo(data.status.last_run_at)}): {data.status.last_error}
                                </ErrorNote>
                            </div>
                        )}
                    </dl>
                )}
            </Panel>

            {data?.s3_connection_id && (
                <Panel title={tb.backups}>
                    {list_error ? (
                        <div className="p-4">
                            <ErrorNote>{list_error}</ErrorNote>
                        </div>
                    ) : !files || files.length === 0 ? (
                        <Empty title={tb.noBackups} />
                    ) : (
                        <div className="overflow-x-auto">
                            <table className="w-full text-sm">
                                <thead className="text-start text-xs text-muted">
                                    <tr className="border-b border-line">
                                        <th className="px-4 py-2 text-start font-normal">{tb.name}</th>
                                        <th className="px-4 py-2 text-start font-normal">{tb.created}</th>
                                        <th className="px-4 py-2 text-end font-normal">{tb.size}</th>
                                        <th className="px-4 py-2">
                                            <span className="sr-only">{tb.actions}</span>
                                        </th>
                                    </tr>
                                </thead>
                                <tbody>
                                    {files.map((b) => (
                                        <tr key={b.key} className="border-b border-line last:border-0">
                                            <td className="px-4 py-2">
                                                <code dir="ltr" className="text-xs">
                                                    {b.name}
                                                </code>
                                            </td>
                                            <td className="px-4 py-2 text-muted" title={dateTime(b.last_modified)}>
                                                {timeAgo(b.last_modified)}
                                            </td>
                                            <td className="px-4 py-2 text-end text-muted">{formatBytes(b.size)}</td>
                                            <td className="px-4 py-2 text-end">
                                                <ActionsMenu
                                                    label={tb.actions}
                                                    ariaLabel={`${tb.actions}: ${b.name}`}
                                                    items={[
                                                        {
                                                            label: tb.download,
                                                            onSelect: () => {
                                                                window.location.href = `/backups/files/${encodeURIComponent(b.name)}`;
                                                            },
                                                        },
                                                        ...(isOwner
                                                            ? [
                                                                  {
                                                                      label: tb.restoreAction,
                                                                      danger: true,
                                                                      onSelect: () => setRestoreTarget(b),
                                                                  },
                                                              ]
                                                            : []),
                                                    ]}
                                                />
                                            </td>
                                        </tr>
                                    ))}
                                </tbody>
                            </table>
                        </div>
                    )}
                </Panel>
            )}

            <OrphanContainers orphans={orphans} />

            <Sheet open={editing} onOpenChange={setEditing} title={tb.sheetTitle} description={tb.sheetDescription}>
                {data && <BackupForm current={data} onDone={() => setEditing(false)} />}
            </Sheet>
            <Sheet
                open={restoring}
                onOpenChange={setRestoring}
                title={tb.restoreTitle}
                description={tb.restoreDescription}
            >
                <RestoreSteps example={files?.[0]?.name} />
            </Sheet>
            <Sheet
                open={!!restoreTarget}
                onOpenChange={(open) => {
                    if (!open) setRestoreTarget(null);
                }}
                title={tb.restoreSheetTitle}
                description={tb.restoreSheetDescription}
            >
                {restoreTarget && (
                    <RestoreBackup
                        key={restoreTarget.key}
                        backup={restoreTarget}
                        onDone={() => setRestoreTarget(null)}
                    />
                )}
            </Sheet>
        </div>
    );
}

type Orphan = { id: string; name: string; image: string; kind: string; state: string; created_at: string };

Backups.layout = (page: ReactNode) => <AppLayout>{page}</AppLayout>;
function OrphanContainers({ orphans }: { orphans: Orphan[] }) {
    const tb = useT().settingsBackup;
    const remove = useForm({});
    if (!orphans?.length) return null;
    return (
        <Panel title={tb.orphansTitle}>
            {remove.hasErrors && <ErrorNote>{(Object.values(remove.errors) as string[])[0]}</ErrorNote>}
            <p className="border-b border-line px-4 py-3 text-xs text-muted">{tb.orphansIntro}</p>
            <div className="overflow-x-auto">
                <table className="w-full text-sm">
                    <thead className="text-start text-xs text-muted">
                        <tr className="border-b border-line">
                            <th className="px-4 py-2 text-start font-normal">{tb.orphanContainer}</th>
                            <th className="px-4 py-2 text-start font-normal">{tb.orphanState}</th>
                            <th className="px-4 py-2 text-start font-normal">{tb.created}</th>
                            <th className="px-4 py-2">
                                <span className="sr-only">{tb.actions}</span>
                            </th>
                        </tr>
                    </thead>
                    <tbody>
                        {orphans.map((c) => (
                            <tr key={c.id} className="border-b border-line last:border-0">
                                <td className="max-w-[18rem] px-4 py-2 sm:max-w-md">
                                    <code dir="ltr" className="block truncate text-xs" title={c.name}>
                                        {c.name}
                                    </code>
                                    <div className="mt-0.5 truncate text-xs text-muted" title={c.image}>
                                        {tb.orphanKind(c.kind)} ·{' '}
                                        <span dir="ltr">
                                            {c.image.startsWith('sha256:') ? c.image.slice(0, 19) : c.image}
                                        </span>
                                    </div>
                                </td>
                                <td className="px-4 py-2 text-muted" dir="ltr">
                                    {c.state}
                                </td>
                                <td className="px-4 py-2 text-muted" title={dateTime(c.created_at)}>
                                    {timeAgo(c.created_at)}
                                </td>
                                <td className="px-4 py-2 text-end">
                                    <ConfirmDialog
                                        label={tb.orphanRemove}
                                        title={tb.orphanRemoveTitle}
                                        message={tb.orphanRemoveMessage(c.name)}
                                        confirm={tb.orphanRemove}
                                        pending={remove.processing}
                                        disabled={remove.processing}
                                        onConfirm={() => remove.delete('/backups/orphans/' + encodeURIComponent(c.id))}
                                    />
                                </td>
                            </tr>
                        ))}
                    </tbody>
                </table>
            </div>
        </Panel>
    );
}

function Row({ label, children }: { label: string; children: React.ReactNode }) {
    return (
        <div className="min-w-0">
            <dt className="text-xs text-muted">{label}</dt>
            <dd className="mt-0.5 truncate">{children}</dd>
        </div>
    );
}

function BackupForm({ current, onDone }: { current: PanelBackup; onDone: () => void }) {
    const t = useT();
    const tb = t.settingsBackup;
    const { connections } = usePage<Props>().props;
    const initialPreset = (Object.entries(presets).find(([, cron]) => cron === current.schedule)?.[0] ??
        'custom') as Preset;
    const [enabled, setEnabled] = useState(current.configured ? current.enabled : true);
    const [connection, setConnection] = useState(current.s3_connection_id);
    const [preset, setPreset] = useState<Preset>(initialPreset);
    const [cron, setCron] = useState(current.schedule);
    const [keep, setKeep] = useState(String(current.keep));
    const [passphrase, setPassphrase] = useState('');
    const [confirm, setConfirm] = useState('');
    useEffect(() => {
        if (!connection && connections[0]) setConnection(connections[0].id);
    }, [connection, connections]);

    const save = useForm({ enabled, s3_connection_id: connection, schedule: cron, keep: Number(keep), passphrase: '' });
    const mismatch = passphrase !== '' && confirm !== '' && passphrase !== confirm;
    const needsPassphrase = !current.has_passphrase && passphrase === '';

    function submit(e: FormEvent) {
        e.preventDefault();
        if (passphrase !== confirm || needsPassphrase) return;
        save.transform(() => ({
            enabled,
            s3_connection_id: connection,
            schedule: preset === 'custom' ? cron.trim() : presets[preset],
            keep: Number(keep),
            passphrase,
        }));
        save.put('/backups', { onSuccess: onDone });
    }

    return (
        <form onSubmit={submit} className="space-y-5 p-5">
            <CheckOption checked={enabled} onChange={setEnabled} label={tb.enabled} />
            <DatabaseSelect label={tb.storageLabel} value={connection} onChange={setConnection}>
                {connections.map((s) => (
                    <option key={s.id} value={s.id}>
                        {s.name} · {s.bucket}
                    </option>
                ))}
            </DatabaseSelect>
            <DatabaseSelect label={tb.scheduleLabel} value={preset} onChange={(v) => setPreset(v as Preset)}>
                <option value="daily">{tb.presetDaily}</option>
                <option value="sixHours">{tb.presetSixHours}</option>
                <option value="weekly">{tb.presetWeekly}</option>
                <option value="custom">{tb.presetCustom}</option>
            </DatabaseSelect>
            {preset === 'custom' && (
                <Field
                    name="backup-cron"
                    dir="ltr"
                    required
                    label={tb.cron}
                    hint={tb.cronHint}
                    hintTooltip
                    value={cron}
                    onChange={(e) => setCron(e.target.value)}
                    spellCheck={false}
                    autoComplete="off"
                />
            )}
            <Field
                name="backup-keep"
                type="number"
                dir="ltr"
                min={1}
                max={365}
                required
                label={tb.keepLabel}
                hint={tb.keepHint}
                hintTooltip
                value={keep}
                onChange={(e) => setKeep(e.target.value)}
            />
            <Field
                name="backup-passphrase"
                type="password"
                autoComplete="new-password"
                minLength={12}
                required={!current.has_passphrase}
                label={current.has_passphrase ? tb.passphraseNew : tb.passphrase}
                hint={tb.passphraseHint}
                hintTooltip
                value={passphrase}
                onChange={(e) => setPassphrase(e.target.value)}
            />
            {passphrase !== '' && (
                <Field
                    name="backup-passphrase-confirm"
                    type="password"
                    autoComplete="new-password"
                    required
                    label={tb.passphraseConfirm}
                    value={confirm}
                    onChange={(e) => setConfirm(e.target.value)}
                />
            )}
            {mismatch && <ErrorNote>{tb.passphraseMismatch}</ErrorNote>}
            {(passphrase !== '' || !current.has_passphrase) && (
                <p className="border border-warn/40 bg-warn/10 px-3 py-2 text-xs text-fg">
                    {tb.passphraseWarning}
                    {current.has_passphrase && <> {tb.passphraseChangeWarning}</>}
                </p>
            )}
            {save.hasErrors && <ErrorNote>{Object.values(save.errors)[0]}</ErrorNote>}
            <SheetActions>
                <Button type="submit" disabled={save.processing || mismatch || !connection}>
                    {save.processing ? t.common.saving : t.common.save}
                </Button>
                <Button type="button" variant="ghost" onClick={onDone}>
                    {t.common.cancel}
                </Button>
            </SheetActions>
        </form>
    );
}

function RestoreBackup({ backup, onDone }: { backup: BackupObject; onDone: () => void }) {
    const t = useT();
    const tb = t.settingsBackup;
    const [passphrase, setPassphrase] = useState('');
    const [info, setInfo] = useState<RestoreInfo | null>(null);
    const [done, setDone] = useState<RestoreInfo | null>(null);
    const [confirming, setConfirming] = useState(false);
    const url = `/backups/files/${encodeURIComponent(backup.name)}`;
    const [pending, setPending] = useState(false);
    const [error, setError] = useState<Error | null>(null);
    async function check(action: 'inspect' | 'restore') {
        setPending(true);
        setError(null);
        try {
            const result = await requestJob<RestoreInfo>(url + '/' + action, { passphrase });
            if (action === 'inspect') setInfo(result);
            else setDone(result);
        } catch (e) {
            setError(e as Error);
        } finally {
            setPending(false);
        }
    }
    if (done) {
        return <div className="p-5 text-sm">{done.restarting ? tb.restoreRestarting : tb.restoreManualRestart}</div>;
    }

    function submit(e: FormEvent) {
        e.preventDefault();
        if (info) setConfirming(true); // the consequences are spelled out in a dialog, not in the form
        else void check('inspect');
    }
    return (
        <form onSubmit={submit} className="space-y-5 p-5">
            <dl className="grid gap-x-6 gap-y-3 text-sm sm:grid-cols-2">
                <div className="min-w-0 sm:col-span-2">
                    <dt className="text-xs text-muted">{tb.name}</dt>
                    <dd className="mt-0.5 truncate">
                        <code dir="ltr" className="text-xs">
                            {backup.name}
                        </code>
                    </dd>
                </div>
                {info && <Row label={tb.created}>{dateTime(info.created_at)}</Row>}
                {info && (
                    <Row label={tb.restoreVersion}>
                        <span dir="ltr">{info.panel_version || '—'}</span>
                    </Row>
                )}
            </dl>
            <Field
                name="restore-passphrase"
                type="password"
                autoComplete="off"
                required
                autoFocus
                disabled={pending}
                label={tb.restorePassphrase}
                hint={tb.restorePassphraseHint}
                hintTooltip
                value={passphrase}
                onChange={(e) => {
                    setPassphrase(e.target.value);
                    setInfo(null);
                    setError(null);
                }}
            />
            {error && <ErrorNote>{error.message}</ErrorNote>}
            <SheetActions>
                {info ? (
                    <Button type="submit" variant="danger" disabled={pending}>
                        {pending ? tb.restoreWorking : tb.restoreAction}
                    </Button>
                ) : (
                    <Button type="submit" disabled={!passphrase || pending}>
                        {pending ? tb.restoreChecking : tb.restoreCheck}
                    </Button>
                )}
                <Button type="button" variant="ghost" disabled={pending} onClick={onDone}>
                    {t.common.cancel}
                </Button>
            </SheetActions>
            {info && (
                <ConfirmModal
                    open={confirming}
                    onOpenChange={setConfirming}
                    title={tb.restoreSheetTitle}
                    confirm={tb.restoreConfirm}
                    onConfirm={() => void check('restore')}
                    message={
                        <>
                            <span className="block">{tb.restoreLoses(timeAgo(info.created_at))}</span>
                            <span className="mt-3 block">{tb.restoreSafety}</span>
                        </>
                    }
                />
            )}
        </form>
    );
}

function RestoreSteps({ example }: { example?: string }) {
    const tb = useT().settingsBackup;
    const slug = 'dokyr';
    const file = example ?? `${slug}-<time>.tar.gz.age`;
    const block = 'block overflow-x-auto whitespace-pre border border-line bg-bg px-3 py-2 text-xs';
    return (
        <div className="space-y-4 p-5 text-sm">
            <p>{tb.restoreStep1}</p>
            <code dir="ltr" className={block}>{`docker cp ${file} ${slug}:/tmp/`}</code>
            <p>{tb.restoreStep2}</p>
            <code dir="ltr" className={block}>{`docker exec -it ${slug} panel restore /tmp/${file}`}</code>
            <p>{tb.restoreStep3}</p>
            <code dir="ltr" className={block}>{`docker restart ${slug}`}</code>
            <p className="text-xs text-muted">{tb.restoreManual}</p>
            <code dir="ltr" className={block}>{`age -d ${file} | tar -xz`}</code>
        </div>
    );
}

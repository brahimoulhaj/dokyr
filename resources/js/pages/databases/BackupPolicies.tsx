import { router } from '@inertiajs/react';
import { useState, type ReactNode } from 'react';
import { useT } from '@/lib/i18n';
import { Sheet, SheetActions } from '@/components/sheet';
import { Badge, Button, Empty, ErrorNote, Field, Panel } from '@/components/ui';

type Storage = { id: string; name: string; bucket: string };
const WHOLE_INSTANCE = '';

function DatabaseSelect({
    label,
    value,
    onChange,
    children,
}: {
    label: string;
    value: string;
    onChange: (value: string) => void;
    children: ReactNode;
}) {
    return (
        <label className="block space-y-1.5 text-xs text-muted">
            <span>{label}</span>
            <select
                className="h-9 w-full border border-line bg-bg px-3 text-sm text-fg"
                value={value}
                onChange={(e) => onChange(e.target.value)}
            >
                {children}
            </select>
        </label>
    );
}
type Frequency = 'daily' | 'weekly' | 'cron';
export type Policy = {
    id: string;
    database_name: string;
    s3_connection_id: string;
    enabled: boolean;
    frequency: Frequency;
    cron: string;
    scope: 'database' | 'instance';
    hour: number;
    minute: number;
    weekday: number;
    keep_count: number;
    next_run_at: string;
    last_error: string;
    last_operation_id: string;
};
export function DatabaseBackupPolicies({
    id,
    busy,
    policies,
    storage,
    names,
}: Readonly<{ id: string; busy: boolean; policies: Policy[]; storage: Storage[]; names: string[] }>) {
    const t = useT().databases;
    const [editing, setEditing] = useState<Policy | 'new' | null>(null);
    return (
        <>
            <Panel
                title={t.backupSchedule}
                actions={
                    <Button variant="ghost" disabled={busy || !storage.length} onClick={() => setEditing('new')}>
                        {t.configureSchedule}
                    </Button>
                }
            >
                {policies.length === 0 && <Empty title={t.noSchedules} />}
                <ul className="divide-y divide-line">
                    {policies.map((p) => (
                        <li key={p.id} className="flex flex-wrap items-start justify-between gap-3 p-4">
                            <div className="min-w-0 space-y-1">
                                <div className="flex items-center gap-2 text-sm">
                                    {p.scope === 'instance' ? (
                                        <span>{t.wholeInstanceShort}</span>
                                    ) : (
                                        <code>{p.database_name}</code>
                                    )}
                                    <Badge tone="muted">{p.enabled ? t.scheduleEnabled : t.schedulePaused}</Badge>
                                </div>
                                <p className="text-xs text-muted">
                                    {p.frequency === 'cron' ? (
                                        <>
                                            {t.scheduleCron} · <code dir="ltr">{p.cron}</code> UTC
                                        </>
                                    ) : (
                                        <>
                                            {p.frequency === 'daily'
                                                ? t.scheduleDaily
                                                : `${t.scheduleWeekly} · ${t.scheduleWeekdays.split('|')[p.weekday]}`}{' '}
                                            · {String(p.hour).padStart(2, '0')}:{String(p.minute).padStart(2, '0')} UTC
                                        </>
                                    )}{' '}
                                    · {t.retentionCount}: {p.keep_count}
                                </p>
                                <p className="text-xs text-muted">
                                    {storage.find((s) => s.id === p.s3_connection_id)?.name ?? t.backupStorage}
                                    {p.enabled && ` · ${t.nextBackup}: ${new Date(p.next_run_at).toLocaleString()}`}
                                </p>
                                {p.last_error && <p className="max-w-xl text-xs text-danger">{p.last_error}</p>}
                            </div>
                            <Button variant="ghost" disabled={busy} onClick={() => setEditing(p)}>
                                {t.configureSchedule}
                            </Button>
                        </li>
                    ))}
                </ul>
            </Panel>
            <Sheet
                open={editing !== null}
                onOpenChange={(open) => {
                    if (!open) setEditing(null);
                }}
                title={t.backupSchedule}
                description={t.scheduleHint}
            >
                {editing !== null && (
                    <PolicyEditor
                        key={editing === 'new' ? 'new' : editing.id}
                        id={id}
                        busy={busy}
                        storage={storage}
                        names={names}
                        policy={editing === 'new' ? undefined : editing}
                        onDone={() => setEditing(null)}
                    />
                )}
            </Sheet>
        </>
    );
}
function PolicyEditor({
    id,
    busy,
    policy,
    onDone,
    storage,
    names,
}: {
    id: string;
    busy: boolean;
    policy?: Policy;
    onDone: () => void;
    storage: Storage[];
    names: string[];
}) {
    const t = useT().databases;
    const [database, setDatabase] = useState(
        policy ? (policy.scope === 'instance' ? WHOLE_INSTANCE : policy.database_name) : WHOLE_INSTANCE,
    );
    const [connection, setConnection] = useState(policy?.s3_connection_id ?? '');
    const [enabled, setEnabled] = useState(policy?.enabled ?? true);
    const [frequency, setFrequency] = useState<Frequency>(policy?.frequency ?? 'daily');
    const [cron, setCron] = useState(policy?.cron || '0 2 * * *');
    const [time, setTime] = useState(
        policy ? `${String(policy.hour).padStart(2, '0')}:${String(policy.minute).padStart(2, '0')}` : '02:00',
    );
    const [weekday, setWeekday] = useState(policy?.weekday ?? 0);
    const [keep, setKeep] = useState(policy?.keep_count ?? 7);
    const selectedStorage = connection || storage[0]?.id || '';
    const [pending, setPending] = useState(false);
    const [error, setError] = useState('');
    return (
        <form
            className="space-y-5 p-5"
            onSubmit={(e) => {
                e.preventDefault();
                setPending(true);
                setError('');
                router.put(
                    `/databases/${id}/backup-policies`,
                    {
                        database_name: database,
                        scope: database === WHOLE_INSTANCE ? 'instance' : 'database',
                        s3_connection_id: selectedStorage,
                        enabled,
                        frequency,
                        hour: Number(time.split(':')[0]),
                        minute: Number(time.split(':')[1]),
                        weekday,
                        keep_count: keep,
                        cron: frequency === 'cron' ? cron : '',
                    },
                    {
                        preserveScroll: true,
                        onSuccess: onDone,
                        onError: (errors) => setError(String(errors.operation ?? '')),
                        onFinish: () => setPending(false),
                    },
                );
            }}
        >
            <DatabaseSelect label={t.backupTarget} value={database} onChange={setDatabase}>
                <option value={WHOLE_INSTANCE}>{t.wholeInstance}</option>
                {names.map((name) => (
                    <option key={name} value={name}>
                        {name}
                    </option>
                ))}
            </DatabaseSelect>
            <DatabaseSelect label={t.backupStorage} value={selectedStorage} onChange={setConnection}>
                {storage.map((s) => (
                    <option key={s.id} value={s.id}>
                        {s.name} · {s.bucket}
                    </option>
                ))}
            </DatabaseSelect>
            <label className="flex items-center gap-2 text-sm">
                <input type="checkbox" checked={enabled} onChange={(e) => setEnabled(e.target.checked)} />
                {t.scheduleEnabled}
            </label>
            <DatabaseSelect label={t.backupSchedule} value={frequency} onChange={(v) => setFrequency(v as Frequency)}>
                <option value="daily">{t.scheduleDaily}</option>
                <option value="weekly">{t.scheduleWeekly}</option>
                <option value="cron">{t.scheduleCron}</option>
            </DatabaseSelect>
            {frequency === 'weekly' && (
                <DatabaseSelect label={t.scheduleDay} value={String(weekday)} onChange={(v) => setWeekday(Number(v))}>
                    {t.scheduleWeekdays.split('|').map((day, i) => (
                        <option key={i} value={i}>
                            {day}
                        </option>
                    ))}
                </DatabaseSelect>
            )}
            {frequency === 'cron' ? (
                <Field
                    name="backup-cron"
                    dir="ltr"
                    required
                    label={t.cronExpression}
                    hint={t.cronHint}
                    value={cron}
                    onChange={(e) => setCron(e.target.value)}
                    spellCheck={false}
                    autoComplete="off"
                />
            ) : (
                <Field
                    name="backup-time"
                    type="time"
                    required
                    label={t.scheduleTime}
                    value={time}
                    onChange={(e) => setTime(e.target.value)}
                />
            )}
            <Field
                name="backup-retention"
                type="number"
                min={1}
                max={365}
                required
                label={t.retentionCount}
                value={keep}
                onChange={(e) => setKeep(Number(e.target.value))}
            />
            <p className="text-xs leading-relaxed text-muted">{t.retentionHint}</p>
            {error && <ErrorNote>{error}</ErrorNote>}
            <SheetActions>
                <Button disabled={busy || pending || !selectedStorage}>{t.saveSchedule}</Button>
            </SheetActions>
        </form>
    );
}

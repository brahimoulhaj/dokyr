import { router, useForm, usePage } from '@inertiajs/react';
import { useState } from 'react';
import { ConfirmDialog } from '@/components/confirm-dialog';
import { Sheet, SheetActions } from '@/components/sheet';
import { VpcChoice } from '@/components/vpc';
import { Badge, Button, ErrorNote, Field, Panel } from '@/components/ui';
import { useCan } from '@/lib/can';
import { formatBytes, timeAgo } from '@/lib/format';
import { useT } from '@/lib/i18n';

export type DeletedBackup = {
    id: string;
    instance_name: string;
    database_name: string;
    project_id: string;
    scope: string;
    engine: string;
    version: string;
    size_bytes: number;
    created_at: string;
    status: string;
    ready: boolean;
};

type Choice = { id: string; name: string };
type Props = {
    backups: DeletedBackup[];
    databases: (Choice & { engine: string; status: string; runtime?: string })[];
    projects: Choice[];
};

export function DeletedBackups({ backups, databases, projects }: Props) {
    const t = useT().databases;
    const can = useCan();
    const [selected, setSelected] = useState<DeletedBackup | null>(null);
    const errors = usePage().props.errors;
    if (!backups.length) return null;
    return (
        <>
            <Panel title={t.deletedBackups}>
                {errors.operation && !selected && <ErrorNote>{errors.operation}</ErrorNote>}
                <ul className="divide-y divide-line">
                    {backups.map((b) => (
                        <li key={b.id} className="flex flex-wrap items-center justify-between gap-3 p-4">
                            <div className="space-y-1">
                                <div className="flex items-center gap-2">
                                    <span>
                                        {b.instance_name} ·{' '}
                                        {b.scope === 'instance' ? t.wholeInstanceShort : b.database_name}
                                    </span>
                                    <Badge tone={b.ready ? 'accent' : 'danger'}>{b.status}</Badge>
                                </div>
                                <p className="text-xs text-muted">
                                    {b.engine === 'postgres' ? 'PostgreSQL' : 'MariaDB'} {b.version} ·{' '}
                                    {formatBytes(b.size_bytes)} · {timeAgo(b.created_at)}
                                </p>
                            </div>
                            <div className="flex gap-2">
                                <Button variant="ghost" disabled={!b.ready} onClick={() => setSelected(b)}>
                                    {b.scope === 'instance' ? t.restoreInstance : t.restoreBackup}
                                </Button>
                                {can.remove && (
                                    <ConfirmDialog
                                        label={t.deleteBackup}
                                        title={t.deleteBackupTitle}
                                        message={t.deleteBackupMessage}
                                        confirm={t.confirmDeleteBackup}
                                        onConfirm={() =>
                                            router.delete(`/database-backups/deleted/${b.id}`, { preserveScroll: true })
                                        }
                                    />
                                )}
                            </div>
                        </li>
                    ))}
                </ul>
            </Panel>
            <Sheet
                open={selected !== null}
                onOpenChange={(open) => {
                    if (!open) setSelected(null);
                }}
                title={selected?.scope === 'instance' ? t.restoreInstance : t.restoreBackup}
            >
                {selected && (
                    <Restore
                        backup={selected}
                        projects={projects}
                        targets={databases.filter(
                            (d) => d.engine === selected.engine && d.status === 'running' && d.runtime === 'running',
                        )}
                        onDone={() => setSelected(null)}
                    />
                )}
            </Sheet>
        </>
    );
}

function Restore({
    backup,
    targets,
    projects,
    onDone,
}: {
    backup: DeletedBackup;
    targets: Choice[];
    projects: Choice[];
    onDone: () => void;
}) {
    const t = useT().databases;
    const whole = backup.scope === 'instance';
    const [choices, field] = whole ? ([projects, 'project_id'] as const) : ([targets, 'target_id'] as const);
    const [vpc, setVpc] = useState<string | null>(null);
    const form = useForm({
        name: '',
        project_id: projects.find((p) => p.id === backup.project_id)?.id ?? projects[0]?.id ?? '',
        target_id: targets[0]?.id ?? '',
        operation: '',
    });
    return (
        <form
            className="space-y-4 p-5"
            onSubmit={(e) => {
                e.preventDefault();
                form.transform((data) => ({ ...data, vpc: vpc ?? '' }));
                form.post(`/database-backups/deleted/${backup.id}/restore`, { onSuccess: onDone });
            }}
        >
            <p className="text-xs text-muted">{whole ? t.orphanInstanceHint : t.orphanRestoreHint}</p>
            {whole && <VpcChoice value={vpc} onChange={setVpc} />}
            {choices.length ? (
                <label className="block space-y-1 text-xs text-muted">
                    <span>{whole ? t.project : t.restoreInto}</span>
                    <select
                        className="block h-9 w-full border border-line bg-bg px-3 text-sm text-fg"
                        value={form.data[field]}
                        onChange={(e) => form.setData(field, e.target.value)}
                    >
                        {choices.map((c) => (
                            <option key={c.id} value={c.id}>
                                {c.name}
                            </option>
                        ))}
                    </select>
                </label>
            ) : (
                <p className="text-xs text-muted">{whole ? t.noProjects : t.noRestoreTarget}</p>
            )}
            <Field
                required
                name="name"
                label={whole ? t.newInstanceName : t.database}
                maxLength={48}
                pattern={whole ? '[a-z][a-z0-9-]*' : '[a-z][a-z0-9_]*'}
                value={form.data.name}
                onChange={(e) => form.setData('name', e.target.value)}
            />
            {form.errors.operation && <ErrorNote>{form.errors.operation}</ErrorNote>}
            <SheetActions>
                <Button type="submit" disabled={!form.data[field] || form.processing}>
                    {whole ? t.restoreInstance : t.restoreBackup}
                </Button>
            </SheetActions>
        </form>
    );
}

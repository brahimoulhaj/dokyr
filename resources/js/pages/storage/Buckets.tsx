import { useState, type FormEvent } from 'react';

import { ActionsMenu } from '@/components/actions-menu';
import { ConfirmModal } from '@/components/confirm-dialog';
import { Sheet, SheetActions } from '@/components/sheet';
import { Button, Empty, ErrorNote, Field, Panel, QueryState } from '@/components/ui';
import { useCan } from '@/lib/can';
import { dateTime, formatBytes, timeAgo } from '@/lib/format';
import { locale, useT } from '@/lib/i18n';
import { sendJson, useAction, useJson } from '@/pages/mail/api';

import type { Bucket } from './types';

export default function Buckets({ onNewKey }: { onNewKey: (bucket: string) => void }) {
    const ts = useT().storage;
    const can = useCan();
    const buckets = useJson<Bucket[]>('/storage/buckets');
    const [creating, setCreating] = useState(false);
    const [deleting, setDeleting] = useState<string | null>(null);
    const remove = useAction(
        (name: string) => sendJson('DELETE', `/storage/buckets/${encodeURIComponent(name)}`),
        () => buckets.reload(),
    );

    const count = (b: Bucket) => {
        const n = new Intl.NumberFormat(locale()).format(b.objects);
        return b.truncated ? ts.more(n) : n;
    };

    return (
        <Panel
            title={ts.buckets}
            actions={
                <Button type="button" variant="ghost" onClick={() => setCreating(true)}>
                    {ts.newBucket}
                </Button>
            }
        >
            {remove.error && (
                <div className="p-4 pb-0">
                    <ErrorNote>{remove.error.message}</ErrorNote>
                </div>
            )}
            {!buckets.data ? (
                <div className="p-4">
                    <QueryState loading={buckets.pending} error={buckets.error} what={ts.bucketsWhat} />
                </div>
            ) : buckets.data.length === 0 ? (
                <Empty title={ts.noBuckets} />
            ) : (
                <div className="overflow-x-auto">
                    <table className="w-full text-sm">
                        <thead className="text-xs text-muted">
                            <tr className="border-b border-line">
                                <th className="px-4 py-2 text-start font-normal">{ts.name}</th>
                                <th className="px-4 py-2 text-end font-normal">{ts.objects}</th>
                                <th className="px-4 py-2 text-end font-normal">{ts.size}</th>
                                <th className="px-4 py-2 text-start font-normal">{ts.created}</th>
                                <th className="px-4 py-2">
                                    <span className="sr-only">{ts.actions}</span>
                                </th>
                            </tr>
                        </thead>
                        <tbody>
                            {buckets.data.map((b) => (
                                <tr key={b.name} className="border-b border-line last:border-0">
                                    <td className="px-4 py-2">
                                        <code dir="ltr">{b.name}</code>
                                    </td>
                                    <td className="px-4 py-2 text-end text-muted">{count(b)}</td>
                                    <td className="px-4 py-2 text-end text-muted">{formatBytes(b.size)}</td>
                                    <td className="px-4 py-2 text-muted" title={dateTime(b.created_at)}>
                                        {timeAgo(b.created_at)}
                                    </td>
                                    <td className="px-4 py-2 text-end">
                                        <ActionsMenu
                                            label={ts.actions}
                                            ariaLabel={`${ts.actions}: ${b.name}`}
                                            items={[
                                                { label: ts.newKeyFor, onSelect: () => onNewKey(b.name) },
                                                ...(can.remove
                                                    ? [
                                                          {
                                                              label: ts.delete,
                                                              danger: true,
                                                              onSelect: () => setDeleting(b.name),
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
            <Sheet open={creating} onOpenChange={setCreating} title={ts.bucketTitle}>
                {creating && (
                    <NewBucket
                        onDone={() => {
                            setCreating(false);
                            buckets.reload();
                        }}
                        onCancel={() => setCreating(false)}
                    />
                )}
            </Sheet>
            <ConfirmModal
                open={deleting !== null}
                onOpenChange={(o) => !o && setDeleting(null)}
                title={ts.deleteTitle(deleting ?? '')}
                message={ts.deleteMessage}
                confirm={ts.delete}
                onConfirm={() => {
                    if (deleting) void remove.run(deleting);
                    setDeleting(null);
                }}
            />
        </Panel>
    );
}

function NewBucket({ onDone, onCancel }: { onDone: () => void; onCancel: () => void }) {
    const t = useT();
    const ts = t.storage;
    const [name, setName] = useState('');
    const create = useAction(
        () => sendJson('POST', '/storage/buckets', { name: name.trim() }),
        () => onDone(),
    );

    function submit(e: FormEvent) {
        e.preventDefault();
        void create.run();
    }

    return (
        <form onSubmit={submit} className="space-y-5 p-5">
            <Field
                name="bucket-name"
                dir="ltr"
                required
                label={ts.name}
                hint={ts.bucketHint}
                hintTooltip
                pattern="[a-z0-9][a-z0-9.\-]{1,61}[a-z0-9]"
                value={name}
                onChange={(e) => setName(e.target.value.toLowerCase())}
                autoComplete="off"
                spellCheck={false}
            />
            {create.error && <ErrorNote>{create.error.message}</ErrorNote>}
            <SheetActions>
                <Button type="submit" disabled={create.pending}>
                    {create.pending ? t.common.working : ts.create}
                </Button>
                <Button type="button" variant="ghost" onClick={onCancel}>
                    {t.common.cancel}
                </Button>
            </SheetActions>
        </form>
    );
}

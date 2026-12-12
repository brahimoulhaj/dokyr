import { useState, type FormEvent } from 'react';

import { ActionsMenu } from '@/components/actions-menu';
import { ConfirmModal } from '@/components/confirm-dialog';
import { SheetActions } from '@/components/sheet';
import { Badge, Button, cx, Empty, ErrorNote, Field, Panel, QueryState } from '@/components/ui';
import { useCan } from '@/lib/can';
import { dateTime, timeAgo } from '@/lib/format';
import { useT } from '@/lib/i18n';
import { sendJson, useAction, useJson } from '@/pages/mail/api';

import type { AccessKey, Bucket, NewAccessKey } from './types';

export function AccessKeys({ onCreate }: { onCreate: () => void }) {
    const ts = useT().storage;
    const can = useCan();
    const keys = useJson<AccessKey[]>('/storage/keys');
    const [deleting, setDeleting] = useState<AccessKey | null>(null);
    const remove = useAction(
        (k: AccessKey) => sendJson('DELETE', `/storage/keys/${k.id}`),
        () => keys.reload(),
    );

    return (
        <Panel
            title={ts.keys}
            actions={
                <Button type="button" variant="ghost" onClick={onCreate}>
                    {ts.newKey}
                </Button>
            }
        >
            {remove.error && (
                <div className="p-4 pb-0">
                    <ErrorNote>{remove.error.message}</ErrorNote>
                </div>
            )}
            {!keys.data ? (
                <div className="p-4">
                    <QueryState loading={keys.pending} error={keys.error} what={ts.keysWhat} />
                </div>
            ) : keys.data.length === 0 ? (
                <Empty title={ts.noKeys} />
            ) : (
                <div className="overflow-x-auto">
                    <table className="w-full text-sm">
                        <thead className="text-xs text-muted">
                            <tr className="border-b border-line">
                                <th className="px-4 py-2 text-start font-normal">{ts.name}</th>
                                <th className="px-4 py-2 text-start font-normal">{ts.bucket}</th>
                                <th className="px-4 py-2 text-start font-normal">{ts.permission}</th>
                                <th className="px-4 py-2 text-start font-normal">{ts.accessKey}</th>
                                <th className="px-4 py-2 text-start font-normal">{ts.created}</th>
                                <th className="px-4 py-2">
                                    <span className="sr-only">{ts.actions}</span>
                                </th>
                            </tr>
                        </thead>
                        <tbody>
                            {keys.data.map((k) => (
                                <tr key={k.id} className="border-b border-line last:border-0">
                                    <td className="px-4 py-2">{k.name}</td>
                                    <td className="px-4 py-2">
                                        <code dir="ltr">{k.bucket}</code>
                                    </td>
                                    <td className="px-4 py-2">
                                        <Badge tone={k.permission === 'write' ? 'warn' : 'muted'}>
                                            {ts.permissions[k.permission] ?? k.permission}
                                        </Badge>
                                    </td>
                                    <td className="px-4 py-2 text-muted">
                                        <code dir="ltr">{k.access_key}</code>
                                    </td>
                                    <td className="px-4 py-2 text-muted" title={dateTime(k.created_at)}>
                                        {timeAgo(k.created_at)}
                                    </td>
                                    <td className="px-4 py-2 text-end">
                                        {can.remove && (
                                            <ActionsMenu
                                                label={ts.actions}
                                                ariaLabel={`${ts.actions}: ${k.name}`}
                                                items={[
                                                    { label: ts.delete, danger: true, onSelect: () => setDeleting(k) },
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
            <ConfirmModal
                open={deleting !== null}
                onOpenChange={(o) => !o && setDeleting(null)}
                title={ts.deleteKeyTitle(deleting?.name ?? '')}
                message={ts.deleteKeyMessage}
                confirm={ts.delete}
                onConfirm={() => {
                    if (deleting) void remove.run(deleting);
                    setDeleting(null);
                }}
            />
        </Panel>
    );
}

export function NewKeyForm({
    bucket: initial,
    onCreated,
    onCancel,
}: {
    bucket: string;
    onCreated: (k: NewAccessKey) => void;
    onCancel: () => void;
}) {
    const t = useT();
    const ts = t.storage;
    const buckets = useJson<Bucket[]>('/storage/buckets');
    const [name, setName] = useState('');
    const [bucket, setBucket] = useState(initial);
    const [permission, setPermission] = useState<'read' | 'write'>('read');
    const chosen = bucket || buckets.data?.[0]?.name || '';
    const create = useAction(
        () => sendJson<NewAccessKey>('POST', '/storage/keys', { name: name.trim(), bucket: chosen, permission }),
        (k) => onCreated(k),
    );
    const none = buckets.data?.length === 0;

    function submit(e: FormEvent) {
        e.preventDefault();
        void create.run();
    }

    return (
        <form onSubmit={submit} className="space-y-5 p-5">
            <Field
                name="key-name"
                required
                maxLength={64}
                label={ts.keyName}
                hint={ts.keyNameHint}
                hintTooltip
                placeholder="website"
                value={name}
                onChange={(e) => setName(e.target.value)}
                autoComplete="off"
                autoFocus
            />
            <label className="block space-y-1.5">
                <span className="block text-xs text-muted">{ts.bucket}</span>
                <select
                    required
                    dir="ltr"
                    className="h-9 w-full border border-line bg-bg px-3 text-sm text-fg"
                    value={chosen}
                    disabled={!buckets.data || none}
                    onChange={(e) => setBucket(e.target.value)}
                >
                    {buckets.data?.map((b) => (
                        <option key={b.name} value={b.name}>
                            {b.name}
                        </option>
                    ))}
                </select>
                {none && <span className="block text-xs text-warn">{ts.noBucketsForKey}</span>}
            </label>
            <fieldset className="space-y-2">
                <legend className="mb-1.5 text-xs text-muted">{ts.permission}</legend>
                {(['read', 'write'] as const).map((p) => (
                    <label
                        key={p}
                        className={cx(
                            'flex cursor-pointer gap-3 border p-3',
                            permission === p ? 'border-accent' : 'border-line hover:border-line-strong',
                        )}
                    >
                        <input
                            type="radio"
                            name="key-permission"
                            value={p}
                            checked={permission === p}
                            onChange={() => setPermission(p)}
                            className="mt-0.5 accent-(--color-accent)"
                        />
                        <span className="min-w-0">
                            <span className="block text-sm">{ts.permissions[p]}</span>
                            <span className="mt-0.5 block text-xs text-muted">{ts.permissionHints[p]}</span>
                        </span>
                    </label>
                ))}
            </fieldset>
            {buckets.error && <ErrorNote>{buckets.error.message}</ErrorNote>}
            {create.error && <ErrorNote>{create.error.message}</ErrorNote>}
            <SheetActions>
                <Button type="submit" disabled={!name.trim() || !chosen || create.pending}>
                    {create.pending ? t.common.working : ts.create}
                </Button>
                <Button type="button" variant="ghost" onClick={onCancel}>
                    {t.common.cancel}
                </Button>
            </SheetActions>
        </form>
    );
}

/** The key just made, with its secret: shown here once and never again. */
export function KeyCreated({
    created,
    endpoint,
    onDone,
}: {
    created: NewAccessKey;
    endpoint: string;
    onDone: () => void;
}) {
    const t = useT();
    const ts = t.storage;
    const [copied, setCopied] = useState('');
    const copy = async (what: string, value: string) => {
        try {
            await navigator.clipboard.writeText(value);
            setCopied(what);
        } catch {
            setCopied('');
        }
    };
    const block = 'block min-w-0 flex-1 overflow-x-auto whitespace-pre border border-line bg-bg px-3 py-2 text-xs';
    const line = (what: string, label: string, value: string, strong = false) => (
        <div className="space-y-1.5">
            <p className="text-xs text-muted">{label}</p>
            <div className="flex gap-2">
                <code dir="ltr" className={cx(block, strong && 'border-accent')}>
                    {value}
                </code>
                <Button type="button" variant="ghost" onClick={() => copy(what, value)}>
                    {copied === what ? t.common.copied : t.common.copy}
                </Button>
            </div>
        </div>
    );
    return (
        <div className="space-y-5 p-5 text-sm">
            <p>
                {created.name} · <code dir="ltr">{created.bucket}</code> · {ts.permissions[created.permission]}
            </p>
            {line('access', ts.accessKey, created.access_key)}
            {line('secret', ts.secretKey, created.secret_key, true)}
            {line('endpoint', ts.keyEndpoint, endpoint)}
            <p className="text-xs text-muted">
                {ts.keyRegion}: <code dir="ltr">us-east-1</code> · {ts.keyStyle}
            </p>
            <SheetActions>
                <Button type="button" onClick={onDone}>
                    {t.common.done}
                </Button>
            </SheetActions>
        </div>
    );
}

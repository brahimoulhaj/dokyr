import { router, useForm } from '@inertiajs/react';
import { useState, type FormEvent } from 'react';

import { Sheet, SheetActions } from '@/components/sheet';
import { Button, CheckOption, ConfirmButton, Empty, ErrorNote, Field, Panel } from '@/components/ui';
import { useCan } from '@/lib/can';
import { dateTime, timeAgo } from '@/lib/format';
import { useT } from '@/lib/i18n';
import { requestJob } from '@/lib/json';

import { useAction } from '@/pages/mail/api';

import type { S3Connection } from './types';

/** S3-compatible connections: add (checked by writing a small file), test again, remove. */
export default function Connections({ connections }: { connections: S3Connection[] }) {
    const t = useT().settingsStorage;
    const [adding, setAdding] = useState(false);
    return (
        <div className="space-y-3">
            <p className="text-sm text-muted">{t.intro}</p>
            <Panel
                title={t.what}
                actions={
                    <Button type="button" variant="ghost" onClick={() => setAdding(true)}>
                        {t.add}
                    </Button>
                }
            >
                {connections.length === 0 ? (
                    <Empty title={t.empty}>{t.emptyHint}</Empty>
                ) : (
                    <ul className="divide-y divide-line">
                        {connections.map((c) => (
                            <S3Row key={c.id} conn={c} />
                        ))}
                    </ul>
                )}
            </Panel>
            <Sheet open={adding} onOpenChange={setAdding} title={t.add} description={t.intro}>
                {adding && <AddS3 onDone={() => setAdding(false)} />}
            </Sheet>
        </div>
    );
}

function AddS3({ onDone }: { onDone: () => void }) {
    const tt = useT();
    const t = tt.settingsStorage;
    const form = useForm({
        name: '',
        endpoint: '',
        region: '',
        bucket: '',
        prefix: '',
        access_key: '',
        secret_key: '',
        path_style: false,
    });
    const set = (key: 'name' | 'endpoint' | 'region' | 'bucket' | 'prefix' | 'access_key' | 'secret_key') => ({
        value: form.data[key],
        onChange: (e: { target: { value: string } }) => form.setData(key, e.target.value),
    });
    const ready =
        form.data.endpoint.trim() && form.data.bucket.trim() && form.data.access_key.trim() && form.data.secret_key;
    const error = Object.values(form.errors)[0];

    function submit(e: FormEvent) {
        e.preventDefault();
        form.post('/storage/connections', { preserveScroll: true, onSuccess: onDone });
    }

    return (
        <form onSubmit={submit} className="space-y-5 p-5">
            <div className="space-y-5">
                <Field
                    label={t.endpoint}
                    name="s3-endpoint"
                    required
                    dir="ltr"
                    placeholder="s3.amazonaws.com"
                    hintTooltip
                    hint={t.endpointHint}
                    autoComplete="off"
                    spellCheck={false}
                    {...set('endpoint')}
                />
                <Field
                    label={t.bucket}
                    name="s3-bucket"
                    required
                    dir="ltr"
                    autoComplete="off"
                    spellCheck={false}
                    {...set('bucket')}
                />
                <Field
                    label={t.accessKey}
                    name="s3-access-key"
                    required
                    dir="ltr"
                    autoComplete="off"
                    spellCheck={false}
                    {...set('access_key')}
                />
                <Field
                    label={t.secretKey}
                    name="s3-secret-key"
                    type="password"
                    required
                    dir="ltr"
                    autoComplete="new-password"
                    {...set('secret_key')}
                />
                <Field
                    label={t.region}
                    name="s3-region"
                    dir="ltr"
                    placeholder="us-east-1"
                    autoComplete="off"
                    spellCheck={false}
                    {...set('region')}
                />
                <Field
                    label={t.prefix}
                    name="s3-prefix"
                    dir="ltr"
                    placeholder="panel/registry"
                    hintTooltip
                    hint={t.prefixHint}
                    autoComplete="off"
                    spellCheck={false}
                    {...set('prefix')}
                />
                <Field label={t.name} name="s3-name" maxLength={64} autoComplete="off" {...set('name')} />
            </div>
            <CheckOption
                checked={form.data.path_style}
                onChange={(v) => form.setData('path_style', v)}
                label={t.pathStyle}
                hint={t.pathStyleHint}
            />
            {error && <ErrorNote>{error}</ErrorNote>}
            <SheetActions>
                <Button type="submit" disabled={form.processing || !ready}>
                    {form.processing ? t.checking : t.save}
                </Button>
                <Button type="button" variant="ghost" onClick={onDone}>
                    {tt.common.cancel}
                </Button>
            </SheetActions>
        </form>
    );
}

function S3Row({ conn }: { conn: S3Connection }) {
    const can = useCan();
    const tt = useT();
    const t = tt.settingsStorage;
    const [removing, setRemoving] = useState(false);
    const test = useAction(() => requestJob<void>(`/storage/connections/${conn.id}/test?background=1`, {}));
    const [tested, setTested] = useState(false);
    const where = `${conn.use_ssl ? 'https' : 'http'}://${conn.endpoint}/${conn.bucket}${conn.prefix ? '/' + conn.prefix : ''}`;

    return (
        <li className="flex flex-wrap items-center justify-between gap-x-6 gap-y-2 px-4 py-3">
            <div className="min-w-0">
                <p className="truncate text-sm">{conn.name}</p>
                <p className="text-xs text-muted">
                    <span dir="ltr" className="[overflow-wrap:anywhere]">
                        {where}
                    </span>{' '}
                    · <span title={dateTime(conn.created_at)}>{t.added(timeAgo(conn.created_at))}</span>
                </p>
                {tested && !test.error && !test.pending && <p className="text-xs text-accent">{t.testOk}</p>}
                {test.error && <p className="text-xs text-danger">{test.error.message}</p>}
            </div>
            <div className="flex gap-2">
                <Button
                    type="button"
                    variant="ghost"
                    disabled={test.pending}
                    onClick={() => {
                        setTested(false);
                        void test.run().then(() => setTested(true));
                    }}
                >
                    {test.pending ? t.testing : t.test}
                </Button>
                {can.remove && (
                    <ConfirmButton
                        label={tt.common.remove}
                        confirm={tt.common.yesRemove}
                        pending={removing}
                        onConfirm={() => {
                            setRemoving(true);
                            router.delete(`/storage/connections/${conn.id}`, {
                                preserveScroll: true,
                                onFinish: () => setRemoving(false),
                            });
                        }}
                    />
                )}
            </div>
        </li>
    );
}

import { Head, Link, router, useForm, usePage } from '@inertiajs/react';
import { type FormEvent, type ReactNode, useState } from 'react';

import { Badge, Button, ConfirmButton, cx, Empty, ErrorNote, Field, PageHeader, Panel } from '@/components/ui';
import AppLayout from '@/layouts/AppLayout';
import { useCan } from '@/lib/can';
import { useT } from '@/lib/i18n';
import type { SharedProps } from '@/types';

type Props = {
    tab: 'builtin' | 'connections' | 'keys';
    settings: { enabled: boolean; domain?: string; tls_mode?: string };
    state: string;
    keys: { id: string; name: string; bucket: string; permission: string }[];
    connections: { id: string; name: string; endpoint: string; bucket: string }[];
};

export default function Storage({ tab, settings, state, keys, connections }: Props) {
    const t = useT();
    const can = useCan();
    const { status } = usePage<SharedProps & { status?: string | null }>().props;
    const [addingConn, setAddingConn] = useState(false);

    const builtinForm = useForm({
        enabled: settings.enabled,
        domain: settings.domain ?? '',
        tls_mode: settings.tls_mode ?? 'auto',
    });

    const connForm = useForm({
        name: '',
        endpoint: '',
        region: 'auto',
        bucket: '',
        prefix: '',
        access_key: '',
        secret_key: '',
        use_ssl: true,
        path_style: true,
    });

    function saveBuiltin(e: FormEvent) {
        e.preventDefault();
        builtinForm.put('/storage/object-store');
    }

    function saveConnection(e: FormEvent) {
        e.preventDefault();
        connForm.post('/storage/connections', {
            onSuccess: () => {
                setAddingConn(false);
                connForm.reset();
            },
        });
    }

    const tabs = [
        { id: 'builtin', label: 'Built-in S3' },
        { id: 'keys', label: 'Access keys' },
        { id: 'connections', label: 'S3 connections' },
    ] as const;

    const connError =
        connForm.errors.name ??
        connForm.errors.endpoint ??
        connForm.errors.bucket ??
        connForm.errors.access_key ??
        connForm.errors.secret_key;

    return (
        <div className="space-y-6">
            <Head title={t.shell.storage} />
            <PageHeader title={t.shell.storage} />

            {status && status.startsWith('storage-error:') && (
                <ErrorNote>{status.replace('storage-error: ', '')}</ErrorNote>
            )}

            <nav className="flex gap-1 border-b border-line" aria-label={t.shell.storage}>
                {tabs.map((item) => (
                    <Link
                        key={item.id}
                        href={`/storage?tab=${item.id}`}
                        className={cx(
                            'border-b-2 px-3 py-1.5 text-sm',
                            item.id === tab ? 'border-accent text-fg' : 'border-transparent text-muted hover:text-fg',
                        )}
                    >
                        {item.label}
                    </Link>
                ))}
            </nav>

            {tab === 'builtin' && (
                <Panel title="Built-in object store">
                    <form onSubmit={saveBuiltin} className="max-w-lg space-y-4 p-5">
                        <div className="flex items-center gap-3 text-sm">
                            <span className="text-muted">Status:</span>
                            <Badge tone={state === 'running' ? 'accent' : 'muted'}>{state}</Badge>
                        </div>
                        <label className="flex items-center gap-2 text-sm">
                            <input
                                type="checkbox"
                                disabled={!can.admin}
                                checked={builtinForm.data.enabled}
                                onChange={(e) => builtinForm.setData('enabled', e.target.checked)}
                            />
                            <span>Enable built-in S3 object store</span>
                        </label>
                        <Field
                            label="Domain (optional)"
                            name="domain"
                            dir="ltr"
                            placeholder="s3.example.com"
                            disabled={!can.admin}
                            value={builtinForm.data.domain}
                            onChange={(e) => builtinForm.setData('domain', e.target.value)}
                        />
                        {status === 'storage-updated' && <p className="text-xs text-accent">{t.common.saved}</p>}
                        {can.admin && (
                            <Button type="submit" disabled={builtinForm.processing}>
                                {builtinForm.processing ? t.common.saving : t.common.save}
                            </Button>
                        )}
                    </form>
                </Panel>
            )}

            {tab === 'keys' && (
                <Panel title="Access keys">
                    {keys.length === 0 ? (
                        <Empty title="No access keys yet" />
                    ) : (
                        <ul className="divide-y divide-line">
                            {keys.map((k) => (
                                <li key={k.id} className="flex items-center justify-between px-4 py-3 text-sm">
                                    <span>{k.name}</span>
                                    <Badge tone="muted">
                                        {k.bucket || '*'} · {k.permission}
                                    </Badge>
                                </li>
                            ))}
                        </ul>
                    )}
                </Panel>
            )}

            {tab === 'connections' && (
                <div className="space-y-4">
                    <Panel
                        title="External S3 connections"
                        actions={<Button onClick={() => setAddingConn((v) => !v)}>Add S3 connection</Button>}
                    >
                        {addingConn && (
                            <form onSubmit={saveConnection} className="max-w-lg space-y-4 border-b border-line p-5">
                                <Field
                                    label={t.common.name}
                                    name="name"
                                    required
                                    placeholder="Cloudflare R2"
                                    value={connForm.data.name}
                                    onChange={(e) => connForm.setData('name', e.target.value)}
                                />
                                <Field
                                    label="Endpoint (host[:port], no scheme)"
                                    name="endpoint"
                                    dir="ltr"
                                    required
                                    placeholder="account.r2.cloudflarestorage.com"
                                    value={connForm.data.endpoint}
                                    onChange={(e) => connForm.setData('endpoint', e.target.value)}
                                />
                                <div className="grid grid-cols-2 gap-3">
                                    <Field
                                        label="Bucket"
                                        name="bucket"
                                        dir="ltr"
                                        required
                                        value={connForm.data.bucket}
                                        onChange={(e) => connForm.setData('bucket', e.target.value)}
                                    />
                                    <Field
                                        label="Region"
                                        name="region"
                                        dir="ltr"
                                        value={connForm.data.region}
                                        onChange={(e) => connForm.setData('region', e.target.value)}
                                    />
                                </div>
                                <Field
                                    label="Access key"
                                    name="access_key"
                                    dir="ltr"
                                    required
                                    value={connForm.data.access_key}
                                    onChange={(e) => connForm.setData('access_key', e.target.value)}
                                />
                                <Field
                                    label="Secret key"
                                    name="secret_key"
                                    type="password"
                                    dir="ltr"
                                    required
                                    value={connForm.data.secret_key}
                                    onChange={(e) => connForm.setData('secret_key', e.target.value)}
                                />
                                <div className="flex gap-4 text-sm">
                                    <label className="flex items-center gap-2">
                                        <input
                                            type="checkbox"
                                            checked={connForm.data.use_ssl}
                                            onChange={(e) => connForm.setData('use_ssl', e.target.checked)}
                                        />
                                        <span>HTTPS (SSL)</span>
                                    </label>
                                    <label className="flex items-center gap-2">
                                        <input
                                            type="checkbox"
                                            checked={connForm.data.path_style}
                                            onChange={(e) => connForm.setData('path_style', e.target.checked)}
                                        />
                                        <span>Path-style</span>
                                    </label>
                                </div>
                                {connError && <ErrorNote>{connError}</ErrorNote>}
                                <div className="flex gap-2">
                                    <Button type="submit" disabled={connForm.processing}>
                                        {connForm.processing ? t.common.saving : t.common.save}
                                    </Button>
                                    <Button type="button" variant="ghost" onClick={() => setAddingConn(false)}>
                                        {t.common.cancel}
                                    </Button>
                                </div>
                            </form>
                        )}
                        {connections.length === 0 ? (
                            <Empty title="No external S3 connections" />
                        ) : (
                            <ul className="divide-y divide-line">
                                {connections.map((c) => (
                                    <li
                                        key={c.id}
                                        className="flex items-center justify-between gap-3 px-4 py-3 text-sm"
                                    >
                                        <div>
                                            <span className="block">{c.name}</span>
                                            <span dir="ltr" className="text-xs text-muted">
                                                {c.endpoint}
                                            </span>
                                        </div>
                                        <div className="flex items-center gap-3">
                                            <Badge tone="muted">{c.bucket}</Badge>
                                            {can.remove && (
                                                <ConfirmButton
                                                    label={t.common.remove}
                                                    confirm={t.common.yesRemove}
                                                    onConfirm={() => router.delete(`/storage/connections/${c.id}`)}
                                                />
                                            )}
                                        </div>
                                    </li>
                                ))}
                            </ul>
                        )}
                    </Panel>
                </div>
            )}
        </div>
    );
}

Storage.layout = (page: ReactNode) => <AppLayout>{page}</AppLayout>;

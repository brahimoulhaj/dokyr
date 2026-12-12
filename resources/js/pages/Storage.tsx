import { Head, Link, router, useForm, usePage } from '@inertiajs/react';
import { useEffect, useState, type FormEvent, type ReactNode } from 'react';

import { ConfirmModal } from '@/components/confirm-dialog';
import { Sheet, SheetActions } from '@/components/sheet';
import { Badge, Button, cx, Empty, ErrorNote, Field, HttpOnlyChoice, PageHeader, Panel } from '@/components/ui';
import AppLayout from '@/layouts/AppLayout';
import { useCan } from '@/lib/can';
import { useT } from '@/lib/i18n';
import type { SharedProps } from '@/types';

import { AccessKeys, KeyCreated, NewKeyForm } from './storage/AccessKeys';
import Buckets from './storage/Buckets';
import Connections from './storage/Connections';
import { publicUrl, type NewAccessKey, type ObjectStore, type S3Connection } from './storage/types';

const tabs = ['overview', 'buckets', 'keys', 'connections'] as const;
type Tab = (typeof tabs)[number];

type Props = { tab: Tab; object_store: ObjectStore; connections: S3Connection[] };

export default function Storage({ tab, object_store: data, connections }: Props) {
    const t = useT();
    const ts = t.storage;
    const can = useCan();
    const { status } = usePage<SharedProps & { status?: string | null }>().props;
    const [sheet, setSheet] = useState<'setup' | 'key' | null>(null);
    const [keyBucket, setKeyBucket] = useState('');
    const [createdKey, setCreatedKey] = useState<NewAccessKey | null>(null);
    const [keysVersion, setKeysVersion] = useState(0);
    const [confirmOff, setConfirmOff] = useState(false);
    const [turningOff, setTurningOff] = useState(false);

    // The container's state comes from Docker, not the database: poll until it settles.
    const settling = data.enabled && data.state !== 'running';
    useEffect(() => {
        if (!settling) return;
        const timer = window.setInterval(() => router.reload({ only: ['object_store'] }), 3000);
        return () => window.clearInterval(timer);
    }, [settling]);

    const newKey = (bucket = '') => {
        setKeyBucket(bucket);
        setCreatedKey(null);
        setSheet('key');
    };
    // A key made from a bucket's menu shows up on the Access keys tab: go there once it is seen.
    const closeKey = () => {
        setSheet(null);
        if (!createdKey) return;
        if (tab === 'keys') setKeysVersion((n) => n + 1);
        else router.get('/storage', { tab: 'keys' });
    };

    const turnOff = () => {
        setTurningOff(true);
        router.put(
            '/storage/object-store',
            { enabled: false, domain: data.domain, tls_mode: data.tls_mode },
            { preserveScroll: true, onFinish: () => setTurningOff(false) },
        );
    };

    const error = status?.startsWith('storage-error:') ? status.replace('storage-error: ', '') : null;
    const url = publicUrl(data);
    const tabLabel = (name: Tab) => (name === 'connections' ? t.settingsStorage.what : ts.tabs[name]);

    return (
        <div className="space-y-6">
            <Head title={ts.title} />
            <PageHeader
                title={
                    <>
                        {ts.title} <Badge tone="warn">{ts.experimental}</Badge>
                    </>
                }
                subtitle={ts.intro}
                actions={
                    can.admin &&
                    (data.enabled ? (
                        <div className="flex flex-wrap gap-2">
                            <Button type="button" variant="ghost" onClick={() => setSheet('setup')}>
                                {ts.edit}
                            </Button>
                            <Button
                                type="button"
                                variant="danger"
                                disabled={turningOff}
                                onClick={() => setConfirmOff(true)}
                            >
                                {turningOff ? t.common.working : ts.turnOff}
                            </Button>
                        </div>
                    ) : (
                        <Button type="button" onClick={() => setSheet('setup')}>
                            {ts.turnOn}
                        </Button>
                    ))
                }
            />

            {error && <ErrorNote>{error}</ErrorNote>}

            <nav className="flex gap-1 overflow-x-auto overflow-y-hidden border-b border-line" aria-label={ts.title}>
                {tabs.map((name) => (
                    <Link
                        key={name}
                        href={`/storage?tab=${name}`}
                        preserveScroll
                        className={cx(
                            'border-b-2 px-3 py-1.5 text-sm whitespace-nowrap',
                            name === tab ? 'border-accent text-fg' : 'border-transparent text-muted hover:text-fg',
                        )}
                        aria-current={name === tab ? 'page' : undefined}
                    >
                        {tabLabel(name)}
                    </Link>
                ))}
            </nav>

            {tab === 'connections' ? (
                <Connections connections={connections} />
            ) : !data.enabled ? (
                <Panel>
                    <Empty title={ts.off} />
                </Panel>
            ) : (
                <>
                    {tab === 'overview' && (
                        <Panel>
                            <dl className="grid gap-x-6 gap-y-3 p-4 text-sm sm:grid-cols-2">
                                <Row label={ts.state}>
                                    <StateBadge state={data.state} />
                                </Row>
                                <Row label={ts.endpoint}>
                                    <code dir="ltr">{data.endpoint}</code>
                                </Row>
                                <Row label={ts.publicUrl}>
                                    {url ? (
                                        <code dir="ltr">{url}</code>
                                    ) : (
                                        <span className="text-muted">{ts.noDomain}</span>
                                    )}
                                </Row>
                                <Row label={ts.connection} hint={ts.connectionHint}>
                                    {data.connection_id ? (
                                        <Link href="/storage?tab=connections" className="text-accent hover:underline">
                                            Built-in storage
                                        </Link>
                                    ) : (
                                        <span className="text-muted">{ts.noConnection}</span>
                                    )}
                                </Row>
                            </dl>
                        </Panel>
                    )}
                    {tab !== 'overview' && data.state !== 'running' && (
                        <Panel>
                            <Empty title={ts.notRunning}>
                                <StateBadge state={data.state} />
                            </Empty>
                        </Panel>
                    )}
                    {tab === 'buckets' && data.state === 'running' && <Buckets onNewKey={newKey} />}
                    {tab === 'keys' && data.state === 'running' && (
                        <AccessKeys key={keysVersion} onCreate={() => newKey()} />
                    )}
                </>
            )}

            <Sheet
                open={sheet === 'setup'}
                onOpenChange={(o) => !o && setSheet(null)}
                title={ts.setupTitle}
                description={ts.setupDescription}
            >
                {sheet === 'setup' && <SetupForm current={data} onDone={() => setSheet(null)} />}
            </Sheet>
            <Sheet
                open={sheet === 'key'}
                onOpenChange={(o) => !o && closeKey()}
                title={createdKey ? ts.keyCreatedTitle : ts.keyTitle}
                description={createdKey ? ts.keyCreatedDescription : ts.keyDescription}
            >
                {sheet === 'key' &&
                    (createdKey ? (
                        <KeyCreated
                            created={createdKey}
                            endpoint={url || `http://${data.endpoint}`}
                            onDone={closeKey}
                        />
                    ) : (
                        <NewKeyForm bucket={keyBucket} onCreated={setCreatedKey} onCancel={() => setSheet(null)} />
                    ))}
            </Sheet>
            <ConfirmModal
                open={confirmOff}
                onOpenChange={setConfirmOff}
                title={ts.turnOffTitle}
                message={ts.turnOffMessage}
                confirm={ts.turnOff}
                onConfirm={() => {
                    setConfirmOff(false);
                    turnOff();
                }}
            />
        </div>
    );
}

function Row({ label, hint, children }: { label: string; hint?: string; children: ReactNode }) {
    return (
        <div className="min-w-0">
            <dt className="text-xs text-muted" title={hint}>
                {label}
            </dt>
            <dd className="mt-0.5 truncate">{children}</dd>
        </div>
    );
}

function StateBadge({ state }: { state: string }) {
    const ts = useT().storage;
    return (
        <Badge tone={state === 'running' ? 'accent' : state === 'off' ? 'muted' : 'warn'}>
            {ts.states[state] ?? state}
        </Badge>
    );
}

function SetupForm({ current, onDone }: { current: ObjectStore; onDone: () => void }) {
    const t = useT();
    const ts = t.storage;
    const form = useForm({
        enabled: true,
        domain: current.domain,
        tls_mode: current.tls_mode === 'http_only' ? 'http_only' : 'auto',
    });
    const domain = form.data.domain.trim();

    function submit(e: FormEvent) {
        e.preventDefault();
        form.transform((d) => ({ ...d, domain: d.domain.trim() }));
        form.put('/storage/object-store', { preserveScroll: true, onSuccess: onDone });
    }

    return (
        <form onSubmit={submit} className="space-y-5 p-5">
            <Field
                name="s3-domain"
                dir="ltr"
                label={ts.domain}
                hint={ts.domainHint}
                hintTooltip
                placeholder="s3.example.com"
                value={form.data.domain}
                onChange={(e) => form.setData('domain', e.target.value)}
                autoComplete="off"
                spellCheck={false}
            />
            {domain !== '' && (
                <HttpOnlyChoice
                    checked={form.data.tls_mode === 'http_only'}
                    onChange={(v) => form.setData('tls_mode', v ? 'http_only' : 'auto')}
                />
            )}
            {!current.enabled && (
                <p className="border border-warn/40 bg-warn/10 px-3 py-2 text-xs text-fg">{ts.experimentalWarning}</p>
            )}
            {(form.errors.domain || form.errors.tls_mode) && (
                <ErrorNote>{form.errors.domain ?? form.errors.tls_mode}</ErrorNote>
            )}
            <SheetActions>
                <Button type="submit" disabled={form.processing}>
                    {form.processing ? t.common.working : current.enabled ? ts.save : ts.turnOn}
                </Button>
                <Button type="button" variant="ghost" onClick={onDone}>
                    {t.common.cancel}
                </Button>
            </SheetActions>
        </form>
    );
}

Storage.layout = (page: ReactNode) => <AppLayout>{page}</AppLayout>;

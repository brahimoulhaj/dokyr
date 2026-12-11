import { Head, Link, router, useForm, usePage } from '@inertiajs/react';
import { type FormEvent, type ReactNode, useState } from 'react';

import { Badge, Button, ConfirmButton, cx, Empty, ErrorNote, Field, PageHeader, Panel } from '@/components/ui';
import AppLayout from '@/layouts/AppLayout';
import { useCan } from '@/lib/can';
import { formatBytes, timeAgo } from '@/lib/format';
import { useT } from '@/lib/i18n';
import { DatabaseStatus } from '@/pages/databases/Index';
import type { SharedProps } from '@/types';

const databaseTabs = ['overview', 'access', 'connection', 'backups', 'logs', 'metrics', 'settings'] as const;
type DatabaseTab = (typeof databaseTabs)[number];

type DBInstance = {
    id: string;
    project_id: string;
    name: string;
    engine: string;
    version: string;
    database_name: string;
    username: string;
    cpu_limit: number;
    memory_mb: number;
    desired_state: string;
    status: string;
    error: string;
    public_port?: number;
    public_allow?: string;
};

type ConnectionInfo = {
    host: string;
    port: number;
    database: string;
    username: string;
    password: string;
    uri: string;
};

type DBBackup = {
    id: string;
    status: string;
    size_bytes: number;
    created_at: string;
};

type S3Conn = {
    id: string;
    name: string;
    bucket: string;
};

type Props = {
    tab: DatabaseTab;
    database: DBInstance;
    project_name: string;
    runtime_state: string;
    database_names: string[];
    connection: ConnectionInfo;
    backups: DBBackup[];
    s3_connections: S3Conn[];
    logs: string[];
};

function CopyValue({ value }: { value: string }) {
    const t = useT();
    const [copied, setCopied] = useState(false);
    return (
        <div className="flex items-center gap-2">
            <code dir="ltr" className="min-w-0 flex-1 break-all border border-line bg-bg px-3 py-2 font-mono text-xs">
                {value}
            </code>
            <Button
                type="button"
                variant="ghost"
                onClick={() => {
                    void navigator.clipboard.writeText(value);
                    setCopied(true);
                    setTimeout(() => setCopied(false), 1800);
                }}
            >
                {copied ? t.common.copied : t.common.copy}
            </Button>
        </div>
    );
}

function Detail({ label, children }: { label: string; children: ReactNode }) {
    return (
        <div>
            <dt className="text-xs text-muted">{label}</dt>
            <dd className="mt-1">{children}</dd>
        </div>
    );
}

export default function DatabaseShow({
    tab,
    database: d,
    project_name,
    runtime_state,
    database_names,
    connection,
    backups,
    s3_connections,
    logs,
}: Props) {
    const t = useT();
    const can = useCan();
    const { status } = usePage<SharedProps & { status?: string | null }>().props;
    const [busy, setBusy] = useState<string | null>(null);
    const [showSecret, setShowSecret] = useState(false);
    const [confirmName, setConfirmName] = useState('');

    const backupForm = useForm({
        s3_connection_id: s3_connections[0]?.id ?? '',
        database_name: d.database_name,
    });

    const publicForm = useForm({
        port: String(d.public_port ?? 0),
        allow: d.public_allow ?? '',
    });

    function runAction(action: 'start' | 'stop' | 'restart') {
        setBusy(action);
        router.post(
            `/databases/${d.id}/${action}`,
            {},
            {
                preserveScroll: true,
                onFinish: () => setBusy(null),
            },
        );
    }

    function submitBackup(e: FormEvent) {
        e.preventDefault();
        backupForm.post(`/databases/${d.id}/backups`);
    }

    function submitPublic(e: FormEvent) {
        e.preventDefault();
        router.put(`/databases/${d.id}/public`, {
            port: Number(publicForm.data.port) || 0,
            allow: publicForm.data.allow,
        });
    }

    function remove(e: FormEvent) {
        e.preventDefault();
        if (confirmName !== d.name) return;
        setBusy('delete');
        router.delete(`/databases/${d.id}`, {
            onFinish: () => setBusy(null),
        });
    }

    const effectiveStatus =
        d.status === 'running' && runtime_state && runtime_state !== 'running' ? runtime_state : d.status;
    const ready = d.status === 'running' && d.desired_state === 'running';
    const active = effectiveStatus === 'running' || effectiveStatus === 'restarting';
    const isBusy = busy !== null || d.status === 'provisioning' || d.status === 'stopping';

    return (
        <div className="space-y-6">
            <Head title={d.name} />
            <PageHeader
                title={
                    <>
                        {d.name} <DatabaseStatus value={effectiveStatus} />
                    </>
                }
                crumbs={
                    <Link href="/databases" className="hover:text-fg">
                        {t.databases.title}
                    </Link>
                }
                subtitle={`${d.engine === 'postgres' ? 'PostgreSQL' : 'MariaDB'} ${d.version}`}
                actions={
                    <>
                        <div className="flex items-center gap-2">
                            <Button variant="ghost" disabled={isBusy || ready} onClick={() => runAction('start')}>
                                {t.databases.start}
                            </Button>
                            <ConfirmButton
                                variant="ghost"
                                label={t.databases.stop}
                                confirm={t.databases.confirmStop}
                                disabled={isBusy || (!active && d.desired_state === 'stopped')}
                                pending={busy === 'stop'}
                                onConfirm={() => runAction('stop')}
                            />
                            <ConfirmButton
                                variant="ghost"
                                label={t.databases.restart}
                                confirm={t.databases.confirmRestart}
                                disabled={isBusy || !active}
                                pending={busy === 'restart'}
                                onConfirm={() => runAction('restart')}
                            />
                        </div>
                        <div className="border-s border-line ps-3">
                            <Button
                                variant="ghost"
                                className="whitespace-nowrap"
                                disabled={isBusy || !ready}
                                onClick={() =>
                                    window.open(`/api/databases/${d.id}/adminer/`, '_blank', 'noopener,noreferrer')
                                }
                            >
                                {t.databases.openAdminer}
                                <span aria-hidden="true">↗</span>
                            </Button>
                        </div>
                    </>
                }
            />

            {d.error && <ErrorNote>{d.error}</ErrorNote>}
            {status && status.startsWith('db-error:') && <ErrorNote>{status.replace('db-error: ', '')}</ErrorNote>}

            <nav aria-label={t.databases.title} className="flex gap-4 overflow-x-auto border-b border-line">
                {databaseTabs.map((key) => (
                    <Link
                        key={key}
                        href={`/databases/${d.id}?tab=${key}`}
                        aria-current={tab === key ? 'page' : undefined}
                        className={cx(
                            'border-b-2 px-1 py-2 text-sm whitespace-nowrap',
                            tab === key ? 'border-accent text-accent' : 'border-transparent text-muted hover:text-fg',
                        )}
                    >
                        {key === 'backups' ? t.databases.backupsTab : t.databases[key]}
                    </Link>
                ))}
            </nav>

            {tab === 'overview' && (
                <Panel title={t.databases.overview}>
                    <dl className="grid gap-x-6 gap-y-4 p-4 text-sm sm:grid-cols-2 xl:grid-cols-3">
                        <Detail label={t.databases.project}>
                            <Link href={`/projects/${d.project_id}`} className="text-accent hover:underline">
                                {project_name}
                            </Link>
                        </Detail>
                        <Detail label={t.databases.database}>
                            <span dir="ltr" className="font-mono text-xs">
                                {d.database_name}
                            </span>
                        </Detail>
                        <Detail label={t.databases.username}>
                            <span dir="ltr" className="font-mono text-xs">
                                {d.username}
                            </span>
                        </Detail>
                        <Detail label={t.databases.cpu}>{d.cpu_limit > 0 ? `${d.cpu_limit} vCPU` : 'Unlimited'}</Detail>
                        <Detail label={t.databases.memory}>
                            {d.memory_mb > 0 ? `${d.memory_mb} MB` : 'Unlimited'}
                        </Detail>
                        <Detail label="Host">
                            <span dir="ltr" className="font-mono text-xs">
                                {connection.host}:{connection.port}
                            </span>
                        </Detail>
                    </dl>
                </Panel>
            )}

            {tab === 'access' && (
                <Panel title={t.databases.databasesList}>
                    <ul className="divide-y divide-line text-sm">
                        {(database_names.length > 0 ? database_names : [d.database_name]).map((name) => (
                            <li key={name} className="flex items-center justify-between px-4 py-3 font-mono text-xs">
                                <span>{name}</span>
                                <Badge tone="muted">{d.username}</Badge>
                            </li>
                        ))}
                    </ul>
                </Panel>
            )}

            {tab === 'connection' && (
                <div className="space-y-5">
                    <Panel title={t.databases.reference}>
                        <div className="space-y-3 p-4">
                            <p className="text-xs text-muted">{t.databases.referenceHint}</p>
                            <CopyValue value={`\${db.${d.name}.URL}`} />
                            <p className="text-xs text-muted">
                                {['HOST', 'PORT', 'DATABASE', 'USERNAME', 'PASSWORD']
                                    .map((key) => `\${db.${d.name}.${key}}`)
                                    .join(' · ')}
                            </p>
                        </div>
                    </Panel>
                    <Panel title={t.databases.connection}>
                        <div className="space-y-4 p-4">
                            <p className="text-xs text-muted">{t.databases.revealHint}</p>
                            <Button variant="ghost" onClick={() => setShowSecret((v) => !v)}>
                                {showSecret ? t.databases.hide : t.databases.reveal}
                            </Button>
                            {showSecret && (
                                <div className="space-y-4">
                                    <div>
                                        <p className="mb-1 text-xs text-muted">URL</p>
                                        <CopyValue value={connection.uri} />
                                    </div>
                                    <div>
                                        <p className="mb-1 text-xs text-muted">HOST</p>
                                        <CopyValue value={connection.host} />
                                    </div>
                                    <div>
                                        <p className="mb-1 text-xs text-muted">PORT</p>
                                        <CopyValue value={String(connection.port)} />
                                    </div>
                                    <div>
                                        <p className="mb-1 text-xs text-muted">DATABASE</p>
                                        <CopyValue value={connection.database} />
                                    </div>
                                    <div>
                                        <p className="mb-1 text-xs text-muted">USERNAME</p>
                                        <CopyValue value={connection.username} />
                                    </div>
                                    <div>
                                        <p className="mb-1 text-xs text-muted">PASSWORD</p>
                                        <CopyValue value={connection.password} />
                                    </div>
                                </div>
                            )}
                        </div>
                    </Panel>
                </div>
            )}

            {tab === 'backups' && (
                <div className="space-y-4">
                    <Panel title={t.databases.backupsTab}>
                        {s3_connections.length === 0 ? (
                            <div className="p-5 text-sm text-muted">
                                Configure an S3 destination in{' '}
                                <Link href="/storage?tab=connections" className="text-accent hover:underline">
                                    {t.shell.storage}
                                </Link>{' '}
                                to run database backups.
                            </div>
                        ) : (
                            <form onSubmit={submitBackup} className="flex max-w-xl flex-wrap items-end gap-3 p-4">
                                <label className="block min-w-[12rem] flex-1 space-y-1 text-xs text-muted">
                                    <span>S3 destination</span>
                                    <select
                                        value={backupForm.data.s3_connection_id}
                                        onChange={(e) => backupForm.setData('s3_connection_id', e.target.value)}
                                        className="block h-9 w-full border border-line bg-bg px-3 text-sm text-fg"
                                    >
                                        {s3_connections.map((c) => (
                                            <option key={c.id} value={c.id}>
                                                {c.name} ({c.bucket})
                                            </option>
                                        ))}
                                    </select>
                                </label>
                                <Button type="submit" disabled={backupForm.processing}>
                                    {backupForm.processing ? t.common.working : 'Back up now'}
                                </Button>
                            </form>
                        )}
                    </Panel>
                    <Panel title="Backup history">
                        {backups.length === 0 ? (
                            <Empty title="No backups yet" />
                        ) : (
                            <ul className="divide-y divide-line">
                                {backups.map((b) => (
                                    <li key={b.id} className="flex items-center justify-between px-4 py-3 text-sm">
                                        <div className="flex items-center gap-2">
                                            <Badge tone={b.status === 'completed' ? 'accent' : 'muted'}>
                                                {b.status}
                                            </Badge>
                                            <span className="text-xs text-muted">{formatBytes(b.size_bytes)}</span>
                                        </div>
                                        <span className="text-xs text-muted">{timeAgo(b.created_at)}</span>
                                    </li>
                                ))}
                            </ul>
                        )}
                    </Panel>
                </div>
            )}

            {tab === 'logs' && (
                <Panel
                    title={t.databases.logs}
                    actions={
                        <Button variant="ghost" onClick={() => router.reload({ only: ['logs'] })}>
                            Refresh
                        </Button>
                    }
                >
                    <div className="p-4">
                        <pre
                            dir="ltr"
                            tabIndex={0}
                            aria-label={t.databases.logs}
                            className="max-h-[32rem] overflow-auto whitespace-pre-wrap break-all text-xs leading-relaxed"
                        >
                            {logs.length ? logs.join('\n') : t.databases.noLogs}
                        </pre>
                    </div>
                </Panel>
            )}

            {tab === 'metrics' && (
                <Panel title={t.databases.metrics}>
                    <p className="p-5 text-xs text-muted">
                        Container CPU, memory, and disk usage metrics appear here once the container is running.
                    </p>
                </Panel>
            )}

            {tab === 'settings' && (
                <div className="space-y-6">
                    {can.admin && (
                        <Panel title="Public access">
                            <form onSubmit={submitPublic} className="max-w-lg space-y-4 p-4">
                                <Field
                                    label="Public port (0 = disabled)"
                                    name="port"
                                    type="number"
                                    min={0}
                                    max={65535}
                                    value={publicForm.data.port}
                                    onChange={(e) => publicForm.setData('port', e.target.value)}
                                />
                                <Field
                                    label="Allowed CIDRs (optional)"
                                    name="allow"
                                    dir="ltr"
                                    placeholder="203.0.113.10/32"
                                    value={publicForm.data.allow}
                                    onChange={(e) => publicForm.setData('allow', e.target.value)}
                                />
                                {status === 'db-public-updated' && (
                                    <p className="text-xs text-accent">{t.common.saved}</p>
                                )}
                                <Button type="submit">{t.common.save}</Button>
                            </form>
                        </Panel>
                    )}

                    {can.remove && (
                        <Panel title={t.databases.remove}>
                            <div className="max-w-xl space-y-4 p-4">
                                <p className="text-sm text-muted">{t.databases.deleteHint}</p>
                                <form className="space-y-4" onSubmit={remove}>
                                    <Field
                                        name="confirm-name"
                                        label={t.databases.confirmName}
                                        placeholder={d.name}
                                        autoComplete="off"
                                        value={confirmName}
                                        onChange={(e) => setConfirmName(e.target.value)}
                                    />
                                    <Button variant="danger" disabled={isBusy || confirmName !== d.name}>
                                        {busy === 'delete' ? t.common.working : t.databases.remove}
                                    </Button>
                                </form>
                            </div>
                        </Panel>
                    )}
                </div>
            )}
        </div>
    );
}

DatabaseShow.layout = (page: ReactNode) => <AppLayout>{page}</AppLayout>;

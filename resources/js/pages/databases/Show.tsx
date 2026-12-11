import { Head, Link, router, useForm, usePage } from '@inertiajs/react';
import { type FormEvent, type ReactNode, useState } from 'react';

import { Badge, Button, ConfirmButton, cx, Empty, ErrorNote, Field, PageHeader, Panel } from '@/components/ui';
import AppLayout from '@/layouts/AppLayout';
import { useCan } from '@/lib/can';
import { formatBytes, timeAgo } from '@/lib/format';
import { useT } from '@/lib/i18n';
import type { SharedProps } from '@/types';

const dbTabs = ['access', 'backups', 'logs', 'settings'] as const;
type DBTab = (typeof dbTabs)[number];

type DBInstance = {
    id: string;
    name: string;
    engine: string;
    version: string;
    database_name: string;
    username: string;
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
    tab: DBTab;
    database: DBInstance;
    runtime_state: string;
    database_names: string[];
    connection: ConnectionInfo;
    backups: DBBackup[];
    s3_connections: S3Conn[];
    logs: string[];
};

export default function DatabaseShow({
    tab,
    database,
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
    const [deleting, setDeleting] = useState(false);
    const [showSecret, setShowSecret] = useState(false);
    const [copied, setCopied] = useState(false);

    const backupForm = useForm({
        s3_connection_id: s3_connections[0]?.id ?? '',
        database_name: database.database_name,
    });

    const publicForm = useForm({
        port: String(database.public_port ?? 0),
        allow: database.public_allow ?? '',
    });

    function runAction(action: 'start' | 'stop' | 'restart') {
        setBusy(action);
        router.post(
            `/databases/${database.id}/${action}`,
            {},
            {
                preserveScroll: true,
                onFinish: () => setBusy(null),
            },
        );
    }

    function submitBackup(e: FormEvent) {
        e.preventDefault();
        backupForm.post(`/databases/${database.id}/backups`);
    }

    function submitPublic(e: FormEvent) {
        e.preventDefault();
        router.put(`/databases/${database.id}/public`, {
            port: Number(publicForm.data.port) || 0,
            allow: publicForm.data.allow,
        });
    }

    function remove() {
        setDeleting(true);
        router.delete(`/databases/${database.id}`, {
            onFinish: () => setDeleting(false),
        });
    }

    function copyURI() {
        void navigator.clipboard.writeText(connection.uri);
        setCopied(true);
        setTimeout(() => setCopied(false), 2000);
    }

    const effectiveStatus = runtime_state || database.status;

    return (
        <div className="space-y-6">
            <Head title={database.name} />
            <PageHeader
                crumbs={
                    <nav className="flex items-center gap-1.5 text-xs text-muted">
                        <Link href="/databases" className="hover:text-fg">
                            {t.databases.title}
                        </Link>
                        <span aria-hidden>/</span>
                        <span className="text-fg">{database.name}</span>
                    </nav>
                }
                title={database.name}
                subtitle={
                    <span className="flex flex-wrap items-center gap-2">
                        <Badge tone={database.error ? 'danger' : effectiveStatus === 'running' ? 'accent' : 'muted'}>
                            {effectiveStatus}
                        </Badge>
                        <span>
                            {database.engine === 'postgres' ? 'PostgreSQL' : 'MariaDB'} {database.version}
                        </span>
                    </span>
                }
                actions={
                    <div className="flex flex-wrap items-center gap-2">
                        {database.desired_state === 'stopped' ? (
                            <Button disabled={busy !== null} onClick={() => runAction('start')}>
                                {busy === 'start' ? 'Starting…' : 'Start'}
                            </Button>
                        ) : (
                            <>
                                <Button variant="ghost" disabled={busy !== null} onClick={() => runAction('restart')}>
                                    {busy === 'restart' ? 'Restarting…' : 'Restart'}
                                </Button>
                                <Button variant="ghost" disabled={busy !== null} onClick={() => runAction('stop')}>
                                    {busy === 'stop' ? 'Stopping…' : 'Stop'}
                                </Button>
                            </>
                        )}
                    </div>
                }
            />

            {database.error && <ErrorNote>{database.error}</ErrorNote>}
            {status && status.startsWith('db-error:') && <ErrorNote>{status.replace('db-error: ', '')}</ErrorNote>}

            <nav className="flex gap-1 border-b border-line" aria-label={database.name}>
                {dbTabs.map((name) => (
                    <Link
                        key={name}
                        href={`/databases/${database.id}?tab=${name}`}
                        className={cx(
                            'border-b-2 px-3 py-1.5 text-sm capitalize',
                            name === tab ? 'border-accent text-fg' : 'border-transparent text-muted hover:text-fg',
                        )}
                    >
                        {name}
                    </Link>
                ))}
            </nav>

            {tab === 'access' && (
                <Panel
                    title="Internal connection"
                    actions={
                        <div className="flex gap-2">
                            <Button variant="ghost" onClick={() => setShowSecret((v) => !v)}>
                                {showSecret ? 'Hide password' : 'Reveal password'}
                            </Button>
                            <Button variant="ghost" onClick={copyURI}>
                                {copied ? 'Copied URI' : 'Copy URI'}
                            </Button>
                        </div>
                    }
                >
                    <dl className="grid gap-4 p-5 text-sm sm:grid-cols-2">
                        <div>
                            <dt className="text-xs text-muted">Host (Docker network)</dt>
                            <dd dir="ltr" className="font-mono text-xs">
                                {connection.host}
                            </dd>
                        </div>
                        <div>
                            <dt className="text-xs text-muted">Port</dt>
                            <dd dir="ltr" className="font-mono text-xs">
                                {connection.port}
                            </dd>
                        </div>
                        <div>
                            <dt className="text-xs text-muted">Username</dt>
                            <dd dir="ltr" className="font-mono text-xs">
                                {connection.username}
                            </dd>
                        </div>
                        <div>
                            <dt className="text-xs text-muted">Password</dt>
                            <dd dir="ltr" className="font-mono text-xs">
                                {showSecret ? connection.password || '—' : '••••••••••••••••'}
                            </dd>
                        </div>
                        <div className="sm:col-span-2">
                            <dt className="text-xs text-muted">Connection URI</dt>
                            <dd dir="ltr" className="mt-1 break-all border border-line bg-bg p-2.5 font-mono text-xs">
                                {showSecret
                                    ? connection.uri
                                    : connection.uri.replace(
                                          `:${encodeURIComponent(connection.password)}@`,
                                          ':••••••••@',
                                      )}
                            </dd>
                        </div>
                        <div className="sm:col-span-2">
                            <dt className="text-xs text-muted">{t.databases.databasesList}</dt>
                            <dd dir="ltr" className="font-mono text-xs">
                                {database_names.length > 0 ? database_names.join(', ') : database.database_name}
                            </dd>
                        </div>
                        {database.public_port ? (
                            <div>
                                <dt className="text-xs text-muted">Public port</dt>
                                <dd dir="ltr" className="font-mono text-xs">
                                    {database.public_port}
                                </dd>
                            </div>
                        ) : null}
                    </dl>
                </Panel>
            )}

            {tab === 'backups' && (
                <div className="space-y-4">
                    <Panel title="Run backup">
                        {s3_connections.length === 0 ? (
                            <div className="p-5 text-sm text-muted">
                                Configure an S3 destination in{' '}
                                <Link href="/storage" className="text-accent hover:underline">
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
                                    {backupForm.processing ? 'Starting…' : 'Back up now'}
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
                    title="Container logs"
                    actions={
                        <Button variant="ghost" onClick={() => router.reload({ only: ['logs'] })}>
                            Refresh
                        </Button>
                    }
                >
                    <pre
                        dir="ltr"
                        className="max-h-[32rem] overflow-auto bg-bg p-4 font-mono text-xs leading-relaxed text-fg"
                    >
                        {logs.length === 0 ? 'No logs available yet.' : logs.join('\n')}
                    </pre>
                </Panel>
            )}

            {tab === 'settings' && (
                <div className="space-y-6">
                    {can.admin && (
                        <Panel title="Public port access">
                            <form onSubmit={submitPublic} className="max-w-lg space-y-4 p-5">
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
                                    label="Allowed CIDRs (optional, comma-separated)"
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

                    <Panel title="Danger zone">
                        <div className="p-5">
                            {can.remove ? (
                                <ConfirmButton
                                    label={t.common.delete}
                                    confirm={t.common.yesDelete}
                                    pending={deleting}
                                    onConfirm={remove}
                                />
                            ) : (
                                <p className="text-xs text-muted">{t.common.adminOnly}</p>
                            )}
                        </div>
                    </Panel>
                </div>
            )}
        </div>
    );
}

DatabaseShow.layout = (page: ReactNode) => <AppLayout>{page}</AppLayout>;

import { useLiveReload } from '@/lib/live';
import { Head, Link, router, useForm, usePage } from '@inertiajs/react';
import { useMutation, useQueryClient } from '@tanstack/react-query';
import { type FormEvent, type ReactNode, useState } from 'react';

import { DatabaseHost, ServerPicker, useServers } from '@/components/app-placement';
import { EditVpc, VpcChoice, VpcLabel } from '@/components/vpc';
import { api } from '../settings/api';
import { ActionsMenu } from '@/components/actions-menu';
import { DatabaseSelect, DatabaseStatus } from '@/components/database-controls';
import { ConfirmDialog, ConfirmModal } from '@/components/confirm-dialog';
import { Sheet, SheetActions } from '@/components/sheet';
import {
    Badge,
    Button,
    ConfirmButton,
    cx,
    Empty,
    ErrorNote,
    Field,
    PageHeader,
    Panel,
    QueryState,
} from '@/components/ui';
import { ResourceMetrics } from '@/components/resource-metrics';
import { DatabaseAccess, type Catalog } from './Access';
import { DatabaseBackupPolicies, type Policy } from './BackupPolicies';
import { CopyValue } from './CopyValue';
import { DatabaseLogs } from './Logs';
import AppLayout from '@/layouts/AppLayout';
import { useCan } from '@/lib/can';

import { useT } from '@/lib/i18n';
import { useLiveData } from '@/lib/overview-metrics';
import type { SharedProps } from '@/types';

const databaseTabs = ['overview', 'access', 'connection', 'backups', 'logs', 'metrics', 'settings'] as const;
type DatabaseTab = (typeof databaseTabs)[number];

export type DBInstance = {
    /** null: the project's network, as before VPCs. '': isolated. */
    vpc: string | null;
    worker_id?: string;
    swarm_service: boolean;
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

type DBBackup = {
    s3_connection_id: string;
    id: string;
    status: string;
    size_bytes: number;
    scope: string;
    ready: boolean;
    error: string;
    policy_id?: string;
    database_name: string;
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
    catalog: Catalog;
    operation_pending: boolean;
    host: string;
    volume: string;
    projects: { id: string; name: string }[];
    backups: DBBackup[];
    policies: Policy[];
    s3_connections: S3Conn[];
};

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
    catalog,
    operation_pending,
    host,
    volume,
    projects,
    backups,
    policies,
    s3_connections,
}: Props) {
    const t = useT();
    const can = useCan();
    const { status } = usePage<SharedProps & { status?: string | null }>().props;
    const [busy, setBusy] = useState<string | null>(null);

    const [restore, setRestore] = useState<DBBackup | null>(null);
    const [confirmName, setConfirmName] = useState('');

    const backupForm = useForm({
        operation: '',
        s3_connection_id: s3_connections[0]?.id ?? '',
        database_name: '',
    });

    useLiveReload('database', 'database runtime_state database_names backups catalog operation_pending policies');
    const projectForm = useForm({ project_id: d.project_id });

    const [creating, setCreating] = useState(false);
    const [deleting, setDeleting] = useState<string | null>(null);
    const removeBackup = useForm({ operation: '' });
    function runAction(action: 'start' | 'stop' | 'restart') {
        setBusy(action);
        router.post(
            `/databases/${d.id}/${action}?tab=${tab}`,
            {},
            {
                preserveScroll: true,
                onFinish: () => setBusy(null),
            },
        );
    }

    function submitBackup(e: FormEvent) {
        e.preventDefault();
        backupForm.post(`/databases/${d.id}/backups`, { onSuccess: () => setCreating(false) });
    }

    function remove(e: FormEvent) {
        e.preventDefault();
        if (confirmName !== d.name) return;
        setBusy('delete');
        router.delete(`/databases/${d.id}`, {
            data: { name: confirmName },
            onFinish: () => setBusy(null),
        });
    }

    const effectiveStatus =
        d.status === 'running' && runtime_state && runtime_state !== 'running' ? runtime_state : d.status;
    const ready = d.status === 'running' && runtime_state === 'running' && d.desired_state === 'running';
    const active = ['running', 'restarting', 'paused'].includes(runtime_state);
    const isBusy = operation_pending || busy !== null || d.status === 'provisioning' || d.status === 'stopping';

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
                                    window.open(`/databases/${d.id}/adminer/`, '_blank', 'noopener,noreferrer')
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
                <>
                    <Panel title={t.databases.overview}>
                        <dl className="grid gap-x-6 gap-y-4 p-4 text-sm sm:grid-cols-2 xl:grid-cols-3">
                            <Detail label={t.databases.project}>
                                <Link href={`/projects/${d.project_id}`} className="text-accent hover:underline">
                                    {project_name}
                                </Link>
                            </Detail>
                            <Detail label={t.databases.database}>{d.database_name}</Detail>
                            <Detail label={t.databases.username}>{d.username}</Detail>
                            <Detail label={t.databases.host}>{host}</Detail>
                            <Detail label={t.databases.runtime}>
                                <DatabaseStatus value={runtime_state || 'unavailable'} />
                            </Detail>
                            <Detail label={t.databases.cpu}>{d.cpu_limit || t.databases.unlimited}</Detail>
                            <Detail label={t.databases.memory}>{d.memory_mb || t.databases.unlimited}</Detail>
                            <Detail label={t.databases.volume}>
                                {volume} <DatabaseHost worker={d.worker_id} />
                            </Detail>
                        </dl>
                    </Panel>
                    <p className="text-xs text-muted">{t.databases.privateHint}</p>
                </>
            )}
            {tab === 'access' && <DatabaseAccess key={d.id} d={d} catalog={catalog} ready={ready} busy={isBusy} />}

            {tab === 'connection' && <Connection key={d.id} d={d} />}

            {tab === 'backups' && (
                <div className="space-y-4">
                    <DatabaseBackupPolicies
                        id={d.id}
                        busy={isBusy}
                        policies={policies}
                        storage={s3_connections}
                        names={database_names}
                    />
                    {s3_connections.length === 0 && (
                        <p className="border border-line p-4 text-sm text-muted">
                            {t.databases.noBackupStorage}{' '}
                            <Link className="text-accent hover:underline" href="/storage?tab=connections">
                                {t.databases.backupStorage} ↗
                            </Link>
                        </p>
                    )}
                    {!ready && <p className="text-xs text-muted">{t.databases.requiresRunning}</p>}
                    <Panel
                        title={t.databases.backupsTab}
                        actions={
                            <Button
                                variant="ghost"
                                disabled={!ready || isBusy || !s3_connections.length}
                                onClick={() => {
                                    backupForm.clearErrors();
                                    setCreating(true);
                                }}
                            >
                                {t.databases.backupNow}
                            </Button>
                        }
                    >
                        {backups.length === 0 && <Empty title={t.databases.noBackups} />}
                        <ul className="divide-y divide-line">
                            {backups.map((b) => (
                                <li key={b.id} className="flex flex-wrap items-center justify-between gap-3 p-4">
                                    <div className="min-w-0 space-y-1">
                                        <div className="flex flex-wrap items-center gap-2 text-sm">
                                            {b.scope === 'instance' ? (
                                                <span>{t.databases.wholeInstanceShort}</span>
                                            ) : (
                                                <code>{b.database_name}</code>
                                            )}
                                            <span className="text-xs text-muted">
                                                {b.policy_id ? t.databases.scheduledBackup : t.databases.manualBackup}
                                            </span>
                                            <Badge
                                                tone={
                                                    b.status === 'failed'
                                                        ? 'danger'
                                                        : b.status === 'succeeded'
                                                          ? 'muted'
                                                          : 'warn'
                                                }
                                            >
                                                {b.status}
                                            </Badge>
                                        </div>
                                        <p className="text-xs text-muted">
                                            {new Date(b.created_at).toLocaleString()} ·{' '}
                                            {s3_connections.find((s) => s.id === b.s3_connection_id)?.name ??
                                                t.databases.backupStorage}{' '}
                                            · {(b.size_bytes / 1024 / 1024).toFixed(2)} MiB
                                        </p>
                                        {b.error && <p className="text-xs text-danger">{b.error}</p>}
                                    </div>
                                    <ActionsMenu
                                        label={t.databases.actions}
                                        ariaLabel={`${t.databases.actions} · ${b.id}`}
                                        items={[
                                            {
                                                label:
                                                    b.scope === 'instance'
                                                        ? t.databases.restoreInstance
                                                        : t.databases.restoreBackup,
                                                disabled:
                                                    isBusy ||
                                                    !b.ready ||
                                                    b.status !== 'succeeded' ||
                                                    (b.scope !== 'instance' && !ready),
                                                onSelect: () => {
                                                    backupForm.clearErrors();
                                                    setRestore(b);
                                                },
                                            },
                                            ...(can.remove
                                                ? [
                                                      {
                                                          label: removeBackup.processing
                                                              ? t.common.working
                                                              : t.databases.deleteBackup,
                                                          danger: true,
                                                          disabled:
                                                              isBusy ||
                                                              removeBackup.processing ||
                                                              (b.status !== 'succeeded' && b.status !== 'failed'),
                                                          onSelect: () => setDeleting(b.id),
                                                      },
                                                  ]
                                                : []),
                                        ]}
                                    />
                                </li>
                            ))}
                        </ul>
                    </Panel>
                    <ConfirmModal
                        open={deleting !== null}
                        onOpenChange={(open) => {
                            if (!open) setDeleting(null);
                        }}
                        title={t.databases.deleteBackupTitle}
                        message={t.databases.deleteBackupMessage}
                        confirm={t.databases.confirmDeleteBackup}
                        onConfirm={() => {
                            if (deleting) removeBackup.delete(`/databases/${d.id}/backups/${deleting}`);
                        }}
                    />
                    <Sheet
                        open={creating}
                        onOpenChange={setCreating}
                        title={t.databases.backupNow}
                        description={t.databases.backupHint}
                    >
                        <form className="space-y-5 p-5" onSubmit={submitBackup}>
                            <DatabaseSelect
                                label={t.databases.backupTarget}
                                value={backupForm.data.database_name || '__instance__'}
                                onChange={(v) => backupForm.setData('database_name', v === '__instance__' ? '' : v)}
                            >
                                <option value="__instance__">{t.databases.wholeInstance}</option>
                                {database_names.map((name) => (
                                    <option key={name} value={name}>
                                        {name}
                                    </option>
                                ))}
                            </DatabaseSelect>
                            <DatabaseSelect
                                label={t.databases.backupStorage}
                                value={backupForm.data.s3_connection_id}
                                onChange={(v) => backupForm.setData('s3_connection_id', v)}
                            >
                                {s3_connections.map((s) => (
                                    <option key={s.id} value={s.id}>
                                        {s.name} · {s.bucket}
                                    </option>
                                ))}
                            </DatabaseSelect>
                            {Object.values(backupForm.errors)[0] && (
                                <ErrorNote>{Object.values(backupForm.errors)[0]}</ErrorNote>
                            )}
                            <SheetActions>
                                <Button
                                    disabled={
                                        isBusy || !ready || backupForm.processing || !backupForm.data.s3_connection_id
                                    }
                                >
                                    {t.databases.backupNow}
                                </Button>
                            </SheetActions>
                        </form>
                    </Sheet>

                    {removeBackup.errors.operation && <ErrorNote>{removeBackup.errors.operation}</ErrorNote>}
                    <Sheet
                        open={!!restore}
                        onOpenChange={(open) => {
                            if (!open) setRestore(null);
                        }}
                        title={restore?.scope === 'instance' ? t.databases.restoreInstance : t.databases.restoreBackup}
                        description={
                            restore?.scope === 'instance' ? t.databases.restoreInstanceHint : t.databases.restoreHint
                        }
                    >
                        {restore && <RestoreForm id={d.id} backup={restore} onDone={() => setRestore(null)} />}
                    </Sheet>
                </div>
            )}
            {tab === 'logs' && <DatabaseLogs id={d.id} />}
            {tab === 'metrics' && <ResourceMetrics endpoint={`/databases/${d.id}/metrics`} />}

            {tab === 'settings' && (
                <div className="space-y-5">
                    <DatabasePlacement key={JSON.stringify([d.id, d.vpc, d.swarm_service])} d={d} busy={isBusy} />
                    <Panel title={t.databases.project}>
                        <form
                            className="max-w-xl space-y-4 p-4"
                            onSubmit={(e) => {
                                e.preventDefault();
                                projectForm.patch(`/databases/${d.id}`);
                            }}
                        >
                            <fieldset className="space-y-4" disabled={isBusy || projectForm.processing}>
                                <label className="block space-y-1.5 text-xs text-muted">
                                    <span>{t.databases.project}</span>
                                    <select
                                        className="block h-9 w-full border border-line bg-bg px-3 text-sm text-fg"
                                        value={projectForm.data.project_id}
                                        onChange={(e) => projectForm.setData('project_id', e.target.value)}
                                    >
                                        {projects.map((p) => (
                                            <option key={p.id} value={p.id}>
                                                {p.name}
                                            </option>
                                        ))}
                                    </select>
                                </label>
                                <p className="text-xs text-muted">
                                    {d.vpc == null ? t.databases.projectMoveHint : <VpcLabel value={d.vpc} />}
                                </p>
                                {projectForm.errors.project_id && (
                                    <ErrorNote>{projectForm.errors.project_id}</ErrorNote>
                                )}
                                {status === 'db-project-updated' && (
                                    <p className="text-xs text-accent">{t.databases.projectSaved}</p>
                                )}
                                <Button
                                    type="submit"
                                    disabled={
                                        isBusy || projectForm.processing || projectForm.data.project_id === d.project_id
                                    }
                                >
                                    {projectForm.processing ? t.common.saving : t.common.save}
                                </Button>
                            </fieldset>
                        </form>
                    </Panel>
                    {can.admin && <DatabasePublicAccess d={d} busy={isBusy} ready={ready} />}
                    {can.remove && (
                        <Panel title={t.databases.remove}>
                            <div className="max-w-xl space-y-4 p-4">
                                <p className="text-sm text-muted">{t.databases.deleteHint}</p>
                                <code className="block break-all text-xs">{volume}</code>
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

function DatabasePlacement({ d, busy }: { d: DBInstance; busy: boolean }) {
    const t = useT();
    const client = useQueryClient();
    const servers = useServers();
    const [vpc, setVpc] = useState<string | null | undefined>(d.vpc);
    const [swarm, setSwarm] = useState(d.swarm_service);
    const stopped = d.status === 'stopped' && d.desired_state === 'stopped';
    const save = useMutation({
        mutationFn: () =>
            api(`/databases/${d.id}/placement`, {
                method: 'PUT',
                body: {
                    vpc: vpc === d.vpc ? undefined : vpc,
                    swarm_service: swarm === d.swarm_service ? undefined : swarm,
                },
            }),
        onSuccess: () => {
            void client.invalidateQueries({ queryKey: ['vpcs'] });
            router.reload();
        },
    });
    return (
        <Panel title={t.project.dbPlacement}>
            <form
                className="max-w-xl space-y-4 p-4 text-sm"
                onSubmit={(e) => {
                    e.preventDefault();
                    save.mutate();
                }}
            >
                <p>
                    {t.servers.current} · {d.swarm_service ? 'Swarm' : t.servers.container} · <VpcLabel value={d.vpc} />
                </p>
                <p className="text-xs text-muted">VPC</p>
                <EditVpc value={vpc} onChange={setVpc} legacy={d.vpc == null} />
                {servers.owner && (
                    <label className="flex items-center gap-2">
                        <input
                            type="checkbox"
                            checked={swarm}
                            disabled={!!d.worker_id || !servers.data?.enabled}
                            onChange={(e) => setSwarm(e.target.checked)}
                        />
                        Swarm · {t.servers.manager}
                    </label>
                )}
                <p className="text-xs text-muted">{t.project.dbVpcHint}</p>
                {!stopped && <p className="text-xs text-warn">{t.project.stopFirst}</p>}
                {save.error && <ErrorNote>{save.error.message}</ErrorNote>}
                <Button
                    disabled={
                        busy ||
                        !stopped ||
                        vpc === undefined ||
                        save.isPending ||
                        (vpc === d.vpc && swarm === d.swarm_service)
                    }
                >
                    {t.common.save}
                </Button>
            </form>
        </Panel>
    );
}

function RestoreForm({ id, backup, onDone }: { id: string; backup: DBBackup; onDone: () => void }) {
    const t = useT().databases;
    const instance = backup.scope === 'instance';
    const form = useForm({ name: '', operation: '' });
    const [vpc, setVpc] = useState<string | null>(null);
    const [worker, setWorker] = useState('');
    return (
        <form
            className="space-y-4 p-5"
            onSubmit={(e) => {
                e.preventDefault();
                if (instance) form.transform((data) => ({ ...data, vpc: vpc ?? '', worker_id: worker }));
                form.post(`/databases/${id}/backups/${backup.id}/restore`, { onSuccess: onDone });
            }}
        >
            {instance && <VpcChoice value={vpc} onChange={setVpc} />}
            <Field
                required
                name="name"
                autoFocus
                label={instance ? t.newInstanceName : t.newDatabase}
                maxLength={48}
                pattern={instance ? '[a-z][a-z0-9\\-]*' : '[a-z][a-z0-9_]*'}
                value={form.data.name}
                onChange={(e) => form.setData('name', e.target.value)}
            />
            {instance && <ServerPicker database value={worker} onChange={setWorker} />}
            {form.errors.operation && <ErrorNote>{form.errors.operation}</ErrorNote>}
            <SheetActions>
                <Button type="submit" disabled={form.processing}>
                    {instance ? t.restoreInstance : t.restoreBackup}
                </Button>
            </SheetActions>
        </form>
    );
}

function Connection({ d }: { d: DBInstance }) {
    const t = useT().databases;
    const [details, setDetails] = useState<Record<string, string> | null>(null);
    const [pending, setPending] = useState(false);
    const [error, setError] = useState('');
    async function reveal() {
        if (details) {
            setDetails(null);
            return;
        }
        setPending(true);
        setError('');
        try {
            const response = await fetch(`/databases/${d.id}/connection`, { headers: { Accept: 'application/json' } });
            if (!response.ok) throw new Error(response.statusText);
            setDetails(await response.json());
        } catch (err) {
            setError(String(err));
        } finally {
            setPending(false);
        }
    }
    return (
        <div className="space-y-5">
            <Panel title={t.reference}>
                <div className="space-y-3 p-4">
                    <p className="text-xs text-muted">{t.referenceHint}</p>
                    <CopyValue value={`\${db.${d.name}.URL}`} />
                    <p className="text-xs text-muted">
                        {['HOST', 'PORT', 'DATABASE', 'USERNAME', 'PASSWORD']
                            .map((key) => `\${db.${d.name}.${key}}`)
                            .join(' · ')}
                    </p>
                </div>
            </Panel>
            <Panel title={t.connection}>
                <div className="space-y-4 p-4">
                    <p className="text-xs text-muted">{t.revealHint}</p>
                    <Button variant="ghost" disabled={pending} onClick={reveal}>
                        {details ? t.hide : t.reveal}
                    </Button>
                    {error && <ErrorNote>{error}</ErrorNote>}
                    {details &&
                        ['URL', 'HOST', 'PORT', 'DATABASE', 'USERNAME', 'PASSWORD'].map((key) => (
                            <div key={key}>
                                <p className="mb-1 text-xs text-muted">{key}</p>
                                <CopyValue value={details[key]} />
                            </div>
                        ))}
                </div>
            </Panel>
            {!!d.public_port && <PublicConnection d={d} />}
        </div>
    );
}

function PublicConnection({ d }: { d: DBInstance }) {
    const t = useT().databases;
    const { data } = useLiveData<{ host: string }>(`/databases/${d.id}/public`, 'database');
    if (!data) return null;
    const host = data.host || 'server';
    const example =
        d.engine === 'postgres'
            ? `psql "host=${host} port=${d.public_port} dbname=${d.database_name} user=${d.username} sslmode=require"`
            : `mariadb --host=${host} --port=${d.public_port} --ssl --user=${d.username} -p ${d.database_name}`;
    return (
        <Panel title={t.publicConnection}>
            <div className="space-y-4 p-4">
                <div>
                    <p className="mb-1 text-xs text-muted">{t.publicExample}</p>
                    <CopyValue value={example} />
                </div>
                <p className="text-xs text-muted">
                    {t.publicCertificateHint}{' '}
                    <a className="text-accent hover:underline" href={`/databases/${d.id}/public/certificate`} download>
                        {t.downloadCertificate} ↓
                    </a>
                </p>
            </div>
        </Panel>
    );
}

DatabaseShow.layout = (page: ReactNode) => <AppLayout>{page}</AppLayout>;

type PublicAccess = {
    port: number;
    allow: string;
    suggested_port: number;
    host: string;
    available: boolean;
    gate: string;
};
const address = (host: string, port: number) => `${host || 'server'}:${port}`;
function DatabasePublicAccess({ d, busy, ready }: { d: DBInstance; busy: boolean; ready: boolean }) {
    const t = useT().databases;
    const endpoint = `/databases/${d.id}/public`;
    const access = useLiveData<PublicAccess>(endpoint, 'database');
    return (
        <Panel title={t.publicAccess}>
            <div className="max-w-xl space-y-4 p-4">
                <QueryState loading={access.isPending} error={access.error} what={t.publicAccess} />
                {access.data && (
                    <PublicForm
                        key={`${access.data.port}:${access.data.allow}`}
                        endpoint={endpoint}
                        busy={busy}
                        ready={ready}
                        access={access.data}
                    />
                )}
            </div>
        </Panel>
    );
}
function PublicForm({
    endpoint,
    busy,
    ready,
    access,
}: {
    endpoint: string;
    busy: boolean;
    ready: boolean;
    access: PublicAccess;
}) {
    const t = useT().databases;
    const [port, setPort] = useState(String(access.port || access.suggested_port || ''));
    const [allow, setAllow] = useState(access.allow.split(',').filter(Boolean).join('\n'));
    const open = access.port > 0;
    const save = useForm({ port: 0, allow: '', operation: '' });
    const [closing, setClosing] = useState(false);
    function update(next: number) {
        setClosing(next === 0);
        save.transform(() => ({ port: next, allow }));
        save.put(endpoint, { preserveScroll: true });
    }
    const changed =
        !open || Number(port) !== access.port || allow.split(/\s+/).filter(Boolean).join(',') !== access.allow;
    const anyone = allow.trim() === '';
    return (
        <div className="space-y-4">
            <div className="flex flex-wrap items-center gap-2 text-sm">
                {open ? (
                    <>
                        <span>{t.publicOn(address(access.host, access.port))}</span>
                        <Badge tone={access.gate === 'running' ? 'muted' : 'danger'}>{access.gate}</Badge>
                    </>
                ) : (
                    <span className="text-muted">{t.publicOff}</span>
                )}
            </div>
            {open && (
                <p className="text-xs text-muted">
                    {t.publicAllowedFrom}: {access.allow ? access.allow.split(',').join(', ') : t.publicAnyone}
                </p>
            )}
            {open && access.gate !== 'running' && <ErrorNote>{t.publicGateDown}</ErrorNote>}
            {!access.available && <p className="text-xs text-muted">{t.publicUnavailable}</p>}
            {access.available && (
                <>
                    <Field
                        name="public-port"
                        type="number"
                        min={1024}
                        max={65535}
                        required
                        label={t.publicPort}
                        value={port}
                        onChange={(e) => setPort(e.target.value)}
                    />
                    <div className="space-y-1.5">
                        <label htmlFor="public-allow" className="text-xs text-muted">
                            {t.publicAllow}
                        </label>
                        <textarea
                            id="public-allow"
                            dir="ltr"
                            rows={3}
                            spellCheck={false}
                            placeholder={t.publicAllowPlaceholder}
                            value={allow}
                            onChange={(e) => setAllow(e.target.value)}
                            className="w-full border border-line bg-bg px-3 py-2 font-mono text-sm outline-none placeholder:text-muted/70 focus:border-accent"
                        />
                    </div>
                    {save.errors.operation && <ErrorNote>{save.errors.operation}</ErrorNote>}
                    {!ready && <p className="text-xs text-muted">{t.requiresRunning}</p>}
                    <div className="flex flex-wrap gap-2">
                        <ConfirmDialog
                            tone="primary"
                            label={open ? t.savePublic : t.openPublic}
                            title={t.openPublicTitle}
                            message={anyone ? t.openPublicAnyoneMessage : t.openPublicMessage}
                            confirm={open ? t.savePublic : t.openPublic}
                            disabled={busy || save.processing || !ready || !changed || !Number(port)}
                            pending={save.processing && !closing}
                            onConfirm={() => update(Number(port))}
                        />
                        {open && (
                            <ConfirmDialog
                                label={t.closePublic}
                                title={t.closePublicTitle}
                                message={t.closePublicMessage}
                                confirm={t.closePublic}
                                disabled={busy || save.processing}
                                pending={save.processing && closing}
                                onConfirm={() => update(0)}
                            />
                        )}
                    </div>
                </>
            )}
        </div>
    );
}

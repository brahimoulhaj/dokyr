import { Head, Link, router } from '@inertiajs/react';
import { type ReactNode, useState } from 'react';

import { Badge, ConfirmButton, cx, Empty, PageHeader, Panel } from '@legacy/components/ui';
import { timeAgo } from '@legacy/lib/format';
import { useT } from '@legacy/lib/i18n';

import AppLayout from '@/layouts/AppLayout';
import { useCan } from '@/lib/can';

const dbTabs = ['access', 'backups', 'logs', 'settings'] as const;
type DBTab = (typeof dbTabs)[number];

type DBInstance = {
    id: string;
    name: string;
    engine: string;
    version: string;
    database_name: string;
    username: string;
    status: string;
    error: string;
    public_port?: number;
};

type DBBackup = {
    id: string;
    status: string;
    size_bytes: number;
    created_at: string;
};

type Props = {
    tab: DBTab;
    database: DBInstance;
    database_names: string[];
    backups: DBBackup[];
};

export default function DatabaseShow({ tab, database, database_names, backups }: Props) {
    const t = useT();
    const can = useCan();
    const [deleting, setDeleting] = useState(false);

    function remove() {
        setDeleting(true);
        router.delete(`/databases/${database.id}`, {
            onFinish: () => setDeleting(false),
        });
    }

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
                subtitle={`${database.engine === 'postgres' ? 'PostgreSQL' : 'MariaDB'} ${database.version}`}
            />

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
                <Panel title="Access">
                    <dl className="grid gap-4 p-5 text-sm sm:grid-cols-2">
                        <div>
                            <dt className="text-xs text-muted">Username</dt>
                            <dd dir="ltr">{database.username}</dd>
                        </div>
                        <div>
                            <dt className="text-xs text-muted">Status</dt>
                            <dd>
                                <Badge tone={database.status === 'running' ? 'accent' : 'muted'}>
                                    {database.status}
                                </Badge>
                            </dd>
                        </div>
                        <div className="sm:col-span-2">
                            <dt className="text-xs text-muted">{t.databases.databasesList}</dt>
                            <dd dir="ltr">
                                {database_names.length > 0 ? database_names.join(', ') : database.database_name}
                            </dd>
                        </div>
                        {database.public_port ? (
                            <div>
                                <dt className="text-xs text-muted">Public port</dt>
                                <dd dir="ltr">{database.public_port}</dd>
                            </div>
                        ) : null}
                    </dl>
                </Panel>
            )}

            {tab === 'backups' && (
                <Panel title="Backups">
                    {backups.length === 0 ? (
                        <Empty title="No backups yet" />
                    ) : (
                        <ul className="divide-y divide-line">
                            {backups.map((b) => (
                                <li key={b.id} className="flex items-center justify-between px-4 py-3 text-sm">
                                    <Badge tone={b.status === 'completed' ? 'accent' : 'muted'}>{b.status}</Badge>
                                    <span className="text-xs text-muted">{timeAgo(b.created_at)}</span>
                                </li>
                            ))}
                        </ul>
                    )}
                </Panel>
            )}

            {tab === 'logs' && (
                <Panel title="Logs">
                    <p className="p-5 text-xs text-muted">
                        Live container logs stream once the database runner runs in-process (Phase 4/5).
                    </p>
                </Panel>
            )}

            {tab === 'settings' && (
                <Panel title={t.common.settings}>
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
            )}
        </div>
    );
}

DatabaseShow.layout = (page: ReactNode) => <AppLayout>{page}</AppLayout>;

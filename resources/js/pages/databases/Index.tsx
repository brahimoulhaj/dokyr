import { useLiveReload } from '@/lib/live';
import { Head, Link } from '@inertiajs/react';
import { type ReactNode, useMemo, useState } from 'react';

import { fold, ListToolbar, Pager, SearchBox, ToolbarSelect, usePages } from '@/components/list-controls';
import { DatabaseStatus, NewDatabaseSheet, type EngineOption } from '@/components/database-controls';
import { DatabaseHost } from '@/components/app-placement';
import { VpcLabel } from '@/components/vpc';
import { Badge, Button, cx, Empty, PageHeader, Panel } from '@/components/ui';
import AppLayout from '@/layouts/AppLayout';
import { timeAgo } from '@/lib/format';
import { useT } from '@/lib/i18n';
import { DeletedBackups, type DeletedBackup } from './DeletedBackups';

type DBItem = {
    vpc: string | null;
    worker_id?: string;
    id: string;
    project_id: string;
    name: string;
    engine: string;
    version: string;
    database_name: string;
    desired_state: string;
    status: string;
    error: string;
    public_port: number;
    runtime?: string;
    cpu_limit: number;
    memory_mb: number;
    database_count: number;
    user_count: number;
    backup_policies: number;
    last_backup_at?: string;
    last_backup_status: string;
    created_at?: string;
};

type Props = {
    databases: DBItem[];
    deleted_backups: DeletedBackup[];
    projects: { id: string; name: string }[];
    engines: EngineOption[];
};

const engineLabel = (e: string) => (e === 'postgres' ? 'PostgreSQL' : 'MariaDB');

const shownStatus = (d: DBItem) => (d.status === 'running' && d.runtime ? d.runtime : d.status);
const needsAttention = (d: DBItem) =>
    ['failed', 'unavailable', 'missing', 'exited'].includes(shownStatus(d)) || d.last_backup_status === 'failed';

function DatabaseRow({ d, projectName }: { d: DBItem; projectName: string }) {
    const t = useT();
    const tl = t.lists;
    const cpu = d.cpu_limit ? String(d.cpu_limit) : tl.unlimited;
    const mem = d.memory_mb ? `${d.memory_mb} MiB` : tl.unlimited;
    const failed = d.last_backup_status === 'failed';
    return (
        <li>
            <Link
                href={`/databases/${d.id}`}
                className="grid gap-x-6 gap-y-2 px-4 py-3 hover:bg-raised md:grid-cols-[minmax(0,1.2fr)_minmax(0,1fr)_minmax(0,1fr)_minmax(0,1fr)] md:items-center"
            >
                <span className="min-w-0">
                    <span className="block truncate text-sm">{d.name}</span>
                    <span className="block truncate text-xs text-muted">{projectName}</span>
                </span>
                <span className="flex min-w-0 flex-wrap items-center gap-2 text-xs">
                    <DatabaseStatus value={shownStatus(d)} />
                    <span className="text-muted">
                        {engineLabel(d.engine)} {d.version} <VpcLabel value={d.vpc} />{' '}
                        <DatabaseHost worker={d.worker_id} />
                    </span>
                    {d.public_port > 0 && <Badge tone="warn">{tl.publicPort(d.public_port)}</Badge>}
                </span>
                <span className="min-w-0 text-xs text-muted">
                    <span className="block text-fg">{tl.dbCounts(d.database_count ?? 1, d.user_count ?? 1)}</span>
                    <span className="block">{tl.limits(cpu, mem)}</span>
                </span>
                <span className="min-w-0 text-xs">
                    <span className="block text-muted">
                        {tl.lastBackup}
                        {(d.backup_policies ?? 0) > 0 && ` · ${tl.scheduled}`}
                    </span>
                    {d.last_backup_at ? (
                        <span className="flex items-center gap-1.5">
                            <span
                                className={cx(
                                    'size-1.5 shrink-0 rounded-full',
                                    failed
                                        ? 'bg-danger'
                                        : d.last_backup_status === 'succeeded'
                                          ? 'bg-accent'
                                          : 'bg-warn',
                                )}
                            />
                            <span className={failed ? 'text-danger' : undefined}>
                                {failed ? tl.backupFailed : timeAgo(d.last_backup_at)}
                            </span>
                            {failed && <span className="text-muted">{timeAgo(d.last_backup_at)}</span>}
                        </span>
                    ) : (
                        <span className="text-muted">{tl.noBackups}</span>
                    )}
                </span>
            </Link>
        </li>
    );
}

export default function DatabasesIndex({ databases, deleted_backups, projects, engines }: Props) {
    const t = useT();
    const tl = t.lists;
    const [creating, setCreating] = useState(false);

    const [q, setQ] = useState('');
    const [engineFilter, setEngineFilter] = useState('all');
    const [projectFilter, setProjectFilter] = useState('all');
    const [statusFilter, setStatusFilter] = useState('all');
    const [sort, setSort] = useState('name');
    useLiveReload('database', 'databases deleted_backups');

    const projectName = (id: string) => projects.find((p) => p.id === id)?.name ?? id;

    const rows = useMemo(() => {
        const needle = fold(q.trim());
        return databases
            .filter(
                (d) =>
                    (!needle ||
                        fold(
                            `${d.name} ${projectName(d.project_id)} ${d.database_name} ${engineLabel(d.engine)}`,
                        ).includes(needle)) &&
                    (engineFilter === 'all' || d.engine === engineFilter) &&
                    (projectFilter === 'all' || d.project_id === projectFilter) &&
                    (statusFilter === 'all' ||
                        (statusFilter === 'attention'
                            ? needsAttention(d)
                            : statusFilter === 'running'
                              ? shownStatus(d) === 'running'
                              : d.desired_state === 'stopped')),
            )
            .sort((a, b) => {
                if (sort === 'project')
                    return (
                        projectName(a.project_id).localeCompare(projectName(b.project_id)) ||
                        a.name.localeCompare(b.name)
                    );
                if (sort === 'created') return (b.created_at ?? '').localeCompare(a.created_at ?? '');
                if (sort === 'backup') return (b.last_backup_at ?? '').localeCompare(a.last_backup_at ?? '');
                return a.name.localeCompare(b.name);
            });
    }, [databases, projects, q, engineFilter, projectFilter, statusFilter, sort]);

    const pages = usePages(rows, [q, engineFilter, projectFilter, statusFilter, sort]);
    const projectIds = [...new Set(databases.map((d) => d.project_id))];

    return (
        <div className="space-y-6">
            <Head title={t.databases.title} />
            <PageHeader
                title={t.databases.title}
                subtitle={t.databases.subtitle}
                actions={<Button onClick={() => setCreating(true)}>{t.databases.add}</Button>}
            />

            <NewDatabaseSheet creating={creating} setCreating={setCreating} projects={projects} engines={engines} />

            {databases.length === 0 ? (
                <Panel>
                    <Empty title={t.databases.empty}>{t.databases.emptyHint}</Empty>
                </Panel>
            ) : (
                <Panel>
                    <ListToolbar>
                        <SearchBox label={tl.searchDatabases} value={q} onChange={setQ} />
                        <ToolbarSelect
                            label={tl.engine}
                            value={engineFilter}
                            onChange={setEngineFilter}
                            options={[
                                { value: 'all', label: tl.allEngines },
                                { value: 'postgres', label: 'PostgreSQL' },
                                { value: 'mariadb', label: 'MariaDB' },
                            ]}
                        />
                        {projectIds.length > 1 && (
                            <ToolbarSelect
                                label={tl.project}
                                value={projectFilter}
                                onChange={setProjectFilter}
                                options={[
                                    { value: 'all', label: tl.allProjects },
                                    ...projectIds.map((id) => ({ value: id, label: projectName(id) })),
                                ]}
                            />
                        )}
                        <ToolbarSelect
                            label={tl.filter}
                            value={statusFilter}
                            onChange={setStatusFilter}
                            options={['all', 'running', 'stopped', 'attention'].map((value) => ({
                                value,
                                label: tl.dbStatus[value],
                            }))}
                        />
                        <ToolbarSelect
                            label={tl.sort}
                            value={sort}
                            onChange={setSort}
                            options={['name', 'project', 'created', 'backup'].map((value) => ({
                                value,
                                label: tl.dbSort[value],
                            }))}
                        />
                    </ListToolbar>
                    {pages.shown.length === 0 ? (
                        <Empty title={tl.noMatch}>
                            <button
                                type="button"
                                className="text-accent hover:underline"
                                onClick={() => {
                                    setQ('');
                                    setEngineFilter('all');
                                    setProjectFilter('all');
                                    setStatusFilter('all');
                                }}
                            >
                                {tl.clear}
                            </button>
                        </Empty>
                    ) : (
                        <ul className="divide-y divide-line">
                            {pages.shown.map((d) => (
                                <DatabaseRow key={d.id} d={d} projectName={projectName(d.project_id)} />
                            ))}
                        </ul>
                    )}
                    <Pager
                        page={pages.page}
                        pages={pages.pages}
                        setPage={pages.setPage}
                        total={pages.total}
                        size={pages.size}
                    />
                </Panel>
            )}
            <DeletedBackups backups={deleted_backups} databases={databases} projects={projects} />
        </div>
    );
}

DatabasesIndex.layout = (page: ReactNode) => <AppLayout>{page}</AppLayout>;

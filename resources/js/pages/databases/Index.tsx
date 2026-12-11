import { Head, Link, useForm } from '@inertiajs/react';
import { type FormEvent, type ReactNode, useState } from 'react';

import { Badge, Button, Empty, ErrorNote, Field, PageHeader, Panel } from '@legacy/components/ui';
import { useT } from '@legacy/lib/i18n';

import AppLayout from '@/layouts/AppLayout';

type DBItem = {
    id: string;
    name: string;
    engine: string;
    version: string;
    database_name: string;
    status: string;
    error: string;
    public_port?: number;
};

type Props = {
    databases: DBItem[];
    projects: { id: string; name: string }[];
};

export default function DatabasesIndex({ databases, projects }: Props) {
    const t = useT();
    const [creating, setCreating] = useState(false);
    const form = useForm({
        name: '',
        engine: 'postgres',
        version: '17',
        project_id: '',
        database_name: 'app',
        username: 'app',
    });

    function submit(e: FormEvent) {
        e.preventDefault();
        form.post('/databases', {
            onSuccess: () => {
                setCreating(false);
                form.reset();
            },
        });
    }

    const error = form.errors.name ?? form.errors.engine;

    return (
        <div className="space-y-6">
            <Head title={t.databases.title} />
            <PageHeader
                title={t.databases.title}
                actions={<Button onClick={() => setCreating(true)}>{t.databases.add}</Button>}
            />

            {creating && (
                <Panel title={t.databases.add}>
                    <form onSubmit={submit} className="max-w-lg space-y-4 p-5">
                        <Field
                            label={t.common.name}
                            name="name"
                            required
                            maxLength={64}
                            value={form.data.name}
                            onChange={(e) => form.setData('name', e.target.value)}
                        />
                        <div className="grid gap-4 sm:grid-cols-2">
                            <label className="block space-y-1 text-xs text-muted">
                                <span>Engine</span>
                                <select
                                    value={form.data.engine}
                                    onChange={(e) => {
                                        const engine = e.target.value;
                                        form.setData({
                                            ...form.data,
                                            engine,
                                            version: engine === 'postgres' ? '17' : '11.4',
                                        });
                                    }}
                                    className="block h-9 w-full border border-line bg-bg px-3 text-sm text-fg"
                                >
                                    <option value="postgres">PostgreSQL</option>
                                    <option value="mariadb">MariaDB</option>
                                </select>
                            </label>
                            <Field
                                label="Version"
                                name="version"
                                dir="ltr"
                                value={form.data.version}
                                onChange={(e) => form.setData('version', e.target.value)}
                            />
                        </div>
                        {projects.length > 0 && (
                            <label className="block space-y-1 text-xs text-muted">
                                <span>{t.projects.title}</span>
                                <select
                                    value={form.data.project_id}
                                    onChange={(e) => form.setData('project_id', e.target.value)}
                                    className="block h-9 w-full border border-line bg-bg px-3 text-sm text-fg"
                                >
                                    <option value="">None</option>
                                    {projects.map((p) => (
                                        <option key={p.id} value={p.id}>
                                            {p.name}
                                        </option>
                                    ))}
                                </select>
                            </label>
                        )}
                        {error && <ErrorNote>{error}</ErrorNote>}
                        <div className="flex gap-2">
                            <Button type="submit" disabled={form.processing}>
                                {form.processing ? t.common.creating : t.databases.add}
                            </Button>
                            <Button type="button" variant="ghost" onClick={() => setCreating(false)}>
                                {t.common.cancel}
                            </Button>
                        </div>
                    </form>
                </Panel>
            )}

            <Panel>
                {databases.length === 0 ? (
                    <Empty title={t.databases.empty}>{t.databases.emptyHint}</Empty>
                ) : (
                    <ul className="divide-y divide-line">
                        {databases.map((d) => (
                            <li key={d.id}>
                                <Link
                                    href={`/databases/${d.id}`}
                                    className="flex flex-wrap items-center justify-between gap-3 px-4 py-3 hover:bg-raised"
                                >
                                    <div className="min-w-0">
                                        <span className="block truncate text-sm">{d.name}</span>
                                        <span className="text-xs text-muted">
                                            {d.engine === 'postgres' ? 'PostgreSQL' : 'MariaDB'} {d.version} ·{' '}
                                            {d.database_name}
                                        </span>
                                        {d.error && <p className="text-xs text-danger">{d.error}</p>}
                                    </div>
                                    <Badge tone={d.error ? 'danger' : d.status === 'running' ? 'accent' : 'muted'}>
                                        {d.status}
                                    </Badge>
                                </Link>
                            </li>
                        ))}
                    </ul>
                )}
            </Panel>
        </div>
    );
}

DatabasesIndex.layout = (page: ReactNode) => <AppLayout>{page}</AppLayout>;

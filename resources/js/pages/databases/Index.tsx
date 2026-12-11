import { Head, Link, useForm } from '@inertiajs/react';
import { type FormEvent, type ReactNode, useState } from 'react';

import { Badge, Button, Empty, ErrorNote, Field, PageHeader, Panel } from '@/components/ui';
import AppLayout from '@/layouts/AppLayout';
import { useT } from '@/lib/i18n';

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

type EngineOption = {
    id: string;
    name: string;
    versions: string[];
};

type Props = {
    databases: DBItem[];
    projects: { id: string; name: string }[];
    engines: EngineOption[];
};

export default function DatabasesIndex({ databases, projects, engines }: Props) {
    const t = useT();
    const [creating, setCreating] = useState(false);
    const defaultEngine = engines[0] ?? {
        id: 'postgres',
        name: 'PostgreSQL',
        versions: ['18', '17', '16'],
    };

    const form = useForm({
        name: '',
        engine: defaultEngine.id,
        version: defaultEngine.versions[0] ?? '18',
        project_id: projects[0]?.id ?? '',
        database_name: 'app',
        username: 'app',
    });

    const selectedEngine = engines.find((e) => e.id === form.data.engine) ?? defaultEngine;

    function submit(e: FormEvent) {
        e.preventDefault();
        form.post('/databases', {
            onSuccess: () => {
                setCreating(false);
                form.reset();
            },
        });
    }

    const error = form.errors.name ?? form.errors.engine ?? form.errors.project_id ?? form.errors.version;

    return (
        <div className="space-y-6">
            <Head title={t.databases.title} />
            <PageHeader
                title={t.databases.title}
                actions={<Button onClick={() => setCreating((v) => !v)}>{t.databases.add}</Button>}
            />

            {creating && (
                <Panel title={t.databases.add}>
                    {projects.length === 0 ? (
                        <div className="space-y-3 p-5 text-sm">
                            <p className="text-muted">Create a project first before hosting a database.</p>
                            <Link href="/projects" className="text-accent hover:underline">
                                Go to {t.projects.title}
                            </Link>
                        </div>
                    ) : (
                        <form onSubmit={submit} className="max-w-lg space-y-4 p-5">
                            <Field
                                label={t.common.name}
                                name="name"
                                required
                                maxLength={64}
                                placeholder="main-db"
                                value={form.data.name}
                                onChange={(e) => form.setData('name', e.target.value)}
                            />
                            <label className="block space-y-1 text-xs text-muted">
                                <span>{t.projects.title}</span>
                                <select
                                    required
                                    value={form.data.project_id}
                                    onChange={(e) => form.setData('project_id', e.target.value)}
                                    className="block h-9 w-full border border-line bg-bg px-3 text-sm text-fg"
                                >
                                    {projects.map((p) => (
                                        <option key={p.id} value={p.id}>
                                            {p.name}
                                        </option>
                                    ))}
                                </select>
                            </label>
                            <div className="grid gap-4 sm:grid-cols-2">
                                <label className="block space-y-1 text-xs text-muted">
                                    <span>Engine</span>
                                    <select
                                        value={form.data.engine}
                                        onChange={(e) => {
                                            const eng = engines.find((item) => item.id === e.target.value);
                                            form.setData({
                                                ...form.data,
                                                engine: e.target.value,
                                                version: eng?.versions[0] ?? '',
                                            });
                                        }}
                                        className="block h-9 w-full border border-line bg-bg px-3 text-sm text-fg"
                                    >
                                        {engines.map((eng) => (
                                            <option key={eng.id} value={eng.id}>
                                                {eng.name}
                                            </option>
                                        ))}
                                    </select>
                                </label>
                                <label className="block space-y-1 text-xs text-muted">
                                    <span>Version</span>
                                    <select
                                        value={form.data.version}
                                        onChange={(e) => form.setData('version', e.target.value)}
                                        className="block h-9 w-full border border-line bg-bg px-3 text-sm text-fg"
                                    >
                                        {selectedEngine.versions.map((v) => (
                                            <option key={v} value={v}>
                                                {v}
                                            </option>
                                        ))}
                                    </select>
                                </label>
                            </div>
                            <div className="grid gap-4 sm:grid-cols-2">
                                <Field
                                    label="Initial database"
                                    name="database_name"
                                    dir="ltr"
                                    value={form.data.database_name}
                                    onChange={(e) => form.setData('database_name', e.target.value)}
                                />
                                <Field
                                    label="Username"
                                    name="username"
                                    dir="ltr"
                                    value={form.data.username}
                                    onChange={(e) => form.setData('username', e.target.value)}
                                />
                            </div>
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
                    )}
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

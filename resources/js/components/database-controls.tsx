import { Link, useForm } from '@inertiajs/react';
import { type FormEvent, type ReactNode, useState } from 'react';
import { ServerPicker } from '@/components/app-placement';
import { VpcChoice, VpcLabel } from '@/components/vpc';
import { Sheet, SheetActions } from '@/components/sheet';
import { Badge, Button, ErrorNote, Field } from '@/components/ui';
import { useT } from '@/lib/i18n';

export type EngineOption = {
    id: string;
    name: string;
    versions: string[];
};

export function DatabaseStatus({ value }: { value: string }) {
    const t = useT().databases;
    const labels: Record<string, string> = {
        provisioning: t.provisioning,
        running: t.running,
        stopped: t.stopped,
        stopping: t.stopping,
        failed: t.failed,
        unavailable: t.unavailable,
        missing: t.missing,
        created: t.created,
        exited: t.exited,
        restarting: t.restarting,
    };
    return (
        <Badge
            tone={
                value === 'running'
                    ? 'accent'
                    : ['failed', 'unavailable', 'missing'].includes(value)
                      ? 'danger'
                      : value === 'provisioning'
                        ? 'warn'
                        : 'muted'
            }
        >
            {labels[value] ?? value}
        </Badge>
    );
}

export function NewDatabaseSheet({
    creating,
    setCreating,
    projects,
    engines,
    fixed = false,
    connect,
}: {
    projects: { id: string; name: string }[];
    engines: EngineOption[];
    creating: boolean;
    setCreating: (value: boolean) => void;
    fixed?: boolean;
    /** For an app that waits for its database: the instance is made to match, and its page opens again. */
    connect?: { app_id: string; vpc: string | null; name: string; database: string; onCreated: () => void };
}) {
    const t = useT();
    const defaultEngine = engines[0] ?? {
        id: 'postgres',
        name: 'PostgreSQL',
        versions: ['18', '17', '16'],
    };

    const form = useForm({
        name: connect?.name ?? 'main',
        engine: defaultEngine.id,
        version: defaultEngine.versions[0] ?? '18',
        project_id: projects[0]?.id ?? '',
        database_name: connect?.database ?? 'app',
        username: 'app',
        cpu_limit: '1',
        memory_mb: '512',
    });

    const [vpc, setVpc] = useState<string | null>(null);
    const [worker, setWorker] = useState('');
    const selectedEngine = engines.find((e) => e.id === form.data.engine) ?? defaultEngine;
    function submit(e: FormEvent) {
        e.preventDefault();
        form.transform((data) => ({
            ...data,
            worker_id: worker,
            vpc: connect ? connect.vpc : (vpc ?? ''),
            app_id: connect?.app_id ?? '',
            cpu_limit: Number(data.cpu_limit) || 0,
            memory_mb: Number(data.memory_mb) || 0,
        }));
        form.post('/databases', {
            preserveState: connect ? true : 'errors',
            onSuccess: () => {
                setCreating(false);
                form.reset();
                connect?.onCreated();
            },
        });
    }

    const error = Object.values(form.errors)[0];
    return (
        <Sheet
            open={creating}
            onOpenChange={setCreating}
            title={connect ? t.connectDb.newTitle(defaultEngine.name) : t.databases.add}
        >
            <form className="space-y-5 p-5" onSubmit={submit}>
                {projects.length === 0 ? (
                    <p className="text-sm text-muted">
                        {t.databases.noProjects}{' '}
                        <Link href="/projects" className="text-accent underline">
                            {t.databases.project}
                        </Link>
                    </p>
                ) : (
                    <>
                        <ServerPicker database value={worker} onChange={setWorker} />
                        {fixed ? (
                            <Field
                                name="database-project"
                                label={t.databases.project}
                                readOnly
                                value={projects[0].name}
                            />
                        ) : (
                            <label className="block space-y-1.5 text-xs text-muted">
                                <span>{t.databases.project}</span>
                                <select
                                    required
                                    className="h-9 w-full border border-line bg-bg px-3 text-sm text-fg"
                                    value={form.data.project_id}
                                    onChange={(e) => form.setData('project_id', e.target.value)}
                                >
                                    {projects.map((p) => (
                                        <option key={p.id} value={p.id}>
                                            {p.name}
                                        </option>
                                    ))}
                                </select>
                            </label>
                        )}
                        {connect ? <VpcLabel value={connect.vpc} /> : <VpcChoice value={vpc} onChange={setVpc} />}
                        <Field
                            name="instance-name"
                            label={t.common.name}
                            hint={t.databases.nameHint}
                            required
                            autoFocus
                            maxLength={48}
                            pattern="[a-z][a-z0-9\-]*"
                            value={form.data.name}
                            onChange={(e) => form.setData('name', e.target.value)}
                        />
                        <div className="grid grid-cols-2 gap-4">
                            <label className="block space-y-1.5 text-xs text-muted">
                                <span>{t.databases.engine}</span>
                                <select
                                    required
                                    className="h-9 w-full border border-line bg-bg px-3 text-sm text-fg"
                                    value={form.data.engine}
                                    onChange={(e) => {
                                        const eng = engines.find((item) => item.id === e.target.value);
                                        form.setData({
                                            ...form.data,
                                            engine: e.target.value,
                                            version: eng?.versions[0] ?? '',
                                        });
                                    }}
                                >
                                    {engines.map((eng) => (
                                        <option key={eng.id} value={eng.id}>
                                            {eng.name}
                                        </option>
                                    ))}
                                </select>
                            </label>
                            <label className="block space-y-1.5 text-xs text-muted">
                                <span>{t.databases.version}</span>
                                <select
                                    required
                                    className="h-9 w-full border border-line bg-bg px-3 text-sm text-fg"
                                    value={form.data.version}
                                    onChange={(e) => form.setData('version', e.target.value)}
                                >
                                    {selectedEngine.versions.map((v) => (
                                        <option key={v} value={v}>
                                            {v}
                                        </option>
                                    ))}
                                </select>
                            </label>
                        </div>
                        <Field
                            name="database-name"
                            label={t.databases.database}
                            hint={t.databases.sqlHint}
                            required
                            maxLength={48}
                            pattern="[a-z][a-z0-9_]*"
                            value={form.data.database_name}
                            onChange={(e) => form.setData('database_name', e.target.value)}
                        />
                        <Field
                            name="database-user"
                            label={t.databases.username}
                            required
                            maxLength={48}
                            pattern="[a-z][a-z0-9_]*"
                            value={form.data.username}
                            onChange={(e) => form.setData('username', e.target.value)}
                        />
                        <div className="grid grid-cols-2 gap-4">
                            <Field
                                name="cpu"
                                label={t.databases.cpu}
                                type="number"
                                min={0}
                                max={1024}
                                step="0.1"
                                required
                                value={form.data.cpu_limit}
                                onChange={(e) => form.setData('cpu_limit', e.target.value)}
                            />
                            <Field
                                name="memory"
                                label={t.databases.memory}
                                type="number"
                                min={0}
                                max={1048576}
                                required
                                value={form.data.memory_mb}
                                onChange={(e) => form.setData('memory_mb', e.target.value)}
                            />
                        </div>
                        <p className="text-xs text-muted">{t.databases.limitHint}</p>
                        <p className="text-xs text-muted">
                            {t.databases.privateHint} {t.databases.passwords}
                        </p>
                    </>
                )}
                {error && <ErrorNote>{error}</ErrorNote>}
                <SheetActions>
                    <Button disabled={form.processing || projects.length === 0 || !engines.length}>
                        {form.processing ? t.common.creating : t.common.create}
                    </Button>
                    <Button type="button" variant="ghost" onClick={() => setCreating(false)}>
                        {t.common.cancel}
                    </Button>
                </SheetActions>
            </form>
        </Sheet>
    );
}

export function DatabaseSelect({
    label,
    value,
    onChange,
    children,
}: {
    label: string;
    value: string;
    onChange: (v: string) => void;
    children: ReactNode;
}) {
    return (
        <label className="block space-y-1.5 text-xs text-muted">
            <span>{label}</span>
            <select
                required
                className="h-9 w-full border border-line bg-bg px-3 text-sm text-fg"
                value={value}
                onChange={(e) => onChange(e.target.value)}
            >
                {children}
            </select>
        </label>
    );
}

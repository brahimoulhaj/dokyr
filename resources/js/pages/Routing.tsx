import { Head, Link, router, useForm } from '@inertiajs/react';
import { type FormEvent, type ReactNode, useState } from 'react';

import { Badge, Button, ConfirmButton, Empty, ErrorNote, Field, PageHeader, Panel } from '@legacy/components/ui';
import { useT } from '@legacy/lib/i18n';

import AppLayout from '@/layouts/AppLayout';
import { useCan } from '@/lib/can';

type RouteItem = {
    id: string;
    hostname: string;
    path: string;
    app_id: string;
    app_name: string;
    project_id: string;
    project_name: string;
    strip_prefix: boolean;
    tls_mode: string;
};

type AppChoice = {
    id: string;
    name: string;
    project_id: string;
    project_name: string;
};

type Props = {
    routes: RouteItem[];
    apps: AppChoice[];
};

export default function Routing({ routes, apps }: Props) {
    const t = useT();
    const can = useCan();
    const [adding, setAdding] = useState(false);
    const [deleting, setDeleting] = useState<string | null>(null);
    const form = useForm({
        hostname: '',
        path: '/',
        app_id: apps[0]?.id ?? '',
        strip_prefix: false,
        tls_mode: 'auto',
    });

    function submit(e: FormEvent) {
        e.preventDefault();
        form.post('/routing', {
            onSuccess: () => {
                setAdding(false);
                form.reset('hostname', 'path');
            },
        });
    }

    function remove(id: string) {
        setDeleting(id);
        router.delete(`/routing/${id}`, {
            onFinish: () => setDeleting(null),
        });
    }

    const error = form.errors.hostname ?? form.errors.app_id;

    return (
        <div className="space-y-6">
            <Head title={t.routing.title} />
            <PageHeader
                title={t.routing.title}
                subtitle={t.routing.intro}
                actions={
                    apps.length > 0 ? <Button onClick={() => setAdding((v) => !v)}>{t.routing.add}</Button> : undefined
                }
            />

            {adding && (
                <Panel title={t.routing.add}>
                    <form onSubmit={submit} className="max-w-lg space-y-4 p-5">
                        <Field
                            label="Hostname"
                            name="hostname"
                            dir="ltr"
                            required
                            placeholder="app.example.com"
                            value={form.data.hostname}
                            onChange={(e) => form.setData('hostname', e.target.value)}
                        />
                        <Field
                            label="Path"
                            name="path"
                            dir="ltr"
                            value={form.data.path}
                            onChange={(e) => form.setData('path', e.target.value)}
                        />
                        <label className="block space-y-1 text-xs text-muted">
                            <span>App</span>
                            <select
                                value={form.data.app_id}
                                onChange={(e) => form.setData('app_id', e.target.value)}
                                className="block h-9 w-full border border-line bg-bg px-3 text-sm text-fg"
                            >
                                {apps.map((a) => (
                                    <option key={a.id} value={a.id}>
                                        {a.project_name} / {a.name}
                                    </option>
                                ))}
                            </select>
                        </label>
                        {error && <ErrorNote>{error}</ErrorNote>}
                        <div className="flex gap-2">
                            <Button type="submit" disabled={form.processing}>
                                {form.processing ? t.common.saving : t.routing.add}
                            </Button>
                            <Button type="button" variant="ghost" onClick={() => setAdding(false)}>
                                {t.common.cancel}
                            </Button>
                        </div>
                    </form>
                </Panel>
            )}

            <Panel>
                {routes.length === 0 ? (
                    <Empty title={t.routing.none}>{t.routing.noneHint}</Empty>
                ) : (
                    <ul className="divide-y divide-line">
                        {routes.map((rt) => (
                            <li
                                key={rt.id}
                                className="flex flex-wrap items-center justify-between gap-4 px-4 py-3 text-sm"
                            >
                                <div className="min-w-0">
                                    <span dir="ltr" className="block truncate text-accent">
                                        {rt.hostname}
                                        {rt.path && rt.path !== '/' ? rt.path : ''}
                                    </span>
                                    <Link
                                        href={`/projects/${rt.project_id}/apps/${rt.app_id}`}
                                        className="text-xs text-muted hover:text-fg"
                                    >
                                        {rt.project_name} / {rt.app_name}
                                    </Link>
                                </div>
                                <div className="flex items-center gap-3">
                                    <Badge tone="muted">{rt.tls_mode || 'auto'}</Badge>
                                    {can.remove && (
                                        <ConfirmButton
                                            label={t.common.remove}
                                            confirm={t.common.yesRemove}
                                            pending={deleting === rt.id}
                                            onConfirm={() => remove(rt.id)}
                                        />
                                    )}
                                </div>
                            </li>
                        ))}
                    </ul>
                )}
            </Panel>
        </div>
    );
}

Routing.layout = (page: ReactNode) => <AppLayout>{page}</AppLayout>;

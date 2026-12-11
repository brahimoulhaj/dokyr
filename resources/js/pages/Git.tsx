import { Head, router, useForm } from '@inertiajs/react';
import { type FormEvent, type ReactNode, useState } from 'react';

import { Badge, Button, ConfirmButton, Empty, ErrorNote, Field, PageHeader, Panel } from '@legacy/components/ui';
import { useT } from '@legacy/lib/i18n';

import AppLayout from '@/layouts/AppLayout';
import { useCan } from '@/lib/can';

type GitConn = {
    id: string;
    type: string;
    name: string;
    base_url: string;
    created_at: string;
};

type Props = {
    connections: GitConn[];
};

export default function Git({ connections }: Props) {
    const t = useT();
    const can = useCan();
    const [adding, setAdding] = useState(false);
    const [deleting, setDeleting] = useState<string | null>(null);
    const form = useForm({ type: 'token', name: '', base_url: '', secret: '' });

    function submit(e: FormEvent) {
        e.preventDefault();
        form.post('/git', {
            onSuccess: () => {
                setAdding(false);
                form.reset();
            },
        });
    }

    function remove(id: string) {
        setDeleting(id);
        router.delete(`/git/${id}`, {
            onFinish: () => setDeleting(null),
        });
    }

    const error = form.errors.name ?? form.errors.type ?? form.errors.secret;

    return (
        <div className="space-y-6">
            <Head title={t.settingsGit.title} />
            <PageHeader
                title={t.settingsGit.title}
                subtitle={t.settingsGit.intro}
                actions={<Button onClick={() => setAdding((v) => !v)}>Add connection</Button>}
            />

            {adding && (
                <Panel title="Add Git connection">
                    <form onSubmit={submit} className="max-w-lg space-y-4 p-5">
                        <Field
                            label={t.common.name}
                            name="name"
                            required
                            maxLength={64}
                            value={form.data.name}
                            onChange={(e) => form.setData('name', e.target.value)}
                        />
                        <label className="block space-y-1 text-xs text-muted">
                            <span>Type</span>
                            <select
                                value={form.data.type}
                                onChange={(e) => form.setData('type', e.target.value)}
                                className="block h-9 w-full border border-line bg-bg px-3 text-sm text-fg"
                            >
                                <option value="token">Personal access token</option>
                                <option value="ssh">SSH deploy key</option>
                            </select>
                        </label>
                        <Field
                            label="Host / Base URL (optional)"
                            name="base_url"
                            dir="ltr"
                            placeholder="https://github.com"
                            value={form.data.base_url}
                            onChange={(e) => form.setData('base_url', e.target.value)}
                        />
                        <Field
                            label="Token / Private key"
                            name="secret"
                            type="password"
                            dir="ltr"
                            required
                            value={form.data.secret}
                            onChange={(e) => form.setData('secret', e.target.value)}
                        />
                        {error && <ErrorNote>{error}</ErrorNote>}
                        <div className="flex gap-2">
                            <Button type="submit" disabled={form.processing}>
                                {form.processing ? t.common.saving : t.common.save}
                            </Button>
                            <Button type="button" variant="ghost" onClick={() => setAdding(false)}>
                                {t.common.cancel}
                            </Button>
                        </div>
                    </form>
                </Panel>
            )}

            <Panel>
                {connections.length === 0 ? (
                    <Empty title="No Git connections yet" />
                ) : (
                    <ul className="divide-y divide-line">
                        {connections.map((c) => (
                            <li
                                key={c.id}
                                className="flex flex-wrap items-center justify-between gap-4 px-4 py-3 text-sm"
                            >
                                <div>
                                    <span className="block">{c.name}</span>
                                    {c.base_url && (
                                        <span dir="ltr" className="text-xs text-muted">
                                            {c.base_url}
                                        </span>
                                    )}
                                </div>
                                <div className="flex items-center gap-3">
                                    <Badge tone="muted">{c.type}</Badge>
                                    {can.remove && (
                                        <ConfirmButton
                                            label={t.common.remove}
                                            confirm={t.common.yesRemove}
                                            pending={deleting === c.id}
                                            onConfirm={() => remove(c.id)}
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

Git.layout = (page: ReactNode) => <AppLayout>{page}</AppLayout>;

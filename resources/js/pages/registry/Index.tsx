import { Head, Link, router, useForm } from '@inertiajs/react';
import { type FormEvent, type ReactNode, useState } from 'react';

import { Badge, Button, ConfirmButton, Empty, ErrorNote, Field, PageHeader, Panel } from '@/components/ui';
import { useT } from '@/lib/i18n';

import AppLayout from '@/layouts/AppLayout';
import { useCan } from '@/lib/can';

type RegistryItem = {
    ID: string;
    Name: string;
    Server: string;
    Username: string;
};

type BuiltinSettings = {
    enabled: boolean;
    hostname?: string;
};

type Props = {
    registries: RegistryItem[];
    builtin: BuiltinSettings;
};

export default function RegistryIndex({ registries, builtin }: Props) {
    const t = useT();
    const can = useCan();
    const [adding, setAdding] = useState(false);
    const [deleting, setDeleting] = useState<string | null>(null);
    const form = useForm({ name: '', server: '', username: '', password: '' });

    function submit(e: FormEvent) {
        e.preventDefault();
        form.post('/registry', {
            onSuccess: () => {
                setAdding(false);
                form.reset();
            },
        });
    }

    function remove(id: string) {
        setDeleting(id);
        router.delete(`/registry/${id}`, {
            onFinish: () => setDeleting(null),
        });
    }

    const error = form.errors.server ?? form.errors.username ?? form.errors.password ?? form.errors.name;

    return (
        <div className="space-y-6">
            <Head title={t.shell.registry} />
            <PageHeader
                title={t.shell.registry}
                actions={<Button onClick={() => setAdding((v) => !v)}>{t.registries.addExternal}</Button>}
            />

            <Panel
                title="Built-in registry"
                actions={
                    <Link href="/registry/builtin" className="text-xs text-accent hover:underline">
                        Manage
                    </Link>
                }
            >
                <div className="flex items-center justify-between p-4 text-sm">
                    <span className="text-muted">
                        {builtin.hostname ? `https://${builtin.hostname}` : 'Local Docker registry'}
                    </span>
                    <Badge tone={builtin.enabled ? 'accent' : 'muted'}>
                        {builtin.enabled ? t.shell.on : t.shell.off}
                    </Badge>
                </div>
            </Panel>

            {adding && (
                <Panel title={t.registries.addExternal}>
                    <form onSubmit={submit} className="max-w-lg space-y-4 p-5">
                        <Field
                            label={t.common.name}
                            name="name"
                            required
                            maxLength={64}
                            value={form.data.name}
                            onChange={(e) => form.setData('name', e.target.value)}
                        />
                        <Field
                            label="Server"
                            name="server"
                            dir="ltr"
                            required
                            placeholder="ghcr.io"
                            value={form.data.server}
                            onChange={(e) => form.setData('server', e.target.value)}
                        />
                        <Field
                            label="Username"
                            name="username"
                            dir="ltr"
                            value={form.data.username}
                            onChange={(e) => form.setData('username', e.target.value)}
                        />
                        <Field
                            label={t.common.password}
                            name="password"
                            type="password"
                            dir="ltr"
                            value={form.data.password}
                            onChange={(e) => form.setData('password', e.target.value)}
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

            <Panel title="External registries">
                {registries.length === 0 ? (
                    <Empty title="No external registries connected" />
                ) : (
                    <ul className="divide-y divide-line">
                        {registries.map((reg) => (
                            <li
                                key={reg.ID}
                                className="flex flex-wrap items-center justify-between gap-4 px-4 py-3 text-sm"
                            >
                                <div>
                                    <span className="block">{reg.Name}</span>
                                    <span dir="ltr" className="text-xs text-muted">
                                        {reg.Server}
                                        {reg.Username ? ` · ${reg.Username}` : ''}
                                    </span>
                                </div>
                                {can.remove && (
                                    <ConfirmButton
                                        label={t.common.remove}
                                        confirm={t.common.yesRemove}
                                        pending={deleting === reg.ID}
                                        onConfirm={() => remove(reg.ID)}
                                    />
                                )}
                            </li>
                        ))}
                    </ul>
                )}
            </Panel>
        </div>
    );
}

RegistryIndex.layout = (page: ReactNode) => <AppLayout>{page}</AppLayout>;

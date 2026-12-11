import { Head, Link, router, useForm, usePage } from '@inertiajs/react';
import { type FormEvent, type ReactNode } from 'react';

import { Badge, Button, ConfirmButton, cx, Empty, ErrorNote, Field, PageHeader, Panel } from '@/components/ui';
import AppLayout from '@/layouts/AppLayout';
import { useCan } from '@/lib/can';
import { useT } from '@/lib/i18n';
import type { SharedProps } from '@/types';

type Props = {
    tab: 'domains' | 'server';
    server: {
        enabled: boolean;
        status: string;
        hostname: string;
        webmail: boolean;
    };
    domains: {
        id: string;
        name: string;
        status: string;
        forward_only: boolean;
    }[];
};

export default function Mail({ tab, server, domains }: Props) {
    const t = useT();
    const can = useCan();
    const { status } = usePage<SharedProps & { status?: string | null }>().props;

    const serverForm = useForm({
        enabled: server.enabled,
        hostname: server.hostname ?? '',
    });

    const domainForm = useForm({
        name: '',
        forward_only: false,
    });

    function saveServer(e: FormEvent) {
        e.preventDefault();
        serverForm.put('/mail/server');
    }

    function addDomain(e: FormEvent) {
        e.preventDefault();
        domainForm.post('/mail/domains', {
            onSuccess: () => domainForm.reset(),
        });
    }

    return (
        <div className="space-y-6">
            <Head title={t.mail.title} />
            <PageHeader title={t.mail.title} />

            {status && status.startsWith('mail-error:') && <ErrorNote>{status.replace('mail-error: ', '')}</ErrorNote>}

            <nav className="flex gap-1 border-b border-line" aria-label={t.mail.title}>
                {(['domains', 'server'] as const).map((name) => (
                    <Link
                        key={name}
                        href={`/mail?tab=${name}`}
                        className={cx(
                            'border-b-2 px-3 py-1.5 text-sm capitalize',
                            name === tab ? 'border-accent text-fg' : 'border-transparent text-muted hover:text-fg',
                        )}
                    >
                        {name}
                    </Link>
                ))}
            </nav>

            {tab === 'domains' && (
                <div className="space-y-4">
                    {can.admin && (
                        <Panel title="Add mail domain">
                            <form onSubmit={addDomain} className="flex max-w-xl flex-wrap items-end gap-3 p-4">
                                <div className="min-w-[14rem] flex-1">
                                    <Field
                                        label="Domain"
                                        name="name"
                                        dir="ltr"
                                        required
                                        placeholder="example.com"
                                        value={domainForm.data.name}
                                        onChange={(e) => domainForm.setData('name', e.target.value)}
                                    />
                                </div>
                                <label className="flex h-9 items-center gap-2 text-xs text-muted">
                                    <input
                                        type="checkbox"
                                        checked={domainForm.data.forward_only}
                                        onChange={(e) => domainForm.setData('forward_only', e.target.checked)}
                                    />
                                    <span>Forward only</span>
                                </label>
                                <Button type="submit" disabled={domainForm.processing}>
                                    Add domain
                                </Button>
                                {domainForm.errors.name && (
                                    <div className="w-full">
                                        <ErrorNote>{domainForm.errors.name}</ErrorNote>
                                    </div>
                                )}
                            </form>
                        </Panel>
                    )}

                    <Panel title="Mail domains">
                        {domains.length === 0 ? (
                            <Empty title="No mail domains yet" />
                        ) : (
                            <ul className="divide-y divide-line">
                                {domains.map((d) => (
                                    <li
                                        key={d.id}
                                        className="flex items-center justify-between gap-3 px-4 py-3 text-sm"
                                    >
                                        <span dir="ltr">{d.name}</span>
                                        <div className="flex items-center gap-3">
                                            <Badge tone={d.status === 'verified' ? 'accent' : 'muted'}>
                                                {d.status || 'pending'}
                                            </Badge>
                                            {can.admin && (
                                                <ConfirmButton
                                                    label={t.common.remove}
                                                    confirm={t.common.yesRemove}
                                                    onConfirm={() => router.delete(`/mail/domains/${d.id}`)}
                                                />
                                            )}
                                        </div>
                                    </li>
                                ))}
                            </ul>
                        )}
                    </Panel>
                </div>
            )}

            {tab === 'server' && (
                <Panel title="Mail server (Stalwart)">
                    <form onSubmit={saveServer} className="max-w-lg space-y-4 p-5">
                        <div className="flex items-center gap-3 text-sm">
                            <span className="text-muted">Status:</span>
                            <Badge tone={server.enabled ? 'accent' : 'muted'}>
                                {server.enabled ? server.status || 'enabled' : 'disabled'}
                            </Badge>
                        </div>
                        <label className="flex items-center gap-2 text-sm">
                            <input
                                type="checkbox"
                                disabled={!can.manageUsers}
                                checked={serverForm.data.enabled}
                                onChange={(e) => serverForm.setData('enabled', e.target.checked)}
                            />
                            <span>Enable built-in Stalwart mail server</span>
                        </label>
                        <Field
                            label="Mail hostname"
                            name="hostname"
                            dir="ltr"
                            placeholder="mail.example.com"
                            disabled={!can.manageUsers}
                            value={serverForm.data.hostname}
                            onChange={(e) => serverForm.setData('hostname', e.target.value)}
                        />
                        {serverForm.errors.hostname && <ErrorNote>{serverForm.errors.hostname}</ErrorNote>}
                        {status === 'mail-updated' && <p className="text-xs text-accent">{t.common.saved}</p>}
                        {can.manageUsers ? (
                            <Button type="submit" disabled={serverForm.processing}>
                                {serverForm.processing ? t.common.saving : t.common.save}
                            </Button>
                        ) : (
                            <p className="text-xs text-muted">
                                Only the server owner can install or disable the mail server.
                            </p>
                        )}
                    </form>
                </Panel>
            )}
        </div>
    );
}

Mail.layout = (page: ReactNode) => <AppLayout>{page}</AppLayout>;

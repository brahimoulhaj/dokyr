import { Head, Link } from '@inertiajs/react';
import type { ReactNode } from 'react';

import { Badge, cx, Empty, PageHeader, Panel } from '@legacy/components/ui';
import { useT } from '@legacy/lib/i18n';

import AppLayout from '@/layouts/AppLayout';
import { useCan } from '@/lib/can';

type MailServer = {
    enabled: boolean;
    hostname?: string;
    state?: string;
};

type MailDomain = {
    id: string;
    name: string;
    verified?: boolean;
    forward_only?: boolean;
};

type Props = {
    tab: 'domains' | 'server';
    server: MailServer;
    domains: MailDomain[];
};

export default function Mail({ tab, server, domains }: Props) {
    const t = useT();
    const can = useCan();

    return (
        <div className="space-y-6">
            <Head title={t.mail.title} />
            <PageHeader title={t.mail.title} />

            <nav className="flex gap-1 border-b border-line">
                {(
                    [
                        ['domains', 'Domains'],
                        ['server', 'Server'],
                    ] as const
                ).map(([id, label]) => (
                    <Link
                        key={id}
                        href={`/mail?tab=${id}`}
                        className={cx(
                            'border-b-2 px-3 py-1.5 text-sm',
                            tab === id ? 'border-accent text-fg' : 'border-transparent text-muted hover:text-fg',
                        )}
                    >
                        {label}
                    </Link>
                ))}
            </nav>

            {tab === 'domains' && (
                <Panel title="Mail domains">
                    {domains.length === 0 ? (
                        <Empty title="No mail domains yet" />
                    ) : (
                        <ul className="divide-y divide-line">
                            {domains.map((d) => (
                                <li key={d.id} className="flex items-center justify-between px-4 py-3 text-sm">
                                    <span dir="ltr">{d.name}</span>
                                    <Badge tone={d.verified ? 'accent' : 'muted'}>
                                        {d.verified ? 'verified' : 'pending'}
                                    </Badge>
                                </li>
                            ))}
                        </ul>
                    )}
                </Panel>
            )}

            {tab === 'server' && (
                <Panel title="Mail server (Stalwart)">
                    <div className="space-y-3 p-5 text-sm">
                        <div className="flex items-center gap-3">
                            <span className="text-muted">Status:</span>
                            <Badge tone={server.enabled ? 'accent' : 'muted'}>
                                {server.enabled ? 'enabled' : 'off'}
                            </Badge>
                        </div>
                        {server.hostname && (
                            <p className="text-xs text-muted" dir="ltr">
                                {server.hostname}
                            </p>
                        )}
                        {!can.admin && <p className="text-xs text-muted">{t.common.adminOnly}</p>}
                    </div>
                </Panel>
            )}
        </div>
    );
}

Mail.layout = (page: ReactNode) => <AppLayout>{page}</AppLayout>;

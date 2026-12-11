import { Head, Link } from '@inertiajs/react';
import type { ReactNode } from 'react';

import { Badge, cx, Empty, PageHeader, Panel } from '@legacy/components/ui';
import { useT } from '@legacy/lib/i18n';

import AppLayout from '@/layouts/AppLayout';

type ObjectStoreSettings = {
    enabled: boolean;
    hostname?: string;
};

type S3Key = {
    id: string;
    name: string;
    access_key_id: string;
    bucket: string;
};

type S3Conn = {
    id: string;
    name: string;
    endpoint: string;
    bucket: string;
};

type Props = {
    tab: 'builtin' | 'keys' | 'connections';
    settings: ObjectStoreSettings;
    keys: S3Key[];
    connections: S3Conn[];
};

export default function Storage({ tab, settings, keys, connections }: Props) {
    const t = useT();

    return (
        <div className="space-y-6">
            <Head title={t.storage.title} />
            <PageHeader title={t.storage.title} />

            <nav className="flex gap-1 border-b border-line">
                {(
                    [
                        ['builtin', 'Built-in S3'],
                        ['keys', `Access keys (${keys.length})`],
                        ['connections', `External S3 (${connections.length})`],
                    ] as const
                ).map(([id, label]) => (
                    <Link
                        key={id}
                        href={`/storage?tab=${id}`}
                        className={cx(
                            'border-b-2 px-3 py-1.5 text-sm',
                            tab === id ? 'border-accent text-fg' : 'border-transparent text-muted hover:text-fg',
                        )}
                    >
                        {label}
                    </Link>
                ))}
            </nav>

            {tab === 'builtin' && (
                <Panel title="Built-in object storage">
                    <div className="space-y-2 p-5 text-sm">
                        <div className="flex items-center gap-3">
                            <span className="text-muted">Status:</span>
                            <Badge tone={settings.enabled ? 'accent' : 'muted'}>
                                {settings.enabled ? t.shell.on : t.shell.off}
                            </Badge>
                        </div>
                        {settings.hostname && (
                            <p dir="ltr" className="text-xs text-muted">
                                https://{settings.hostname}
                            </p>
                        )}
                    </div>
                </Panel>
            )}

            {tab === 'keys' && (
                <Panel title="Access keys">
                    {keys.length === 0 ? (
                        <Empty title="No access keys yet" />
                    ) : (
                        <ul className="divide-y divide-line">
                            {keys.map((k) => (
                                <li key={k.id} className="flex items-center justify-between px-4 py-3 text-sm">
                                    <div>
                                        <span className="block">{k.name}</span>
                                        <span dir="ltr" className="font-mono text-xs text-muted">
                                            {k.access_key_id}
                                        </span>
                                    </div>
                                    <Badge tone="muted">{k.bucket || '*'}</Badge>
                                </li>
                            ))}
                        </ul>
                    )}
                </Panel>
            )}

            {tab === 'connections' && (
                <Panel title={t.settingsStorage.title}>
                    {connections.length === 0 ? (
                        <Empty title="No external S3 connections" />
                    ) : (
                        <ul className="divide-y divide-line">
                            {connections.map((c) => (
                                <li key={c.id} className="flex items-center justify-between px-4 py-3 text-sm">
                                    <div>
                                        <span className="block">{c.name}</span>
                                        <span dir="ltr" className="text-xs text-muted">
                                            {c.endpoint}
                                        </span>
                                    </div>
                                    <Badge tone="muted">{c.bucket}</Badge>
                                </li>
                            ))}
                        </ul>
                    )}
                </Panel>
            )}
        </div>
    );
}

Storage.layout = (page: ReactNode) => <AppLayout>{page}</AppLayout>;

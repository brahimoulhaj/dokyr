import { Head, Link } from '@inertiajs/react';
import type { ReactNode } from 'react';

import { Badge, Empty, PageHeader, Panel } from '@legacy/components/ui';
import { timeAgo } from '@legacy/lib/format';
import { useT } from '@legacy/lib/i18n';

import AppLayout from '@/layouts/AppLayout';

type S3Conn = {
    id: string;
    name: string;
    endpoint: string;
    bucket: string;
};

type OrphanBackup = {
    id: string;
    instance_name: string;
    engine: string;
    created_at: string;
};

type Props = {
    s3_connections: S3Conn[];
    orphan_backups: OrphanBackup[];
};

export default function Backups({ s3_connections, orphan_backups }: Props) {
    const t = useT();

    return (
        <div className="space-y-6">
            <Head title={t.settingsBackup.title} />
            <PageHeader title={t.settingsBackup.title} />

            <Panel
                title="Backup destinations"
                actions={
                    <Link href="/storage?tab=connections" className="text-xs text-accent hover:underline">
                        {t.shell.storage}
                    </Link>
                }
            >
                {s3_connections.length === 0 ? (
                    <Empty title="No S3 backup destinations configured" />
                ) : (
                    <ul className="divide-y divide-line">
                        {s3_connections.map((c) => (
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

            <Panel title="Archived database backups">
                {orphan_backups.length === 0 ? (
                    <Empty title="No archived backups" />
                ) : (
                    <ul className="divide-y divide-line">
                        {orphan_backups.map((b) => (
                            <li key={b.id} className="flex items-center justify-between px-4 py-3 text-sm">
                                <span>
                                    {b.instance_name} <span className="text-xs text-muted">({b.engine})</span>
                                </span>
                                <span className="text-xs text-muted">{timeAgo(b.created_at)}</span>
                            </li>
                        ))}
                    </ul>
                )}
            </Panel>
        </div>
    );
}

Backups.layout = (page: ReactNode) => <AppLayout>{page}</AppLayout>;

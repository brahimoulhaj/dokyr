import { Head, Link } from '@inertiajs/react';
import type { ReactNode } from 'react';

import { Badge, Empty, PageHeader, Panel } from '@legacy/components/ui';
import { useT } from '@legacy/lib/i18n';

import AppLayout from '@/layouts/AppLayout';

type Props = {
    settings: { enabled: boolean; hostname?: string };
    tokens: { ID: string; Name: string; Scope: string }[];
};

export default function RegistryBuiltin({ settings, tokens }: Props) {
    const t = useT();

    return (
        <div className="space-y-6">
            <Head title="Built-in registry" />
            <PageHeader
                crumbs={
                    <nav className="flex items-center gap-1.5 text-xs text-muted">
                        <Link href="/registry" className="hover:text-fg">
                            {t.shell.registry}
                        </Link>
                        <span aria-hidden>/</span>
                        <span className="text-fg">Built-in</span>
                    </nav>
                }
                title="Built-in registry"
            />
            <Panel title="Status">
                <div className="flex items-center justify-between p-5 text-sm">
                    <span dir="ltr" className="text-muted">
                        {settings.hostname || 'Not configured'}
                    </span>
                    <Badge tone={settings.enabled ? 'accent' : 'muted'}>
                        {settings.enabled ? t.shell.on : t.shell.off}
                    </Badge>
                </div>
            </Panel>
            <Panel title="Registry tokens">
                {tokens.length === 0 ? (
                    <Empty title="No registry tokens" />
                ) : (
                    <ul className="divide-y divide-line">
                        {tokens.map((tok) => (
                            <li key={tok.ID} className="flex items-center justify-between px-4 py-3 text-sm">
                                <span>{tok.Name}</span>
                                <Badge tone="muted">{tok.Scope}</Badge>
                            </li>
                        ))}
                    </ul>
                )}
            </Panel>
        </div>
    );
}

RegistryBuiltin.layout = (page: ReactNode) => <AppLayout>{page}</AppLayout>;

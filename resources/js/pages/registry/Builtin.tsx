import { Head, Link, usePage, router } from '@inertiajs/react';
import { useEffect, type ReactNode } from 'react';

import { cx, Panel, PageHeader } from '@/components/ui';

import { useCan } from '@/lib/can';
import { useT } from '@/lib/i18n';
import AppLayout from '@/layouts/AppLayout';
import {
    BuiltinForm,
    PushHelp,
    Repositories,
    StateBadge,
    Tokens,
    TurnOff,
    useRegistry,
} from '@/components/builtin-registry';
export const builtinTabs = ['images', 'settings'] as const;
export type BuiltinTab = (typeof builtinTabs)[number];

/** The built-in registry on its own page: its images (with how to push and pull), and settings (with tokens). */
export default function BuiltinRegistryPage() {
    const t = useT();
    const can = useCan();
    const tb = t.builtinRegistry;
    const { settings: rs } = useRegistry();
    const search = new URL(usePage().url, 'https://localhost').searchParams;
    const tab = search.get('tab') === 'settings' ? 'settings' : 'images';
    const address = rs?.address || rs?.domain || '';
    const crumbs = (
        <Link href="/registry" className="hover:text-fg">
            {t.registries.title}
        </Link>
    );

    const on = rs.enabled && !!rs.domain;
    useEffect(() => {
        if (!on) router.get('/registry', {}, { replace: true });
    }, [on]);
    if (!on) return null;
    return (
        <div className="space-y-6">
            <Head title={tb.title} />
            <PageHeader
                crumbs={crumbs}
                title={
                    <>
                        <span dir="ltr" className="normal-case">
                            {address}
                        </span>
                        <StateBadge state={rs.state} />
                    </>
                }
            />
            <nav className="flex gap-1 overflow-x-auto overflow-y-hidden border-b border-line" aria-label={tb.title}>
                {builtinTabs.map((name) => (
                    <Link
                        key={name}
                        href={`/registry/builtin?tab=${name}`}
                        className={cx(
                            'border-b-2 px-3 py-1.5 text-sm whitespace-nowrap',
                            name === tab ? 'border-accent text-fg' : 'border-transparent text-muted hover:text-fg',
                        )}
                        aria-current={name === tab ? 'page' : undefined}
                    >
                        {tb.tabs[name]}
                    </Link>
                ))}
            </nav>
            {tab === 'images' && (
                <>
                    <PushHelp domain={address} />
                    <Repositories domain={address} />
                </>
            )}
            {tab === 'settings' && (
                <>
                    <Panel title={tb.tabs.settings}>
                        {can.admin ? (
                            <>
                                <BuiltinForm saved={rs} mode="edit" />
                                <TurnOff saved={rs} />
                            </>
                        ) : (
                            <p className="p-4 text-sm text-muted">{t.common.adminOnly}</p>
                        )}
                    </Panel>
                    <Tokens />
                </>
            )}
        </div>
    );
}

BuiltinRegistryPage.layout = (page: ReactNode) => <AppLayout>{page}</AppLayout>;

import { Head, Link, usePage, usePoll } from '@inertiajs/react';
import { useState, type ComponentProps, type ReactNode } from 'react';

import { Button, cx, Empty, ErrorNote, PageHeader, Panel } from '@/components/ui';
import AppLayout from '@/layouts/AppLayout';
import { useT } from '@/lib/i18n';
import type { SharedProps } from '@/types';

import DomainsTab from './mail/DomainsTab';
import InstallLog from './mail/InstallLog';
import InstallSheet from './mail/InstallSheet';
import QueueTab, { type QueuedMessage } from './mail/QueueTab';
import ServerTab from './mail/ServerTab';
import type { MailOperation, MailServer } from './mail/ServerTypes';

type MailTab = 'domains' | 'queue' | 'server';

type Props = {
    tab: MailTab;
    server: MailServer;
    can: { admin: boolean; server_owner: boolean };
    operation?: MailOperation | null;
    queue?: QueuedMessage[];
    queue_error?: string;
} & Partial<ComponentProps<typeof DomainsTab>>;

export default function Mail(props: Props) {
    const { tab, server, can, queue, queue_error } = props;
    const operation = props.operation ?? null;
    const t = useT();
    const tm = t.mail;
    const { status } = usePage<SharedProps & { status?: string | null }>().props;
    const [installing, setInstalling] = useState(false);

    const turningOff = !!operation?.running && operation.action === 'disable';
    const waiting =
        server.enabled && (server.status !== 'ready' || (server.webmail && server.webmail_state !== 'running'));
    const tabs: MailTab[] = can.admin ? ['domains', 'queue', 'server'] : ['domains', 'server'];
    const tabLabel: Record<MailTab, string> = { domains: tm.tabDomains, queue: tm.tabQueue, server: tm.tabServer };
    const ready = server.enabled && server.status === 'ready';

    return (
        <div className="space-y-6">
            <Head title={tm.title} />
            {operation?.running ? (
                <Poll ms={1500} only={['server', 'operation']} />
            ) : waiting ? (
                <Poll ms={3000} only={['server']} />
            ) : null}
            {ready && tab === 'queue' && <Poll ms={10_000} only={['queue', 'queue_error']} />}

            <PageHeader
                title={tm.title}
                subtitle={tm.intro}
                actions={
                    ready &&
                    server.webmail &&
                    server.webmail_url && (
                        <a
                            href={server.webmail_url}
                            target="_blank"
                            rel="noreferrer"
                            className="inline-flex h-9 items-center border border-line px-3 text-sm hover:border-accent"
                        >
                            {tm.openWebmail}
                        </a>
                    )
                }
            />

            {status?.startsWith('mail-error:') && <ErrorNote>{status.replace('mail-error: ', '')}</ErrorNote>}

            {!server.enabled ? (
                <>
                    <Panel>
                        {turningOff ? (
                            <Empty title={tm.turningOff}>
                                <p className="text-sm text-muted">{tm.turningOffHint}</p>
                            </Empty>
                        ) : (
                            <Empty title={tm.notInstalled}>
                                <p className="mx-auto max-w-prose text-sm text-muted">{tm.notInstalledHint}</p>
                                {can.server_owner ? (
                                    <Button type="button" className="mt-4" onClick={() => setInstalling(true)}>
                                        {tm.install}
                                    </Button>
                                ) : (
                                    <p className="mt-3 text-xs text-muted">{tm.onlyAdmins}</p>
                                )}
                            </Empty>
                        )}
                    </Panel>
                    {can.admin && <InstallLog key={operation?.id} operation={operation} open={turningOff} />}
                </>
            ) : server.status !== 'ready' ? (
                <>
                    <Panel>
                        <Empty title={server.status === 'failed' ? tm.failed : tm.installing}>
                            <p className="text-sm text-muted">{server.last_error || tm.installingHint}</p>
                        </Empty>
                    </Panel>
                    {can.admin && <InstallLog key={operation?.id} operation={operation} open />}
                </>
            ) : (
                <>
                    <TabBar
                        label={tm.title}
                        items={tabs.map((name) => ({ name, label: tabLabel[name] }))}
                        current={tab}
                    />
                    {tab === 'server' ? (
                        <ServerTab
                            server={server}
                            operation={operation}
                            admin={can.admin}
                            serverOwner={can.server_owner}
                        />
                    ) : tab === 'queue' ? (
                        <QueueTab queue={queue ?? []} error={queue_error ?? ''} />
                    ) : (
                        <DomainsTab {...(props as ComponentProps<typeof DomainsTab>)} />
                    )}
                </>
            )}

            <InstallSheet open={installing} onOpenChange={setInstalling} server={server} />
        </div>
    );
}

function Poll({ ms, only }: { ms: number; only: string[] }) {
    usePoll(ms, { only, showProgress: false });
    return null;
}

/** Tabs that live in the address (?tab=), underlined like Settings. */
function TabBar(props: { label: string; items: { name: MailTab; label: string }[]; current: MailTab }) {
    return (
        <nav className="flex gap-1 overflow-x-auto overflow-y-hidden border-b border-line" aria-label={props.label}>
            {props.items.map((it) => (
                <Link
                    key={it.name}
                    href={it.name === 'domains' ? '/mail' : `/mail?tab=${it.name}`}
                    className={cx(
                        'border-b-2 px-3 py-1.5 text-sm whitespace-nowrap',
                        it.name === props.current
                            ? 'border-accent text-fg'
                            : 'border-transparent text-muted hover:text-fg',
                    )}
                    aria-current={it.name === props.current ? 'page' : undefined}
                >
                    {it.label}
                </Link>
            ))}
        </nav>
    );
}

Mail.layout = (page: ReactNode) => <AppLayout>{page}</AppLayout>;

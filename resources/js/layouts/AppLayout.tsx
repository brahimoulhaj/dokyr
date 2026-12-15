import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { Toaster } from '@yusufceng1z/ding-react';
import { listen, usePanelStream } from '@/lib/live';
import { Link, usePage, router } from '@inertiajs/react';
import { TerminalWindow } from '@phosphor-icons/react/dist/csr/TerminalWindow';
import { useEffect, useRef, useState, type ReactNode } from 'react';

import { LanguagePicker } from '@/components/langpicker';
import { ThemePicker } from '@/components/themepicker';
import { WhatsNew } from '@/components/whats-new';
import { useT } from '@/lib/i18n';

import { CommandPalette } from '@/components/CommandPalette';
import { DeployToasts } from '@/components/DeployToasts';
import { PasswordConfirmDialog, type PasswordAction } from '@/components/password-confirm-dialog';
import { lazy, Suspense } from 'react';
import { QueueMenu, databaseJob } from '@/components/QueueMenu';
import { Sidebar } from '@/components/Sidebar';
import { UpdateCheck } from '@/components/UpdateCheck';
import { UserMenu } from '@/components/UserMenu';
import { useCan } from '@/lib/can';
import { passkeysSupported, postJSON, unlockHostWithPasskey } from '@/lib/passkeys';
import { requestJson } from '@/lib/json';
import type { QueueData, SharedProps } from '@/types';

// Only the main content scrolls. The navbar and sidebar stay put.
export default function AppLayout({ children }: { children: ReactNode }) {
    const {
        name,
        version,
        auth,
        queue: initial,
        updates,
        url,
    } = {
        ...usePage<SharedProps>().props,
        url: usePage().url,
    };
    usePanelStream(auth.team?.id, url.split('?')[0] === '/');
    const [snapshot, setSnapshot] = useState<{ initial: typeof initial; data: QueueData }>();
    const queue = snapshot && snapshot.initial === initial ? snapshot.data : initial;
    const deployments = queue?.deployments ?? [];
    const [picking, setPicking] = useState(false);
    const [terminal, setTerminal] = useState<'closed' | 'open' | 'hidden'>('closed');
    const [unlocking, setUnlocking] = useState<{ action: PasswordAction; run: () => void } | null>(null);
    const [terminalError, setTerminalError] = useState('');

    const main = useRef<HTMLElement>(null);
    const t = useT();
    const can = useCan();
    const databaseJobs = queue
        ? [...(queue.database_operations ?? []), ...(queue.recent_database_operations ?? [])].map((op) =>
              databaseJob(op, t),
          )
        : undefined;
    const jobs = [...(queue?.jobs ?? []), ...(databaseJobs ?? [])];
    useEffect(() => {
        if (!auth.team) return;
        const ctrl = new AbortController();
        let sequence = 0;
        const completed = new Set(
            initial?.jobs?.filter((j) => j.status === 'failed' || j.status === 'succeeded').map((j) => j.id),
        );
        async function refresh() {
            const current = ++sequence;
            try {
                const data = await requestJson<QueueData>('/queue', undefined, ctrl.signal);
                if (ctrl.signal.aborted || current !== sequence || !data.jobs) return;
                setSnapshot({ initial, data });
                let reload = false;
                for (const j of data.jobs) {
                    if (j.status === 'running' || j.status === 'queued' || completed.has(j.id)) continue;
                    completed.add(j.id);
                    if (j.kind.startsWith('registry.')) window.dispatchEvent(new Event('registry-changed'));
                    if (
                        j.kind !== 'storage.test' &&
                        (j.href.split('?')[0] === location.pathname ||
                            (j.kind.startsWith('registry.') && location.pathname.startsWith('/registry')))
                    )
                        reload = true;
                }
                if (reload) router.reload({ showProgress: false });
            } catch {
                // A reconnect will resynchronize the snapshot.
            }
        }
        const stop = listen('queue connected', refresh);
        return () => {
            stop();
            ctrl.abort();
        };
    }, [auth.team?.id, initial]);

    async function guard(run: () => void) {
        if (!can.admin) return;
        setTerminalError('');
        try {
            const info = await requestJson<{
                enabled: boolean;
                available: boolean;
                user: string;
                passkey: boolean;
                unlocked: boolean;
            }>('/host-terminal');
            if (!info.enabled || !info.available) {
                setTerminalError(t.terminal.hostFailed);
                return;
            }
            if (!info.unlocked) {
                setUnlocking({
                    run,
                    action: {
                        title: t.shell.hostTerminal,
                        confirm: t.shell.openTerminal,
                        detail: t.shell.hostTerminalAs(info.user || 'root'),
                        onConfirm: (password) => postJSON('/host-terminal/unlock', { password }),
                        onPasskey: info.passkey && passkeysSupported() ? unlockHostWithPasskey : undefined,
                    },
                });
                return;
            }
            run();
        } catch {
            setTerminalError(t.terminal.hostFailed);
        }
    }
    function openTerminal() {
        if (terminal === 'closed') void guard(() => setTerminal('open'));
        else setTerminal('open');
    }
    useEffect(() => {
        if (!can.admin) {
            setTerminal('closed');
            setUnlocking(null);
        }
    }, [can.admin]);

    // A new page starts at the top of <main>, which is what scrolls.
    useEffect(() => {
        main.current?.scrollTo(0, 0);
    }, [url]);

    return (
        <PanelQueries key={[auth.user?.id, auth.team?.id, auth.user?.role, auth.user?.platform_admin].join(':')}>
            <div className="flex h-full flex-col">
                <header className="flex h-12 shrink-0 items-center justify-between border-b border-line bg-surface">
                    <div className="flex h-full items-center gap-3 px-4 md:w-56 md:justify-between md:border-e md:border-line">
                        <Link href="/" className="font-pixel text-lg text-accent">
                            {name}
                        </Link>
                        <UpdateCheck version={version} updates={updates} />
                    </div>
                    <div className="flex min-w-0 flex-1 items-center justify-between gap-2 px-2 sm:px-4">
                        <CommandPalette onOpenTerminal={can.admin ? openTerminal : undefined} />
                        <div className="flex shrink-0 items-center gap-1 sm:gap-2">
                            <button
                                type="button"
                                onClick={() => setPicking(true)}
                                aria-label={t.shell.chooseTheme}
                                title={t.shell.theme}
                                className="flex size-8 items-center justify-center border border-transparent text-muted hover:border-line hover:text-fg"
                            >
                                <PaletteIcon />
                            </button>
                            <WhatsNew version={version} />
                            {can.admin && (
                                <button
                                    type="button"
                                    onClick={openTerminal}
                                    aria-label={t.shell.hostTerminal}
                                    title={t.shell.hostTerminal}
                                    className="flex size-8 items-center justify-center border border-transparent text-muted hover:border-line hover:text-fg"
                                >
                                    <TerminalWindow size={16} aria-hidden />
                                </button>
                            )}
                            <QueueMenu jobs={jobs} deployments={deployments} />
                            <LanguagePicker />
                            {auth.user && auth.team && (
                                <UserMenu
                                    user={auth.user}
                                    team={auth.team}
                                    orgs={auth.orgs}
                                    onPickTheme={() => setPicking(true)}
                                />
                            )}
                        </div>
                    </div>
                </header>

                <div className="flex min-h-0 flex-1 flex-col md:flex-row">
                    <aside className="shrink-0 border-b border-line bg-surface md:w-56 md:overflow-y-auto md:border-e md:border-b-0">
                        <Sidebar />
                    </aside>
                    <main ref={main} className="min-h-0 min-w-0 flex-1 overflow-y-auto p-4 md:p-6">
                        {children}
                    </main>
                </div>
                {terminalError && (
                    <div
                        role="alert"
                        className="flex justify-between border-t border-line bg-surface p-3 text-sm text-danger"
                    >
                        {terminalError}
                        <button onClick={() => setTerminalError('')}>{t.common.close}</button>
                    </div>
                )}
                {terminal !== 'closed' && (
                    <Suspense fallback={null}>
                        <HostTerminalDock
                            guard={guard}
                            hidden={terminal === 'hidden'}
                            onHide={() => setTerminal('hidden')}
                            onClose={() => setTerminal('closed')}
                        />
                    </Suspense>
                )}
                {unlocking && (
                    <PasswordConfirmDialog
                        action={unlocking.action}
                        onClose={() => setUnlocking(null)}
                        onComplete={() => {
                            unlocking.run();
                            setUnlocking(null);
                        }}
                    />
                )}
                <Toaster position="bottom-center" />
                <DeployToasts
                    key={auth.team?.id}
                    deployments={queue?.deployments}
                    databaseJobs={queue ? jobs.filter((j) => j.kind.startsWith('database.')) : undefined}
                    canCancel={!!auth.team && !auth.team.suspended}
                />
                {picking && <ThemePicker brand={name} onClose={() => setPicking(false)} />}
            </div>
        </PanelQueries>
    );
}

function PanelQueries({ children }: { children: ReactNode }) {
    const [client] = useState(() => new QueryClient());
    return <QueryClientProvider client={client}>{children}</QueryClientProvider>;
}

function PaletteIcon() {
    return (
        <svg viewBox="0 0 16 16" className="size-4" fill="currentColor" aria-hidden>
            <path d="M8 1.5a6.5 6.5 0 0 0 0 13c.9 0 1.4-.6 1.4-1.3 0-.4-.2-.7-.4-1-.2-.2-.3-.5-.3-.8 0-.7.6-1.2 1.3-1.2h1.5a3 3 0 0 0 3-3C14.5 4 11.6 1.5 8 1.5Zm-3.5 7a1 1 0 1 1 0-2 1 1 0 0 1 0 2Zm1.5-3a1 1 0 1 1 0-2 1 1 0 0 1 0 2Zm4 0a1 1 0 1 1 0-2 1 1 0 0 1 0 2Zm2 3a1 1 0 1 1 0-2 1 1 0 0 1 0 2Z" />
        </svg>
    );
}

const HostTerminalDock = lazy(() => import('@/components/HostTerminalDock'));

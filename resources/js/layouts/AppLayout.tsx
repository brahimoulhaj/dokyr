import { Link, usePage } from '@inertiajs/react';
import { TerminalWindow } from '@phosphor-icons/react/dist/csr/TerminalWindow';
import { useCallback, useEffect, useRef, useState, type ReactNode } from 'react';

import { LanguagePicker } from '@legacy/components/langpicker';
import { ThemePicker } from '@legacy/components/themepicker';
import { WhatsNew } from '@legacy/components/whats-new';
import { useT } from '@legacy/lib/i18n';

import { CommandPalette } from '@/components/CommandPalette';
import { DeployToasts } from '@/components/DeployToasts';
import { HostTerminalDock, type HostTerminalInfo, HostUnlockDialog } from '@/components/HostTerminalDock';
import { QueueMenu, type QueueDeployment } from '@/components/QueueMenu';
import { Sidebar } from '@/components/Sidebar';
import { UpdateCheck } from '@/components/UpdateCheck';
import { UserMenu } from '@/components/UserMenu';
import { useCan } from '@/lib/can';
import { passkeysSupported } from '@/lib/passkeys';
import { useTeamLiveUpdates } from '@/lib/reverb';
import type { SharedProps } from '@/types';

// The shell of web/src/components/shell.tsx. The page itself never scrolls: the navbar and
// the sidebar stay put and only <main> scrolls. Still to port: the command palette, the
// update check, the host terminal, the queue menu and the deploy toasts.
export default function AppLayout({ children }: { children: ReactNode }) {
    const { name, version, auth, updates, url } = {
        ...usePage<SharedProps>().props,
        url: usePage().url,
    };
    const [picking, setPicking] = useState(false);
    const [deployments, setDeployments] = useState<QueueDeployment[]>([]);
    const [terminal, setTerminal] = useState<'closed' | 'open' | 'hidden'>('closed');
    const [terminalInfo, setTerminalInfo] = useState<HostTerminalInfo | null>(null);
    const [unlocking, setUnlocking] = useState<{ user: string; passkey: boolean } | null>(null);
    const main = useRef<HTMLElement>(null);
    const t = useT();
    const can = useCan();

    const openTerminal = useCallback(async () => {
        if (!can.admin) return;
        if (terminal !== 'closed') {
            setTerminal('open');
            return;
        }
        try {
            const res = await fetch('/host-terminal', {
                credentials: 'same-origin',
                headers: { Accept: 'application/json' },
            });
            if (!res.ok) return;
            const info = (await res.json()) as HostTerminalInfo;
            setTerminalInfo(info);
            if (!info.enabled) return;
            if (!info.unlocked) {
                setUnlocking({
                    user: info.user || 'root',
                    passkey: info.passkey && passkeysSupported(),
                });
                return;
            }
            setTerminal('open');
        } catch {
            // Ignore network errors.
        }
    }, [can.admin, terminal]);

    useEffect(() => {
        if (!can.admin) {
            setTerminal('closed');
            setUnlocking(null);
        }
    }, [can.admin]);

    const loadQueue = useCallback(() => {
        if (!auth.user) return;
        fetch('/queue', {
            credentials: 'same-origin',
            headers: { Accept: 'application/json' },
        })
            .then(async (res) => {
                if (!res.ok) return null;
                return (await res.json()) as { deployments?: QueueDeployment[] };
            })
            .then((data) => {
                if (data?.deployments) setDeployments(data.deployments);
            })
            .catch(() => undefined);
    }, [auth.user]);

    useEffect(() => {
        if (!auth.user) return;
        loadQueue();
        const id = window.setInterval(loadQueue, 5000);
        return () => window.clearInterval(id);
    }, [auth.user?.id, auth.team?.id, loadQueue]);

    useTeamLiveUpdates(auth.team?.id, loadQueue);

    // A new page starts at the top of <main>, which is what scrolls.
    useEffect(() => {
        main.current?.scrollTo(0, 0);
    }, [url]);

    return (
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
                        <button
                            type="button"
                            onClick={() => setPicking(true)}
                            aria-label={t.shell.chooseTheme}
                            title={t.shell.theme}
                            className="flex size-8 items-center justify-center border border-transparent text-muted hover:border-line hover:text-fg"
                        >
                            <PaletteIcon />
                        </button>
                        <QueueMenu deployments={deployments} />
                        <WhatsNew version={version} />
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
            {terminal !== 'closed' && (
                <HostTerminalDock
                    user={terminalInfo?.user || 'root'}
                    available={!!terminalInfo?.available}
                    hidden={terminal === 'hidden'}
                    onHide={() => setTerminal('hidden')}
                    onClose={() => setTerminal('closed')}
                />
            )}
            {unlocking && (
                <HostUnlockDialog
                    user={unlocking.user}
                    passkey={unlocking.passkey}
                    onUnlocked={() => {
                        setUnlocking(null);
                        setTerminal('open');
                    }}
                    onClose={() => setUnlocking(null)}
                />
            )}
            <DeployToasts deployments={deployments} />
            {picking && <ThemePicker brand={name} onClose={() => setPicking(false)} />}
        </div>
    );
}

function PaletteIcon() {
    return (
        <svg viewBox="0 0 16 16" className="size-4" fill="currentColor" aria-hidden>
            <path d="M8 1.5a6.5 6.5 0 0 0 0 13c.9 0 1.4-.6 1.4-1.3 0-.4-.2-.7-.4-1-.2-.2-.3-.5-.3-.8 0-.7.6-1.2 1.3-1.2h1.5a3 3 0 0 0 3-3C14.5 4 11.6 1.5 8 1.5Zm-3.5 7a1 1 0 1 1 0-2 1 1 0 0 1 0 2Zm1.5-3a1 1 0 1 1 0-2 1 1 0 0 1 0 2Zm4 0a1 1 0 1 1 0-2 1 1 0 0 1 0 2Zm2 3a1 1 0 1 1 0-2 1 1 0 0 1 0 2Z" />
        </svg>
    );
}

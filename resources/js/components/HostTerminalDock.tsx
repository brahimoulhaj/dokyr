import { Fingerprint } from '@phosphor-icons/react';
import { type FormEvent, useState } from 'react';

import { Button, ErrorNote, Field } from '@legacy/components/ui';
import { useT } from '@legacy/lib/i18n';

import { postJSON, unlockHostWithPasskey } from '@/lib/passkeys';

export type HostTerminalInfo = {
    enabled: boolean;
    user: string;
    idle_minutes: number;
    available: boolean;
    unlocked: boolean;
    passkey: boolean;
};

export function HostUnlockDialog({
    user,
    passkey,
    onUnlocked,
    onClose,
}: {
    user: string;
    passkey: boolean;
    onUnlocked: () => void;
    onClose: () => void;
}) {
    const t = useT();
    const [password, setPassword] = useState('');
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState<string | null>(null);

    async function submit(e: FormEvent) {
        e.preventDefault();
        setError(null);
        setBusy(true);
        try {
            await postJSON('/host-terminal/unlock', { password });
            onUnlocked();
        } catch (err) {
            setError(err instanceof Error ? err.message : String(err));
        } finally {
            setBusy(false);
        }
    }

    async function unlockWithPasskey() {
        setError(null);
        setBusy(true);
        try {
            await unlockHostWithPasskey();
            onUnlocked();
        } catch (err) {
            if (err instanceof DOMException && err.name === 'NotAllowedError') {
                setError(t.security.cancelled);
            } else {
                setError(err instanceof Error ? err.message : String(err));
            }
        } finally {
            setBusy(false);
        }
    }

    return (
        <>
            <div className="fixed inset-0 z-40 bg-bg/70 backdrop-blur-[2px]" onClick={onClose} />
            <div
                role="dialog"
                aria-modal="true"
                aria-label={t.shell.hostTerminal}
                className="fixed start-1/2 top-1/2 z-50 w-[calc(100%-2rem)] max-w-sm -translate-x-1/2 -translate-y-1/2 border border-line-strong bg-surface p-5 text-fg shadow-lg rtl:translate-x-1/2"
            >
                <h2 className="font-pixel text-sm uppercase">{t.shell.hostTerminal}</h2>
                <p className="mt-1 text-xs text-muted">{user || 'root'}</p>
                <form onSubmit={submit} className="mt-4 space-y-4">
                    <Field
                        label={t.common.password}
                        name="password"
                        type="password"
                        dir="ltr"
                        autoComplete="current-password"
                        required
                        autoFocus
                        value={password}
                        onChange={(e) => setPassword(e.target.value)}
                    />
                    {error && <ErrorNote>{error}</ErrorNote>}
                    <div className="flex gap-2">
                        <Button type="submit" className="flex-1" disabled={busy}>
                            {busy ? t.common.working : t.auth.signIn}
                        </Button>
                        <Button type="button" variant="ghost" disabled={busy} onClick={onClose}>
                            {t.common.cancel}
                        </Button>
                    </div>
                </form>
                {passkey && (
                    <div className="mt-4 border-t border-line pt-4">
                        <Button
                            type="button"
                            variant="ghost"
                            className="w-full justify-center gap-2"
                            disabled={busy}
                            onClick={unlockWithPasskey}
                        >
                            <Fingerprint size={16} />
                            {t.security.confirmWithPasskey}
                        </Button>
                    </div>
                )}
            </div>
        </>
    );
}

export function HostTerminalDock({
    user,
    available,
    hidden,
    onHide,
    onClose,
}: {
    user: string;
    available: boolean;
    hidden: boolean;
    onHide: () => void;
    onClose: () => void;
}) {
    const t = useT();
    if (hidden) return null;

    return (
        <section
            aria-label={t.shell.hostTerminal}
            className="flex h-64 shrink-0 flex-col border-t border-line-strong bg-bg text-fg"
        >
            <div className="flex h-9 shrink-0 items-center justify-between border-b border-line bg-surface px-3 text-xs">
                <span className="font-pixel text-accent uppercase">
                    {t.shell.hostTerminal} · {user || 'root'}
                </span>
                <div className="flex items-center gap-2">
                    <button type="button" onClick={onHide} className="px-1.5 py-0.5 text-muted hover:text-fg">
                        —
                    </button>
                    <button
                        type="button"
                        onClick={onClose}
                        aria-label={t.common.close}
                        className="px-1.5 py-0.5 text-muted hover:text-fg"
                    >
                        ×
                    </button>
                </div>
            </div>
            <div className="flex flex-1 items-center justify-center p-4 text-xs text-muted">
                {available
                    ? t.shell.hostTerminal
                    : 'Host terminal PTY connects once the panel runs as a single process.'}
            </div>
        </section>
    );
}

import { Link, router } from '@inertiajs/react';
import { useState } from 'react';

import { Badge, cx } from '@/components/ui';
import { useT } from '@/lib/i18n';

import { postJSON } from '@/lib/passkeys';
import type { UpdatesInfo } from '@/types';

export function UpdateCheck({ version, updates: initial }: { version: string; updates?: UpdatesInfo | null }) {
    const t = useT();
    const m = t.settingsUpdates;
    const [updates, setUpdates] = useState<UpdatesInfo | null>(initial ?? null);
    const [checking, setChecking] = useState(false);
    const [notice, setNotice] = useState<string | null>(null);

    const current = updates ?? initial ?? null;
    const busy = checking || (!!current && current.status !== 'idle');

    async function check() {
        setChecking(true);
        setNotice(null);
        try {
            const next = await postJSON<UpdatesInfo>('/updates/check', {});
            setUpdates(next);
            if (!next.supported) {
                setNotice(next.reason || m.unavailableLabel);
            } else if (next.error) {
                setNotice(next.error);
            } else if (next.available && next.latest) {
                setNotice(m.availableToast(next.latest));
            } else {
                setNotice(m.upToDateToast(next.version));
            }
            router.reload({ only: ['updates'] });
        } catch (err) {
            setNotice(err instanceof Error ? err.message : m.checkFailedToast);
        } finally {
            setChecking(false);
        }
    }

    return (
        <div className="flex items-center gap-1" title={notice ?? undefined}>
            {current?.available ? (
                <Link href="/settings" title={t.shell.updateAvailable(current.latest ?? '')}>
                    <Badge tone="warn">{t.shell.update}</Badge>
                </Link>
            ) : (
                <span className="text-[10px] text-muted">{version}</span>
            )}
            {current && (
                <button
                    type="button"
                    onClick={check}
                    disabled={busy}
                    aria-label={t.shell.checkUpdates}
                    title={notice ?? t.shell.checkUpdates}
                    className="flex size-6 items-center justify-center text-muted hover:text-fg disabled:cursor-wait"
                >
                    <svg
                        viewBox="0 0 16 16"
                        className={cx('size-3.5', busy && 'animate-spin')}
                        fill="none"
                        stroke="currentColor"
                        strokeWidth="1.5"
                        strokeLinecap="round"
                        strokeLinejoin="round"
                        aria-hidden
                    >
                        <path d="M13.5 8a5.5 5.5 0 1 1-1.6-3.9" />
                        <path d="M13.5 2.5v3h-3" />
                    </svg>
                </button>
            )}
        </div>
    );
}

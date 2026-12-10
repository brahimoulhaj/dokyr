import { Link, router } from '@inertiajs/react';
import { useEffect, useRef, useState } from 'react';

import { cx } from '@legacy/components/ui';
import { useT } from '@legacy/lib/i18n';
import { useTheme } from '@legacy/lib/theme';

import type { Org, User } from '@/types';

/** The account menu of web/src/components/shell.tsx: who is signed in, their teams,
 * the theme, settings, and signing out. */
export function UserMenu({
    user,
    team,
    orgs,
    onPickTheme,
}: {
    user: User;
    team: { id: string; name: string };
    orgs: Org[];
    onPickTheme: () => void;
}) {
    const [open, setOpen] = useState(false);
    const [signingOut, setSigningOut] = useState(false);
    const theme = useTheme();
    const t = useT();
    const root = useRef<HTMLDivElement>(null);

    // Close on a click outside or on Escape.
    useEffect(() => {
        if (!open) return;
        const onDown = (e: PointerEvent) => {
            if (!root.current?.contains(e.target as Node)) setOpen(false);
        };
        const onKey = (e: KeyboardEvent) => {
            if (e.key === 'Escape') setOpen(false);
        };
        document.addEventListener('pointerdown', onDown);
        document.addEventListener('keydown', onKey);
        return () => {
            document.removeEventListener('pointerdown', onDown);
            document.removeEventListener('keydown', onKey);
        };
    }, [open]);

    const initial = user.email.charAt(0).toUpperCase() || '?';
    const item =
        'flex w-full items-center justify-between px-3 py-1.5 text-start text-sm text-muted hover:bg-raised hover:text-fg';

    return (
        <div ref={root} className="relative">
            <button
                type="button"
                onClick={() => setOpen((o) => !o)}
                aria-haspopup="menu"
                aria-expanded={open}
                aria-label={t.shell.accountMenu}
                title={user.email}
                className={cx(
                    'flex size-8 items-center justify-center border bg-raised font-pixel text-sm text-accent',
                    open ? 'border-accent' : 'border-line hover:border-line-strong',
                )}
            >
                {initial}
            </button>
            {open && (
                <div
                    role="menu"
                    className="absolute end-0 top-full z-20 mt-2 w-64 border border-line bg-surface shadow-lg"
                >
                    <div className="border-b border-line px-4 py-3">
                        <p dir="ltr" className="truncate text-start text-sm" title={user.email}>
                            {user.email}
                        </p>
                        <p className="text-xs text-muted">
                            {t.users.roles[user.role] ?? user.role}
                            {orgs.length > 1 && <> · {team.name}</>}
                        </p>
                    </div>
                    {orgs.length > 1 && (
                        <div className="border-b border-line p-1">
                            <p className="px-3 pt-1 pb-0.5 text-xs text-muted">{t.shell.organisations}</p>
                            {orgs.map((o) => (
                                <button
                                    key={o.id}
                                    type="button"
                                    role="menuitemradio"
                                    aria-checked={o.id === team.id}
                                    disabled={o.id === team.id}
                                    onClick={() => {
                                        setOpen(false);
                                        router.put('/org', { org_id: o.id });
                                    }}
                                    className={cx(item, 'gap-3 disabled:text-fg disabled:hover:bg-transparent')}
                                >
                                    <span className="truncate">{o.name}</span>
                                    <span className="shrink-0 text-xs">
                                        {o.id === team.id ? '●' : o.status === 'suspended' ? t.shell.suspended : ''}
                                    </span>
                                </button>
                            ))}
                        </div>
                    )}
                    <div className="p-1">
                        <button
                            type="button"
                            role="menuitem"
                            onClick={() => {
                                setOpen(false);
                                onPickTheme();
                            }}
                            className={item}
                        >
                            {t.shell.theme}
                            <span className="text-xs">{theme.name}</span>
                        </button>
                        <Link href="/settings" role="menuitem" onClick={() => setOpen(false)} className={item}>
                            {t.common.settings}
                        </Link>
                        <button
                            type="button"
                            role="menuitem"
                            disabled={signingOut}
                            onClick={() =>
                                router.post(
                                    '/logout',
                                    {},
                                    { onStart: () => setSigningOut(true), onFinish: () => setSigningOut(false) },
                                )
                            }
                            className={cx(item, 'hover:text-danger disabled:opacity-50')}
                        >
                            {signingOut ? t.shell.signingOut : t.shell.signOut}
                        </button>
                    </div>
                </div>
            )}
        </div>
    );
}

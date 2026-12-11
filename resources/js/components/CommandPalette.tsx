import { router, usePage } from '@inertiajs/react';
import type { Icon } from '@phosphor-icons/react';
import { ArrowRight } from '@phosphor-icons/react/dist/csr/ArrowRight';
import { Check } from '@phosphor-icons/react/dist/csr/Check';
import { ClockCounterClockwise } from '@phosphor-icons/react/dist/csr/ClockCounterClockwise';
import { Cube } from '@phosphor-icons/react/dist/csr/Cube';
import { Database } from '@phosphor-icons/react/dist/csr/Database';
import { FolderSimple } from '@phosphor-icons/react/dist/csr/FolderSimple';
import { GearSix } from '@phosphor-icons/react/dist/csr/GearSix';
import { Gift } from '@phosphor-icons/react/dist/csr/Gift';
import { GitBranch } from '@phosphor-icons/react/dist/csr/GitBranch';
import { Globe } from '@phosphor-icons/react/dist/csr/Globe';
import { HardDrives } from '@phosphor-icons/react/dist/csr/HardDrives';
import { MagnifyingGlass } from '@phosphor-icons/react/dist/csr/MagnifyingGlass';
import { Package } from '@phosphor-icons/react/dist/csr/Package';
import { Palette } from '@phosphor-icons/react/dist/csr/Palette';
import { SignOut } from '@phosphor-icons/react/dist/csr/SignOut';
import { SquaresFour } from '@phosphor-icons/react/dist/csr/SquaresFour';
import { TerminalWindow } from '@phosphor-icons/react/dist/csr/TerminalWindow';
import { Timer } from '@phosphor-icons/react/dist/csr/Timer';
import { Translate } from '@phosphor-icons/react/dist/csr/Translate';
import { useEffect, useId, useRef, useState } from 'react';

import { fold, useDebounced } from '@legacy/components/list-controls';
import { cx } from '@legacy/components/ui';
import { openWhatsNew } from '@legacy/components/whats-new';
import { languages, setLang, useLang, useT } from '@legacy/lib/i18n';
import { setTheme, themes, useTheme } from '@legacy/lib/theme';

import { useCan } from '@/lib/can';

type ResourceKind = 'project' | 'app' | 'database' | 'domain' | 'registry' | 'git' | 'storage';
type Resource = {
    kind: ResourceKind;
    id: string;
    name: string;
    detail: string;
    project_id: string;
    project_name: string;
};
type Entry = {
    id: string;
    label: string;
    detail?: string;
    icon: Icon;
    group: string;
    keywords?: string;
    current?: boolean;
    disabled?: boolean;
    run: () => void;
};

const icons: Record<ResourceKind, Icon> = {
    project: FolderSimple,
    app: Cube,
    database: Database,
    domain: Globe,
    registry: Package,
    git: GitBranch,
    storage: HardDrives,
};

/** onOpenTerminal is set only for users allowed to open the host terminal. */
export function CommandPalette({ onOpenTerminal }: { onOpenTerminal?: () => void }) {
    const t = useT();
    const c = t.command;
    const theme = useTheme();
    const lang = useLang();
    const { url } = usePage();
    const can = useCan();
    const [open, setOpen] = useState(false);
    const [query, setQuery] = useState('');
    const [mode, setMode] = useState<'theme' | 'language' | null>(null);
    const [selected, setSelected] = useState(0);
    const [items, setItems] = useState<Resource[]>([]);
    const [truncated, setTruncated] = useState(false);
    const [loading, setLoading] = useState(false);
    const [error, setError] = useState<string | null>(null);
    const [signingOut, setSigningOut] = useState(false);
    const input = useRef<HTMLInputElement>(null);
    const listId = useId();
    const debounced = useDebounced(query.trim(), 150);

    function changeOpen(value: boolean) {
        setOpen(value);
        if (value) {
            setQuery('');
            setSelected(0);
            setMode(null);
            setError(null);
        }
    }

    useEffect(() => {
        const onKey = (event: KeyboardEvent) => {
            if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === 'k' && !event.isComposing) {
                if (!open && document.querySelector('[role="dialog"]')) return;
                event.preventDefault();
                if (!event.repeat) changeOpen(!open);
            }
        };
        document.addEventListener('keydown', onKey);
        return () => document.removeEventListener('keydown', onKey);
    }, [open]);

    useEffect(() => {
        setOpen(false);
    }, [url]);

    useEffect(() => {
        if (!open || mode !== null) return;
        const controller = new AbortController();
        setLoading(true);
        setError(null);
        fetch(`/search?q=${encodeURIComponent(debounced)}`, {
            credentials: 'same-origin',
            headers: { Accept: 'application/json' },
            signal: controller.signal,
        })
            .then(async (res) => {
                if (!res.ok) throw new Error(res.statusText);
                return (await res.json()) as { items: Resource[]; truncated: boolean };
            })
            .then((data) => {
                setItems(data.items ?? []);
                setTruncated(!!data.truncated);
                setSelected(0);
            })
            .catch((err) => {
                if (err instanceof DOMException && err.name === 'AbortError') return;
                setError(err instanceof Error ? err.message : String(err));
            })
            .finally(() => {
                if (!controller.signal.aborted) setLoading(false);
            });
        return () => controller.abort();
    }, [open, mode, debounced]);

    function chooseMode(value: 'theme' | 'language' | null) {
        setMode(value);
        setQuery('');
        setSelected(0);
        input.current?.focus();
    }

    function go(href: string) {
        setOpen(false);
        router.visit(href);
    }

    function visit(resource: Resource) {
        switch (resource.kind) {
            case 'project':
                return go(`/projects/${resource.id}`);
            case 'app':
                return go(`/projects/${resource.project_id}/apps/${resource.id}`);
            case 'database':
                return go(`/databases/${resource.id}`);
            case 'domain':
                return go('/routing');
            case 'registry':
                return go('/registry');
            case 'git':
                return go('/git');
            case 'storage':
                return go('/settings?tab=storage');
        }
    }

    const labels: Record<ResourceKind, string> = {
        project: t.shell.projects,
        app: t.project.apps,
        database: t.shell.databases,
        domain: t.routing.title,
        registry: t.shell.registry,
        git: t.settingsGit.title,
        storage: t.settingsStorage.title,
    };

    const pageLinks: readonly (readonly [string, string, Icon, string])[] = [
        ['overview', t.shell.overview, SquaresFour, '/'],
        ['projects', t.shell.projects, FolderSimple, '/projects'],
        ['databases', t.shell.databases, Database, '/databases'],
        ['activity', t.shell.activity, ClockCounterClockwise, '/activity'],
        ['routing', t.routing.title, Globe, '/routing'],
        ['registry', t.shell.registry, Package, '/registry'],
        ['storage', t.storage.title, HardDrives, '/storage'],
        ['settings', t.common.settings, GearSix, '/settings'],
        ['git', t.settingsGit.title, GitBranch, '/git'],
        ['tokens', t.settingsTokens.title, GearSix, '/tokens'],
        ...(can.admin
            ? ([
                  ['backup', t.settingsBackup.title, ClockCounterClockwise, '/backups'],
                  ['cron', t.cronJobs.title, Timer, '/cron'],
              ] as const)
            : []),
    ];

    const local: Entry[] = [
        ...(onOpenTerminal
            ? [
                  {
                      id: 'host-terminal',
                      label: t.shell.hostTerminal,
                      icon: TerminalWindow,
                      group: c.actions,
                      keywords: 'open terminal shell console ssh host server root command line',
                      run: () => {
                          setOpen(false);
                          onOpenTerminal();
                      },
                  },
              ]
            : []),
        {
            id: 'choose-theme',
            label: t.shell.chooseTheme,
            detail: theme.name,
            icon: Palette,
            group: c.preferences,
            keywords: 'theme switch appearance dark light',
            run: () => chooseMode('theme'),
        },
        {
            id: 'choose-language',
            label: t.shell.chooseLanguage,
            detail: languages.find((l) => l.code === lang)?.name,
            icon: Translate,
            group: c.preferences,
            keywords: 'language switch locale translate',
            run: () => chooseMode('language'),
        },
        {
            id: 'whats-new',
            label: t.shell.whatsNew,
            icon: Gift,
            group: c.preferences,
            keywords: 'whats new changelog release notes version changes news',
            run: () => {
                setOpen(false);
                openWhatsNew();
            },
        },
        {
            id: 'sign-out',
            label: signingOut ? t.shell.signingOut : t.shell.signOut,
            icon: SignOut,
            group: c.preferences,
            keywords: 'logout log out sign out disconnect',
            disabled: signingOut,
            run: () => {
                if (signingOut) return;
                setSigningOut(true);
                router.post('/logout', {}, { onFinish: () => setSigningOut(false) });
            },
        },
        ...pageLinks.map(([id, label, icon, href]) => ({
            id,
            label,
            icon,
            group: c.pages,
            keywords: id,
            run: () => go(href),
        })),
        ...(
            [
                ['storage', t.settingsStorage.title, HardDrives],
                ['builds', t.settingsBuilds.title, GearSix],
                ['notifications', t.settingsNotifications.title, GearSix],
            ] as const
        ).map(([tab, label, icon]) => ({
            id: `settings-${tab}`,
            label,
            icon,
            group: c.pages,
            keywords: tab,
            run: () => go(`/settings?tab=${tab}`),
        })),
    ];

    const terms = fold(query).trim().split(/\s+/).filter(Boolean);
    const matches = (value: string) => terms.every((term) => fold(value).includes(term));

    const entries: Entry[] =
        mode === 'theme'
            ? themes
                  .filter((item) => matches(`${item.name} ${item.mode} ${t.theme[item.mode]}`))
                  .map((item) => ({
                      id: item.id,
                      label: item.name,
                      detail: t.theme[item.mode],
                      icon: Palette,
                      group: t.shell.theme,
                      current: item.id === theme.id,
                      run: () => {
                          setTheme(item.id);
                          setOpen(false);
                      },
                  }))
            : mode === 'language'
              ? languages
                    .filter((item) => matches(`${item.name} ${item.english} ${item.code}`))
                    .map((item) => ({
                        id: item.code,
                        label: item.name,
                        detail: item.english,
                        icon: Translate,
                        group: t.shell.language,
                        current: item.code === lang,
                        run: () => {
                            setLang(item.code);
                            setOpen(false);
                        },
                    }))
              : [
                    ...local.filter(
                        (item) => item.group !== c.pages && matches(`${item.label} ${item.keywords ?? ''}`),
                    ),
                    ...items.map((r) => ({
                        id: `${r.kind}-${r.id}`,
                        label: r.name,
                        detail: [r.project_name !== r.name ? r.project_name : '', r.detail].filter(Boolean).join(' · '),
                        icon: icons[r.kind],
                        group: labels[r.kind],
                        run: () => visit(r),
                    })),
                    ...local.filter(
                        (item) => item.group === c.pages && matches(`${item.label} ${item.keywords ?? ''}`),
                    ),
                ];

    const groups = [...new Set(entries.map((entry) => entry.group))];
    const ordered = groups.flatMap((group) => entries.filter((entry) => entry.group === group));
    const activeIndex = Math.min(selected, ordered.length - 1);
    const activeId = activeIndex >= 0 ? `${listId}-${ordered[activeIndex].id}` : undefined;

    useEffect(() => {
        if (open && activeId) {
            document.getElementById(activeId)?.scrollIntoView({ block: 'nearest' });
        }
    }, [open, activeId]);

    const modeTitle =
        mode === 'theme' ? t.shell.chooseTheme : mode === 'language' ? t.shell.chooseLanguage : c.placeholder;
    const isMac = typeof navigator !== 'undefined' && navigator.platform.includes('Mac');

    useEffect(() => {
        if (!open) return;
        const onEscape = (event: KeyboardEvent) => {
            if (event.key === 'Escape') {
                event.preventDefault();
                changeOpen(false);
            }
        };
        document.addEventListener('keydown', onEscape);
        requestAnimationFrame(() => input.current?.focus());
        return () => document.removeEventListener('keydown', onEscape);
    }, [open]);

    return (
        <>
            <button
                type="button"
                onClick={() => changeOpen(true)}
                aria-label={c.title}
                aria-keyshortcuts="Meta+K Control+K"
                title={`${c.title} (⌘K / Ctrl+K)`}
                className="flex h-8 min-w-8 items-center gap-2 border border-line px-2 text-xs text-muted hover:border-line-strong hover:text-fg sm:w-56 md:w-72"
            >
                <MagnifyingGlass size={15} aria-hidden className="shrink-0" />
                <span className="hidden min-w-0 flex-1 truncate text-start sm:block">{c.search}</span>
                <kbd dir="ltr" className="hidden border border-line bg-bg px-1 text-[10px] sm:block">
                    {isMac ? '⌘ K' : 'Ctrl K'}
                </kbd>
            </button>
            {open && (
                <>
                    <div
                        className="fixed inset-0 z-40 bg-bg/70 backdrop-blur-[2px]"
                        onClick={() => changeOpen(false)}
                    />
                    <div
                        role="dialog"
                        aria-modal="true"
                        aria-label={c.title}
                        className="fixed start-1/2 top-[min(15vh,7rem)] z-50 flex max-h-[min(75dvh,36rem)] w-[calc(100%-2rem)] max-w-xl -translate-x-1/2 flex-col border border-line-strong bg-surface text-fg shadow-lg outline-none rtl:translate-x-1/2"
                    >
                        {mode && (
                            <div className="flex items-center gap-3 border-b border-line px-4 py-2 text-xs text-muted">
                                <button
                                    type="button"
                                    className="text-accent hover:underline"
                                    onClick={() => chooseMode(null)}
                                >
                                    {c.back}
                                </button>
                                <span>{modeTitle}</span>
                            </div>
                        )}
                        <div className="flex shrink-0 items-center gap-3 border-b border-line px-4">
                            <MagnifyingGlass size={18} aria-hidden className="shrink-0 text-accent" />
                            <input
                                ref={input}
                                value={query}
                                onChange={(e) => {
                                    setQuery(e.target.value);
                                    setSelected(0);
                                }}
                                placeholder={modeTitle}
                                maxLength={64}
                                aria-label={modeTitle}
                                role="combobox"
                                aria-expanded="true"
                                aria-controls={listId}
                                aria-autocomplete="list"
                                aria-activedescendant={activeId}
                                autoComplete="off"
                                spellCheck={false}
                                className="h-13 min-w-0 flex-1 bg-transparent text-sm outline-none! placeholder:text-muted"
                                onKeyDown={(e) => {
                                    if (e.nativeEvent.isComposing) return;
                                    if (['ArrowDown', 'ArrowUp', 'Home', 'End'].includes(e.key) && ordered.length) {
                                        if ((e.key === 'Home' || e.key === 'End') && query) return;
                                        e.preventDefault();
                                        setSelected(
                                            e.key === 'Home'
                                                ? 0
                                                : e.key === 'End'
                                                  ? ordered.length - 1
                                                  : (activeIndex + (e.key === 'ArrowDown' ? 1 : -1) + ordered.length) %
                                                    ordered.length,
                                        );
                                    }
                                    if (e.key === 'Enter') {
                                        e.preventDefault();
                                        const entry = ordered[activeIndex];
                                        if (entry && !entry.disabled) entry.run();
                                    }
                                }}
                            />
                            <button
                                type="button"
                                aria-label={t.common.close}
                                onClick={() => changeOpen(false)}
                                className="shrink-0 border border-line px-1.5 py-0.5 text-[10px] text-muted hover:text-fg"
                            >
                                Esc
                            </button>
                        </div>
                        <div id={listId} role="listbox" className="min-h-0 flex-1 overflow-y-auto p-2">
                            {error && <p className="px-3 py-2 text-xs text-danger">{error}</p>}
                            {!error && ordered.length === 0 && (
                                <p className="px-3 py-6 text-center text-xs text-muted">
                                    {loading ? c.loading : c.empty}
                                </p>
                            )}
                            {groups.map((group) => (
                                <div key={group} className="mb-2 last:mb-0">
                                    <p className="px-2 py-1 font-pixel text-[10px] tracking-wider text-muted/70 uppercase">
                                        {group}
                                    </p>
                                    {ordered
                                        .filter((entry) => entry.group === group)
                                        .map((entry) => {
                                            const idx = ordered.indexOf(entry);
                                            const active = idx === activeIndex;
                                            const EntryIcon = entry.icon;
                                            return (
                                                <button
                                                    key={entry.id}
                                                    id={`${listId}-${entry.id}`}
                                                    type="button"
                                                    role="option"
                                                    aria-selected={active}
                                                    disabled={entry.disabled}
                                                    onMouseEnter={() => setSelected(idx)}
                                                    onClick={() => entry.run()}
                                                    className={cx(
                                                        'flex w-full items-center gap-2.5 px-2.5 py-2 text-start text-sm',
                                                        active ? 'bg-raised text-fg' : 'text-muted hover:text-fg',
                                                    )}
                                                >
                                                    <EntryIcon
                                                        size={16}
                                                        aria-hidden
                                                        className={cx('shrink-0', active && 'text-accent')}
                                                    />
                                                    <span className="min-w-0 flex-1 truncate">{entry.label}</span>
                                                    {entry.detail && (
                                                        <span className="max-w-44 shrink-0 truncate text-xs text-muted">
                                                            {entry.detail}
                                                        </span>
                                                    )}
                                                    {entry.current ? (
                                                        <Check size={14} aria-hidden className="shrink-0 text-accent" />
                                                    ) : (
                                                        active && (
                                                            <ArrowRight
                                                                size={14}
                                                                aria-hidden
                                                                className="shrink-0 text-accent"
                                                            />
                                                        )
                                                    )}
                                                </button>
                                            );
                                        })}
                                </div>
                            ))}
                        </div>
                        <div className="flex shrink-0 flex-wrap items-center gap-x-4 gap-y-1 border-t border-line px-4 py-2 text-[10px] text-muted">
                            <span>
                                <kbd>↑ ↓</kbd> {c.navigate}
                            </span>
                            <span>
                                <kbd>↵</kbd> {c.select}
                            </span>
                            <span>
                                <kbd>Esc</kbd> {c.close}
                            </span>
                            {mode === null && !loading && truncated && <span className="basis-full">{c.more}</span>}
                        </div>
                    </div>
                </>
            )}
        </>
    );
}

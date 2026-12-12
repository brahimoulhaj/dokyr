import { Combobox } from '@base-ui/react/combobox';
import { useEffect, useRef, useState } from 'react';
import { useT } from '@/lib/i18n';
import { Button, ErrorNote } from './ui';
export type Repo = { full_name: string; clone_url: string; default_branch: string; private: boolean };

function RepositoryLink({ repo }: { repo: Repo }) {
    return (
        <a
            href={repo.clone_url.replace(/\.git$/, '')}
            target="_blank"
            rel="noopener noreferrer"
            aria-label={`Open ${repo.full_name} in a new tab`}
            className="inline-flex size-8 shrink-0 items-center justify-center text-accent hover:bg-raised hover:text-fg"
        >
            <svg
                aria-hidden="true"
                width="15"
                height="15"
                viewBox="0 0 24 24"
                fill="none"
                stroke="currentColor"
                strokeWidth="2"
            >
                <path d="M14 3h7v7M21 3 10 14M10 4H4v16h16v-6" />
            </svg>
        </a>
    );
}

export function GitRepositories({
    id,
    onPick,
    onDeploy,
}: {
    id: string;
    onPick?: (repo: Repo) => void;
    onDeploy?: (repo: Repo) => void;
}) {
    const t = useT();
    const [repos, setRepos] = useState<Repo[]>();
    const [query, setQuery] = useState('');
    const input = useRef<HTMLInputElement>(null);
    const [open, setOpen] = useState(false);
    const [error, setError] = useState('');
    const [attempt, reload] = useState(0);
    const [started, setStarted] = useState(false);
    useEffect(() => {
        if (!started) return;
        const controller = new AbortController();
        setRepos(undefined);
        setError('');
        async function load() {
            try {
                const response = await fetch(`/git/${id}/repositories`, {
                    headers: { Accept: 'application/json' },
                    signal: controller.signal,
                });
                const data = await response.json();
                if (!response.ok || !Array.isArray(data)) throw new Error(data.message || response.statusText);
                if (!controller.signal.aborted) setRepos(data);
            } catch (err) {
                if (!controller.signal.aborted) setError(err instanceof Error ? err.message : String(err));
            }
        }
        void load();
        return () => controller.abort();
    }, [id, attempt, started]);
    const empty = error ? (
        <ErrorNote>{error}</ErrorNote>
    ) : !repos ? (
        t.source.loadingRepositories
    ) : !repos.length ? (
        t.source.noRepositories
    ) : (
        t.source.noRepositoryMatches
    );
    if (!onPick) {
        const search = query.trim().toLowerCase();
        const matches = repos?.filter((repo) => repo.full_name.toLowerCase().includes(search));
        return (
            <details
                className="border border-line text-xs"
                onToggle={(event) => {
                    if (event.currentTarget.open) setStarted(true);
                }}
            >
                <summary className="cursor-pointer px-3 py-2 hover:bg-raised">
                    Browse repositories{repos && <span className="ms-2 text-muted">{repos.length}</span>}
                </summary>
                <div className="flex items-center gap-2 border-t border-line p-2">
                    <input
                        type="search"
                        className="h-9 min-w-0 flex-1 border border-line bg-bg px-3 text-sm"
                        aria-label={t.source.searchRepositories}
                        placeholder={t.source.searchRepositories}
                        value={query}
                        onChange={(event) => setQuery(event.target.value)}
                    />
                    {repos && search && (
                        <span aria-live="polite" className="text-muted">
                            {matches?.length} / {repos.length}
                        </span>
                    )}
                    <Button
                        type="button"
                        variant="ghost"
                        disabled={!repos && !error}
                        onClick={() => reload((x) => x + 1)}
                    >
                        Refresh
                    </Button>
                </div>
                {matches?.length ? (
                    <ul
                        key={search}
                        className="max-h-64 divide-y divide-line overflow-y-auto overscroll-contain border-t border-line"
                    >
                        {matches.map((repo) => (
                            <li key={repo.full_name} className="flex items-center gap-3 py-1 ps-3 pe-1">
                                <span className="min-w-0 flex-1 break-all">{repo.full_name}</span>
                                <span className="hidden max-w-1/4 truncate text-muted sm:block">
                                    {repo.default_branch}
                                </span>
                                <span className="text-muted">{repo.private ? 'Private' : 'Public'}</span>
                                <RepositoryLink repo={repo} />
                                {onDeploy && (
                                    <button
                                        type="button"
                                        className="border border-line px-2 py-1 text-accent hover:border-accent"
                                        onClick={() => onDeploy(repo)}
                                    >
                                        Deploy
                                    </button>
                                )}
                            </li>
                        ))}
                    </ul>
                ) : (
                    <div role="status" className="px-3 py-2 text-muted">
                        {empty}
                    </div>
                )}
            </details>
        );
    }
    return (
        <div className="flex items-center gap-2 text-xs">
            <Combobox.Root
                items={repos ?? []}
                open={open}
                onOpenChange={setOpen}
                openOnInputClick
                autoHighlight
                value={null}
                itemToStringLabel={(repo: Repo) => repo.full_name}
                onValueChange={(repo: Repo | null) => {
                    if (repo) onPick(repo);
                }}
            >
                <Combobox.Input
                    ref={input}
                    className="h-9 min-w-0 flex-1 border border-line bg-bg px-3 text-sm"
                    placeholder={t.source.searchRepositories}
                    aria-label={t.source.searchRepositories}
                    onFocus={() => {
                        setStarted(true);
                        setOpen(true);
                    }}
                />
                <Combobox.Portal>
                    <Combobox.Positioner sideOffset={4} className="isolate z-50">
                        <Combobox.Popup className="w-(--anchor-width) border border-line-strong bg-surface text-xs text-fg shadow-lg">
                            <Combobox.Empty className="px-3 py-2 text-muted empty:hidden">{empty}</Combobox.Empty>
                            <Combobox.List className="max-h-[min(14rem,var(--available-height))] divide-y divide-line overflow-y-auto overscroll-contain">
                                {(repo: Repo) => (
                                    <Combobox.Item
                                        key={repo.full_name}
                                        value={repo}
                                        className="flex cursor-pointer items-center gap-2 ps-3 pe-1 break-all text-accent data-[highlighted]:bg-raised"
                                    >
                                        <span className="grow py-2">
                                            {repo.full_name}· {repo.default_branch}
                                        </span>
                                    </Combobox.Item>
                                )}
                            </Combobox.List>
                        </Combobox.Popup>
                    </Combobox.Positioner>
                </Combobox.Portal>
            </Combobox.Root>
            <Button
                type="button"
                variant="ghost"
                disabled={started && !repos && !error}
                onClick={() => {
                    reload((x) => x + 1);
                    input.current?.focus();
                    setOpen(true);
                }}
            >
                Refresh
            </Button>
        </div>
    );
}

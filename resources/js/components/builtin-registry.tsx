import { Link, usePage, useForm } from '@inertiajs/react';
import { useState, useEffect, type FormEvent } from 'react';
import { Sheet, SheetActions } from '@/components/sheet';
import {
    Badge,
    Button,
    CheckOption,
    ConfirmButton,
    cx,
    Empty,
    ErrorNote,
    Field,
    HelpTip,
    HttpOnlyChoice,
    Panel,
    QueryState,
} from '@/components/ui';
import { dateTime, timeAgo, formatBytes } from '@/lib/format';
import { useCan } from '@/lib/can';
import { useT } from '@/lib/i18n';

import { requestJson } from '@/lib/json';
type RegistryToken = { ID: string; Name: string; Scope: string; LastUsedAt: string };
type RepositoryTag = { name: string; size: number; digest?: string; platforms: string[] };
type Repository = { name: string; size: number; tags: RepositoryTag[] };
export type RegistrySettings = {
    domain: string;
    enabled: boolean;
    build_cache: boolean;
    tls_mode?: string;
    s3_connection_id: string;
    state: string;
    address: string;
};
type Props = {
    settings: Omit<RegistrySettings, 'address' | 'state' | 's3_connection_id'>;
    address: string;
    state: string;
    s3_connection_id: string;
    tokens: RegistryToken[] | null;
    connections: { id: string; name: string }[];
    panel_domain: string;
    created_token?: string;
};
export function useRegistry() {
    const { settings, state, address, s3_connection_id, tokens, connections, panel_domain } = usePage<Props>().props;
    return {
        settings: { ...settings, state, address, s3_connection_id },
        tokens: tokens ?? [],
        connections,
        panel_domain,
    };
}
/** The built-in registry's settings: to turn it on (in a sheet), or to change it once on
 * (its Settings tab). */
export function BuiltinForm({
    saved,
    mode,
    onDone,
}: {
    saved: RegistrySettings;
    mode: 'enable' | 'edit';
    onDone?: () => void;
}) {
    const t = useT().builtinRegistry;
    const { connections, panel_domain } = useRegistry();
    const suggested = panel_domain ? 'registry.' + panel_domain.replace(/^[^.]+\./, '') : 'registry.example.com';
    const save = useForm({
        enabled: true,
        domain: saved.domain || '',
        s3_connection_id: saved.s3_connection_id,
        build_cache: saved.build_cache,
        tls_mode: saved.tls_mode || 'auto',
    });
    const form = save.data;
    function submitForm() {
        save.transform((data) => ({ ...data, domain: data.domain.trim() || suggested }));
        save.put(mode === 'enable' ? '/registry/builtin' : '/registry/builtin?tab=settings', {
            onSuccess: onDone,
            preserveScroll: true,
        });
    }
    const dirty =
        mode === 'enable' ||
        form.domain !== saved.domain ||
        form.s3_connection_id !== saved.s3_connection_id ||
        form.build_cache !== saved.build_cache ||
        form.tls_mode !== (saved.tls_mode || 'auto');
    const submit = (
        <Button type="submit" disabled={!dirty || save.processing}>
            {mode === 'enable' ? (save.processing ? t.enabling : t.enableSave) : save.processing ? t.saving : t.save}
        </Button>
    );
    return (
        <form
            onSubmit={(e: FormEvent) => {
                e.preventDefault();
                submitForm();
            }}
            className="space-y-5 p-5"
        >
            <Field
                label={t.domain}
                name="registry-domain"
                dir="ltr"
                placeholder={suggested}
                hint={t.domainHint}
                value={form.domain}
                onChange={(e) => save.setData({ ...form, domain: e.target.value })}
                autoComplete="off"
                spellCheck={false}
            />
            <div className="space-y-1.5">
                <HttpOnlyChoice
                    checked={form.tls_mode === 'http_only'}
                    onChange={(v) => save.setData({ ...form, tls_mode: v ? 'http_only' : 'auto' })}
                />
                {form.tls_mode === 'http_only' && <p className="text-xs text-warn">{t.httpOnlyLimit}</p>}
            </div>
            <label className="block space-y-1.5 text-xs text-muted">
                {t.storage}
                <select
                    value={form.s3_connection_id}
                    onChange={(e) => save.setData({ ...form, s3_connection_id: e.target.value })}
                    className="block h-9 w-full border border-line bg-bg px-2 text-sm text-fg"
                >
                    <option value="">{t.storageVolume}</option>
                    {connections.map((c) => (
                        <option key={c.id} value={c.id}>
                            {t.storageS3(c.name)}
                        </option>
                    ))}
                </select>
                <span className="block">
                    {t.storageHint}{' '}
                    <Link href="/storage?tab=connections" className="text-accent hover:underline">
                        {t.addS3}
                    </Link>
                </span>
            </label>
            <CheckOption
                checked={form.build_cache}
                onChange={(v) => save.setData({ ...form, build_cache: v })}
                label={t.buildCache}
                hint={t.buildCacheHint}
            />
            {save.hasErrors && <ErrorNote>{(Object.values(save.errors) as string[])[0]}</ErrorNote>}
            {mode === 'enable' ? <SheetActions>{submit}</SheetActions> : submit}
        </form>
    );
}

/** Turns the registry off; its images stay in their storage. */
export function TurnOff({ saved }: { saved: RegistrySettings }) {
    const t = useT().builtinRegistry;
    const off = useForm({ enabled: false, domain: saved.domain });
    return (
        <section className="space-y-3 border-t border-danger/30 p-5">
            <h3 className="font-pixel text-xs text-danger uppercase">{t.turnOff}</h3>
            <p className="text-xs text-muted">{t.turnOffHint}</p>
            <ConfirmButton
                label={t.turnOffButton}
                confirm={t.turnOffConfirm}
                pending={off.processing}
                onConfirm={() => off.put('/registry/builtin')}
            />
            {off.hasErrors && <ErrorNote>{(Object.values(off.errors) as string[])[0]}</ErrorNote>}
        </section>
    );
}

/** The container state as a badge. */
export function StateBadge({ state }: { state?: string }) {
    const t = useT().builtinRegistry;
    const s = state ?? 'off';
    return <Badge tone={s === 'running' ? 'accent' : s === 'off' ? 'muted' : 'warn'}>{t.states[s] ?? s}</Badge>;
}

export function PushHelp({ domain }: { domain: string }) {
    const t = useT().builtinRegistry;
    return (
        <Panel title={t.how}>
            <div className="space-y-2 p-4">
                <p className="text-sm text-muted">{t.howIntro}</p>
                <pre dir="ltr" className="overflow-x-auto border border-line bg-bg p-3 text-xs">
                    {`docker login ${domain} -u <token name>\ndocker tag my-app ${domain}/team/my-app:1.0\ndocker push ${domain}/team/my-app:1.0`}
                </pre>
                <p className="pt-1 text-sm text-muted">{t.pullIntro}</p>
                <pre dir="ltr" className="overflow-x-auto border border-line bg-bg p-3 text-xs">
                    {`docker pull ${domain}/team/my-app:1.0`}
                </pre>
                <p className="text-xs text-muted">{t.deploy}</p>
            </div>
        </Panel>
    );
}

/** Tokens: the list; creating one happens in a sheet, which then shows the secret once. */
export function Tokens() {
    const { tokens } = useRegistry();
    const tt = useT();
    const t = tt.builtinRegistry;
    const [open, setOpen] = useState(false);
    return (
        <Panel
            title={t.tokens}
            actions={
                <Button variant="ghost" onClick={() => setOpen(true)}>
                    {t.create}
                </Button>
            }
        >
            <p className="border-b border-line px-4 py-3 text-sm text-muted">{t.tokensIntro}</p>

            {tokens &&
                (tokens.length === 0 ? (
                    <p className="px-4 py-3 text-sm text-muted">{t.noTokens}</p>
                ) : (
                    <ul className="divide-y divide-line">
                        {tokens.map((tok) => (
                            <TokenRow key={tok.ID} token={tok} />
                        ))}
                    </ul>
                ))}
            <Sheet open={open} onOpenChange={setOpen} title={t.create} description={t.tokensIntro}>
                {/* Remounted on each opening: a fresh form, no secret left from the last one. */}
                {open && <CreateToken onDone={() => setOpen(false)} />}
            </Sheet>
        </Panel>
    );
}

function CreateToken({ onDone }: { onDone: () => void }) {
    const tt = useT();
    const t = tt.builtinRegistry;
    const create = useForm({ name: '', scope: 'push' });
    const { name, scope } = create.data;
    const [secret, setSecret] = useState('');
    if (secret) return <NewToken token={{ name, token: secret }} onDone={onDone} />;
    return (
        <form
            onSubmit={(e: FormEvent) => {
                e.preventDefault();
                create.post('/registry/builtin/tokens?tab=settings', {
                    preserveScroll: true,
                    onSuccess: (page) =>
                        setSecret(typeof page.props.created_token === 'string' ? page.props.created_token : ''),
                });
            }}
            className="space-y-5 p-5"
        >
            <Field
                label={t.tokenName}
                name="registry-token-name"
                dir="ltr"
                placeholder="github-actions"
                maxLength={64}
                value={name}
                onChange={(e) => create.setData('name', e.target.value)}
                autoComplete="off"
                spellCheck={false}
            />
            <label className="block space-y-1.5 text-xs text-muted">
                {t.scope}
                <select
                    value={scope}
                    onChange={(e) => create.setData('scope', e.target.value)}
                    className="block h-9 w-full border border-line bg-bg px-2 text-sm text-fg"
                >
                    <option value="push">{t.scopePush}</option>
                    <option value="pull">{t.scopePull}</option>
                </select>
            </label>
            {create.hasErrors && <ErrorNote>{(Object.values(create.errors) as string[])[0]}</ErrorNote>}
            <SheetActions>
                <Button type="submit" disabled={!name.trim() || create.processing}>
                    {create.processing ? t.creating : t.create}
                </Button>
                <Button type="button" variant="ghost" onClick={onDone}>
                    {tt.common.cancel}
                </Button>
            </SheetActions>
        </form>
    );
}

function NewToken({ token, onDone }: { token: { name: string; token: string }; onDone: () => void }) {
    const tt = useT();
    const t = tt.builtinRegistry;
    const [copied, setCopied] = useState(false);
    const secret = token.token ?? '';
    return (
        <div className="space-y-4 p-5">
            <p className="text-sm">{t.created(token.name)}</p>
            <div className="flex flex-col gap-2 sm:flex-row">
                <input
                    readOnly
                    value={secret}
                    aria-label={t.newToken}
                    dir="ltr"
                    onFocus={(e) => e.target.select()}
                    className="block h-9 min-w-0 flex-1 border border-accent bg-bg px-3 text-sm text-fg focus:outline-none"
                />
                <Button
                    type="button"
                    variant="ghost"
                    onClick={async () => {
                        try {
                            await navigator.clipboard.writeText(secret);
                            setCopied(true);
                        } catch {
                            setCopied(false);
                        }
                    }}
                >
                    {copied ? tt.common.copied : tt.common.copy}
                </Button>
            </div>
            <SheetActions>
                <Button type="button" onClick={onDone}>
                    {tt.common.done}
                </Button>
            </SheetActions>
        </div>
    );
}

function TokenRow({ token }: { token: RegistryToken }) {
    const can = useCan();

    const t = useT().builtinRegistry;
    const revoke = useForm({});
    return (
        <li className="flex flex-wrap items-center justify-between gap-x-6 gap-y-2 px-4 py-3">
            <div className="min-w-0">
                <p className="truncate text-sm" dir="ltr">
                    {token.Name}
                </p>
                <p className="text-xs text-muted">
                    {token.Scope === 'push' ? t.scopePush : t.scopePull} ·{' '}
                    {token.LastUsedAt && !token.LastUsedAt.startsWith('0001') ? (
                        <span title={dateTime(token.LastUsedAt)}>{t.used(timeAgo(token.LastUsedAt))}</span>
                    ) : (
                        t.neverUsed
                    )}
                </p>
                {revoke.hasErrors && (
                    <p className="text-xs text-danger">{(Object.values(revoke.errors) as string[])[0]}</p>
                )}
            </div>
            {can.remove && (
                <ConfirmButton
                    label={t.revoke}
                    confirm={t.yesRevoke}
                    pending={revoke.processing}
                    onConfirm={() =>
                        revoke.delete('/registry/builtin/tokens/' + token.ID + '?tab=settings', {
                            preserveScroll: true,
                        })
                    }
                />
            )}
        </li>
    );
}

export function Repositories({ domain }: { domain: string }) {
    const t = useT().builtinRegistry;
    const can = useCan();
    const gc = useForm({});
    const [repos, setRepos] = useState<Repository[]>();
    const [error, setError] = useState<Error | null>(null);
    const [revision, setRevision] = useState(0);
    useEffect(() => {
        const refresh = () => setRevision((v) => v + 1);
        window.addEventListener('registry-changed', refresh);
        return () => window.removeEventListener('registry-changed', refresh);
    }, []);
    useEffect(() => {
        const ctrl = new AbortController();
        setError(null);
        requestJson<Repository[]>('/registry/builtin/images', undefined, ctrl.signal)
            .then((data) => {
                if (!ctrl.signal.aborted) setRepos(data);
            })
            .catch((err) => {
                if (!ctrl.signal.aborted) setError(err);
            });
        return () => ctrl.abort();
    }, [revision]);
    return (
        <Panel
            title={t.repositories}
            actions={
                can.admin && (
                    <span className="flex items-center gap-2">
                        <HelpTip label={t.gc}>{t.gcHint}</HelpTip>
                        <Button
                            variant="ghost"
                            disabled={gc.processing}
                            onClick={() =>
                                gc.post('/registry/builtin/gc', {
                                    preserveScroll: true,
                                })
                            }
                        >
                            {gc.processing ? t.gcToast : t.gc}
                        </Button>
                    </span>
                )
            }
        >
            {gc.hasErrors && <ErrorNote>{(Object.values(gc.errors) as string[])[0]}</ErrorNote>}
            <QueryState loading={!repos && !error} error={error} what={t.repositories} />
            {repos &&
                (repos.length === 0 ? (
                    <Empty title={t.noRepos} />
                ) : (
                    <div className="overflow-x-auto">
                        <table className="w-full whitespace-nowrap text-start text-sm tabular-nums">
                            <thead className="text-xs text-muted">
                                <tr>
                                    {[t.colImage, t.colTag, t.colPlatform, t.colSize].map((label) => (
                                        <th key={label} scope="col" className="px-4 py-2 text-start font-normal">
                                            {label}
                                        </th>
                                    ))}
                                    <th scope="col" className="px-4 py-2">
                                        <span className="sr-only">{t.deleteTag}</span>
                                    </th>
                                </tr>
                            </thead>
                            <tbody>
                                {repos.map((r) => (
                                    <RepoRows key={r.name} domain={domain} repo={r} />
                                ))}
                            </tbody>
                        </table>
                    </div>
                ))}
        </Panel>
    );
}

/** One image: a plain row with a single tag; with several, a row that opens to list them.
 * The group's size is what the repository stores: layers shared by tags count once. */
function RepoRows({ domain, repo }: { domain: string; repo: Repository }) {
    const t = useT().builtinRegistry;
    const [open, setOpen] = useState(false);
    if (repo.tags.length === 1) return <TagRow domain={domain} repo={repo.name} tag={repo.tags[0]} />;
    const platforms = [...new Set(repo.tags.flatMap((tag) => tag.platforms))];
    return (
        <>
            <tr
                className={cx('cursor-pointer border-t border-line hover:bg-raised', open && 'bg-raised')}
                onClick={() => setOpen(!open)}
            >
                <td className="px-4 py-2" dir="ltr">
                    <button
                        type="button"
                        aria-expanded={open}
                        className="flex items-center gap-2 text-start"
                        onClick={(e) => {
                            e.stopPropagation();
                            setOpen(!open);
                        }}
                    >
                        <span
                            aria-hidden
                            className={cx('text-xs text-muted transition-transform', open && 'rotate-90')}
                        >
                            ›
                        </span>
                        {repo.name}
                    </button>
                </td>
                <td className="px-4 py-2 text-muted">{t.tagCount(repo.tags.length)}</td>
                <td className="px-4 py-2 text-muted" dir="ltr">
                    {platforms.length ? platforms.join(', ') : '—'}
                </td>
                <td className="px-4 py-2" dir="ltr">
                    {repo.size ? formatBytes(repo.size) : '—'}
                </td>
                <td />
            </tr>
            {open &&
                repo.tags.map((tag) => <TagRow key={tag.name} domain={domain} repo={repo.name} tag={tag} nested />)}
        </>
    );
}

function TagRow({ domain, repo, tag, nested }: { domain: string; repo: string; tag: RepositoryTag; nested?: boolean }) {
    const can = useCan();

    const t = useT().builtinRegistry;
    const [copied, setCopied] = useState(false);
    const image = `${domain}/${repo}:${tag.name}`;
    const remove = useForm({});
    return (
        <tr className={cx('border-t border-line align-middle', nested && 'bg-bg/40')}>
            <td className={cx('px-4 py-2', nested && 'ps-10 text-xs text-muted')} dir="ltr">
                <button
                    type="button"
                    title={t.copyImage}
                    className="text-start hover:text-accent"
                    onClick={async () => {
                        try {
                            await navigator.clipboard.writeText(image);
                            setCopied(true);
                            setTimeout(() => setCopied(false), 1500);
                        } catch {
                            /* no clipboard */
                        }
                    }}
                >
                    {copied ? t.copied : nested ? `${repo}:${tag.name}` : repo}
                </button>
            </td>
            <td className="px-4 py-2" dir="ltr" title={tag.digest}>
                {tag.name}
            </td>
            <td className="px-4 py-2 text-muted" dir="ltr">
                {tag.platforms.length ? tag.platforms.join(', ') : '—'}
            </td>
            <td className="px-4 py-2" dir="ltr">
                {tag.digest ? formatBytes(tag.size) : '—'}
            </td>
            <td className="px-4 py-2 text-end">
                {can.remove && (
                    <ConfirmButton
                        label={t.deleteTag}
                        confirm={t.yesDelete}
                        pending={remove.processing}
                        onConfirm={() =>
                            remove.delete('/registry/builtin/images?' + new URLSearchParams({ repo, tag: tag.name }), {
                                preserveState: 'errors',
                                preserveScroll: true,
                            })
                        }
                    />
                )}
                {remove.hasErrors && (
                    <span className="ms-2 text-xs text-danger">{(Object.values(remove.errors) as string[])[0]}</span>
                )}
            </td>
        </tr>
    );
}

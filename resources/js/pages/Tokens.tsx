import { Head, router, useForm } from '@inertiajs/react';
import { type FormEvent, type ReactNode, useState } from 'react';

import { HelpTip, Button, ConfirmButton, Empty, ErrorNote, Field, PageHeader, Panel } from '@/components/ui';
import { Sheet, SheetActions } from '@/components/sheet';
import { dateTime, timeAgo } from '@/lib/format';
import { rich, useT } from '@/lib/i18n';

import AppLayout from '@/layouts/AppLayout';

type TokenItem = {
    id: string;
    name: string;
    last_used_at: string | null;
    created_at: string;
};

type GrantItem = {
    id: string;
    client_name: string;
    scope: string;
    last_used_at: string | null;
    created_at: string;
};

type Props = {
    mcp: { url: string; name: string; oauth: boolean };
    tokens: TokenItem[];
    grants: GrantItem[];
    created_token: string;
};

export default function Tokens({ tokens, grants, mcp }: Props) {
    const t = useT();
    const [open, setOpen] = useState(false);
    const [secret, setSecret] = useState('');
    const form = useForm({ name: '' });
    function close() {
        if (form.processing) return;
        setOpen(false);
        setSecret('');
        form.reset();
        form.clearErrors();
        router.reload({ only: ['tokens', 'created_token'] });
    }
    function submit(e: FormEvent) {
        e.preventDefault();
        form.post('/tokens', {
            preserveScroll: true,
            onSuccess: (page) => setSecret(page.props.created_token as string),
        });
    }
    return (
        <div className="space-y-6">
            <Head title={t.settingsTokens.title} />
            <PageHeader
                title={
                    <>
                        {t.settingsTokens.title}
                        <TokensHelp />
                    </>
                }
            />
            <Panel
                actions={
                    <Button variant="ghost" className="h-7 px-2 text-xs" onClick={() => setOpen(true)}>
                        {t.settingsTokens.createToken}
                    </Button>
                }
            >
                <Sheet open={open} onOpenChange={(o) => !o && close()} title={t.settingsTokens.createToken}>
                    {secret ? (
                        <NewSecret token={{ name: form.data.name, token: secret }} onDone={close} />
                    ) : (
                        <form onSubmit={submit} className="space-y-5 p-5">
                            <Field
                                label={t.common.name}
                                name="token-name"
                                placeholder="github-actions"
                                maxLength={64}
                                value={form.data.name}
                                onChange={(e) => form.setData('name', e.target.value)}
                                autoComplete="off"
                            />
                            {form.errors.name && <ErrorNote>{form.errors.name}</ErrorNote>}
                            <SheetActions>
                                <Button type="submit" disabled={!form.data.name.trim() || form.processing}>
                                    {form.processing ? t.common.creating : t.settingsTokens.createToken}
                                </Button>
                                <Button type="button" variant="ghost" onClick={close}>
                                    {t.common.cancel}
                                </Button>
                            </SheetActions>
                        </form>
                    )}
                </Sheet>
                {tokens.length === 0 ? (
                    <Empty title={t.settingsTokens.empty} />
                ) : (
                    <ul className="divide-y divide-line">
                        {tokens.map((token) => (
                            <TokenRow key={token.id} token={token} />
                        ))}
                    </ul>
                )}
            </Panel>
            <McpConnect grants={grants} mcp={mcp} />
        </div>
    );
}
Tokens.layout = (page: ReactNode) => <AppLayout>{page}</AppLayout>;
function useRevoke(path: string) {
    const [isPending, setPending] = useState(false);
    const [error, setError] = useState('');
    function mutate() {
        setPending(true);
        router.delete(path, {
            preserveScroll: true,
            onError: (errors) => setError(Object.values(errors).join(' ')),
            onFinish: () => setPending(false),
        });
    }
    return { isPending, error, mutate };
}
function TokensHelp() {
    const t = useT();
    return (
        <HelpTip label={t.settingsTokens.title}>
            {rich(t.settingsTokens.intro, { header: () => <code dir="ltr">Authorization: Bearer &lt;token&gt;</code> })}
        </HelpTip>
    );
}

function NewSecret({ token, onDone }: { token: { name: string; token: string }; onDone: () => void }) {
    const t = useT();
    const [copied, setCopied] = useState(false);
    const secret = token.token;

    async function copy() {
        try {
            await navigator.clipboard.writeText(secret);
            setCopied(true);
        } catch {
            setCopied(false);
        }
    }

    return (
        <div className="space-y-5 p-5">
            <p className="text-sm">
                {rich(t.settingsTokens.created, { name: () => <span className="text-accent">{token.name}</span> })}
            </p>
            <div className="flex flex-col gap-2 sm:flex-row">
                <input
                    readOnly
                    value={secret}
                    aria-label={t.settingsTokens.newTokenLabel}
                    dir="ltr"
                    onFocus={(e) => e.target.select()}
                    className="block h-9 min-w-0 flex-1 border border-accent bg-bg px-3 text-sm text-fg focus:outline-none"
                />
                <Button type="button" variant="ghost" onClick={copy}>
                    {copied ? t.common.copied : t.common.copy}
                </Button>
            </div>
            <pre dir="ltr" className="overflow-x-auto border border-line bg-bg p-3 text-xs text-muted">
                curl -H "Authorization: Bearer {secret}" {location.origin}/api/projects
            </pre>
            <SheetActions>
                <Button type="button" onClick={onDone}>
                    {t.common.done}
                </Button>
            </SheetActions>
        </div>
    );
}

function TokenRow({ token }: { token: TokenItem }) {
    const t = useT();
    const revoke = useRevoke(`/tokens/${token.id}`);
    return (
        <li className="flex flex-wrap items-center justify-between gap-x-6 gap-y-2 px-4 py-3">
            <div className="min-w-0">
                <p className="truncate text-sm">{token.name}</p>
                <p className="text-xs text-muted">
                    <span title={dateTime(token.created_at)}>
                        {t.settingsTokens.createdAgo(timeAgo(token.created_at))}
                    </span>
                    {' · '}
                    <span title={dateTime(token.last_used_at)}>
                        {token.last_used_at
                            ? t.settingsTokens.lastUsed(timeAgo(token.last_used_at))
                            : t.settingsTokens.neverUsed}
                    </span>
                </p>
                {revoke.error && <p className="text-xs text-danger">{revoke.error}</p>}
            </div>
            <ConfirmButton
                label={t.settingsTokens.revoke}
                confirm={t.settingsTokens.yesRevoke}
                pending={revoke.isPending}
                onConfirm={() => revoke.mutate()}
            />
        </li>
    );
}
function McpConnect({ mcp, grants }: Pick<Props, 'mcp' | 'grants'>) {
    const t = useT();
    return (
        <div className="space-y-6">
            <Panel title={t.mcp.title}>
                <div className="space-y-5 p-4">
                    <p className="text-sm text-muted">{t.mcp.intro}</p>
                    <div>
                        <p className="mb-1 text-xs text-muted">{t.mcp.serverUrl}</p>
                        <Copyable text={mcp.url} />
                    </div>
                    <p className={mcp.oauth ? 'text-xs text-accent' : 'text-xs text-muted'}>
                        {mcp.oauth ? t.mcp.oauthOn : t.mcp.oauthOff}
                    </p>
                    {mcp.oauth && (
                        <section className="space-y-2">
                            <h3 className="text-sm">{t.mcp.withOAuth}</h3>
                            <p className="text-xs text-muted">{t.mcp.withOAuthHint}</p>
                            <Copyable text={`claude mcp add --transport http ${mcp.name} ${mcp.url}`} />
                        </section>
                    )}
                    <section className="space-y-2">
                        <h3 className="text-sm">{t.mcp.withToken}</h3>
                        <p className="text-xs text-muted">{t.mcp.withTokenHint}</p>
                        <Copyable
                            text={`claude mcp add --transport http ${mcp.name} ${mcp.url} --header "Authorization: Bearer <token>"`}
                        />
                        <Copyable
                            block
                            text={JSON.stringify(
                                {
                                    mcpServers: {
                                        [mcp.name]: { url: mcp.url, headers: { Authorization: 'Bearer <token>' } },
                                    },
                                },
                                null,
                                2,
                            )}
                        />
                    </section>
                </div>
            </Panel>
            <Panel title={t.mcp.connected}>
                {grants.length === 0 ? (
                    <Empty title={t.mcp.noConnected} />
                ) : (
                    <ul className="divide-y divide-line">
                        {grants.map((g) => (
                            <GrantRow key={g.id} grant={g} />
                        ))}
                    </ul>
                )}
            </Panel>
        </div>
    );
}

/** A value to copy: one line, or a block of text. */
function Copyable({ text, block = false }: { text: string; block?: boolean }) {
    const t = useT();
    const [copied, setCopied] = useState(false);
    async function copy() {
        try {
            await navigator.clipboard.writeText(text);
            setCopied(true);
            setTimeout(() => setCopied(false), 1500);
        } catch {
            setCopied(false);
        }
    }
    return (
        <div className="flex items-start gap-2">
            <pre
                dir="ltr"
                className={`min-w-0 flex-1 overflow-x-auto border border-line bg-bg p-2 text-xs ${block ? '' : 'whitespace-pre'}`}
            >
                {text}
            </pre>
            <Button type="button" variant="ghost" className="h-8 shrink-0 px-2 text-xs" onClick={copy}>
                {copied ? t.common.copied : t.common.copy}
            </Button>
        </div>
    );
}

function GrantRow({ grant }: { grant: GrantItem }) {
    const t = useT();
    const revoke = useRevoke(`/tokens/grants/${grant.id}`);
    return (
        <li className="flex flex-wrap items-center justify-between gap-x-6 gap-y-2 px-4 py-3">
            <div className="min-w-0">
                <p className="truncate text-sm">
                    {grant.client_name}{' '}
                    <span className="text-xs text-muted">
                        · {grant.scope === 'write' ? t.mcp.scopeWrite : t.mcp.scopeRead}
                    </span>
                </p>
                <p className="text-xs text-muted">
                    <span title={dateTime(grant.created_at)}>
                        {t.settingsTokens.createdAgo(timeAgo(grant.created_at))}
                    </span>
                    {' · '}
                    <span title={dateTime(grant.last_used_at)}>
                        {grant.last_used_at
                            ? t.settingsTokens.lastUsed(timeAgo(grant.last_used_at))
                            : t.settingsTokens.neverUsed}
                    </span>
                </p>
                {revoke.error && <p className="text-xs text-danger">{revoke.error}</p>}
            </div>
            <ConfirmButton
                label={t.mcp.disconnect}
                confirm={t.mcp.yesDisconnect}
                pending={revoke.isPending}
                onConfirm={() => revoke.mutate()}
            />
        </li>
    );
}

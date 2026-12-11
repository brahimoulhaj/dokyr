import { Head, router, useForm } from '@inertiajs/react';
import { type FormEvent, type ReactNode, useState } from 'react';

import { Badge, Button, ConfirmButton, Empty, ErrorNote, Field, PageHeader, Panel } from '@legacy/components/ui';
import { timeAgo } from '@legacy/lib/format';
import { useT } from '@legacy/lib/i18n';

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
    tokens: TokenItem[];
    grants: GrantItem[];
    created_token: string;
};

export default function Tokens({ tokens, grants, created_token }: Props) {
    const t = useT();
    const [copied, setCopied] = useState(false);
    const [revoking, setRevoking] = useState<string | null>(null);
    const form = useForm({ name: '' });

    function submit(e: FormEvent) {
        e.preventDefault();
        form.post('/tokens', {
            onSuccess: () => form.reset(),
        });
    }

    function copySecret() {
        if (!created_token) return;
        void navigator.clipboard.writeText(created_token);
        setCopied(true);
        setTimeout(() => setCopied(false), 2000);
    }

    function revokeToken(id: string) {
        setRevoking(id);
        router.delete(`/tokens/${id}`, {
            onFinish: () => setRevoking(null),
        });
    }

    function revokeGrant(id: string) {
        setRevoking(id);
        router.delete(`/tokens/grants/${id}`, {
            onFinish: () => setRevoking(null),
        });
    }

    return (
        <div className="space-y-6">
            <Head title="API tokens" />
            <PageHeader
                title="API tokens"
                subtitle="Personal access tokens for the Dokyr CLI and API. Tokens carry your role in the active team."
            />

            {created_token && (
                <Panel title="New token created">
                    <div className="space-y-3 p-4">
                        <p className="text-xs text-muted">
                            Copy this token now. For security, it will not be shown again.
                        </p>
                        <div className="flex flex-wrap items-center gap-2">
                            <code
                                dir="ltr"
                                className="flex-1 break-all border border-line bg-bg px-3 py-2 font-mono text-xs"
                            >
                                {created_token}
                            </code>
                            <Button type="button" onClick={copySecret}>
                                {copied ? 'Copied' : 'Copy'}
                            </Button>
                        </div>
                    </div>
                </Panel>
            )}

            <Panel title="Create API token">
                <form onSubmit={submit} className="flex max-w-lg flex-wrap items-end gap-3 p-4">
                    <div className="min-w-[14rem] flex-1">
                        <Field
                            label={t.common.name}
                            name="name"
                            required
                            maxLength={64}
                            placeholder="CLI laptop, GitHub Actions…"
                            value={form.data.name}
                            onChange={(e) => form.setData('name', e.target.value)}
                        />
                    </div>
                    <Button type="submit" disabled={form.processing}>
                        {form.processing ? t.common.saving : 'Create token'}
                    </Button>
                    {form.errors.name && (
                        <div className="w-full">
                            <ErrorNote>{form.errors.name}</ErrorNote>
                        </div>
                    )}
                </form>
            </Panel>

            <Panel title="Active tokens">
                {tokens.length === 0 ? (
                    <Empty title="No API tokens yet" />
                ) : (
                    <ul className="divide-y divide-line">
                        {tokens.map((tok) => (
                            <li
                                key={tok.id}
                                className="flex flex-wrap items-center justify-between gap-4 px-4 py-3 text-sm"
                            >
                                <div>
                                    <span className="block font-medium">{tok.name}</span>
                                    <span className="text-xs text-muted">
                                        Created {timeAgo(tok.created_at)}
                                        {tok.last_used_at
                                            ? ` · Last used ${timeAgo(tok.last_used_at)}`
                                            : ' · Never used'}
                                    </span>
                                </div>
                                <ConfirmButton
                                    label="Revoke"
                                    confirm="Yes, revoke"
                                    pending={revoking === tok.id}
                                    onConfirm={() => revokeToken(tok.id)}
                                />
                            </li>
                        ))}
                    </ul>
                )}
            </Panel>

            {grants.length > 0 && (
                <Panel title="Connected OAuth applications">
                    <ul className="divide-y divide-line">
                        {grants.map((g) => (
                            <li
                                key={g.id}
                                className="flex flex-wrap items-center justify-between gap-4 px-4 py-3 text-sm"
                            >
                                <div className="space-y-1">
                                    <div className="flex items-center gap-2">
                                        <span className="font-medium">{g.client_name}</span>
                                        <Badge tone="muted">{g.scope}</Badge>
                                    </div>
                                    <span className="block text-xs text-muted">
                                        Authorized {timeAgo(g.created_at)}
                                        {g.last_used_at ? ` · Last used ${timeAgo(g.last_used_at)}` : ''}
                                    </span>
                                </div>
                                <ConfirmButton
                                    label="Revoke"
                                    confirm="Yes, revoke"
                                    pending={revoking === g.id}
                                    onConfirm={() => revokeGrant(g.id)}
                                />
                            </li>
                        ))}
                    </ul>
                </Panel>
            )}
        </div>
    );
}

Tokens.layout = (page: ReactNode) => <AppLayout>{page}</AppLayout>;

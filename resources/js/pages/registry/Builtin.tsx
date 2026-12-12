import { Head, Link, router, useForm, usePage } from '@inertiajs/react';
import { type FormEvent, type ReactNode, useState } from 'react';

import { Badge, Button, ConfirmButton, Empty, ErrorNote, Field, PageHeader, Panel } from '@/components/ui';
import AppLayout from '@/layouts/AppLayout';
import { useCan } from '@/lib/can';
import { useT } from '@/lib/i18n';
import type { SharedProps } from '@/types';

type Props = {
    settings: { enabled: boolean; domain?: string; tls_mode?: string };
    state: string;
    tokens: { id: string; name: string; scope: string }[];
    created_token: string;
};

export default function BuiltinRegistry({ settings, state, tokens, created_token }: Props) {
    const t = useT();
    const can = useCan();
    const { status } = usePage<SharedProps & { status?: string | null }>().props;
    const [copied, setCopied] = useState(false);

    const form = useForm({
        enabled: settings.enabled,
        domain: settings.domain ?? '',
        tls_mode: settings.tls_mode ?? 'auto',
    });

    const tokenForm = useForm({
        name: '',
        scope: 'push',
    });

    function save(e: FormEvent) {
        e.preventDefault();
        form.put('/registry/builtin');
    }

    function createToken(e: FormEvent) {
        e.preventDefault();
        tokenForm.post('/registry/builtin/tokens', {
            onSuccess: () => tokenForm.reset(),
        });
    }

    function copySecret() {
        if (!created_token) return;
        void navigator.clipboard.writeText(created_token);
        setCopied(true);
        setTimeout(() => setCopied(false), 2000);
    }

    return (
        <div className="space-y-6">
            <Head title="Built-in registry" />
            <PageHeader
                crumbs={
                    <nav className="flex items-center gap-1.5 text-xs text-muted">
                        <Link href="/registry" className="hover:text-fg">
                            {t.shell.registry}
                        </Link>
                        <span aria-hidden>/</span>
                        <span className="text-fg">Built-in</span>
                    </nav>
                }
                title="Built-in registry"
            />

            <Panel title="Configuration">
                <form onSubmit={save} className="max-w-lg space-y-4 p-5">
                    <div className="flex items-center gap-3 text-sm">
                        <span className="text-muted">Status:</span>
                        <Badge tone={state === 'running' ? 'accent' : 'muted'}>{state}</Badge>
                    </div>
                    <label className="flex items-center gap-2 text-sm">
                        <input
                            type="checkbox"
                            disabled={!can.admin}
                            checked={form.data.enabled}
                            onChange={(e) => form.setData('enabled', e.target.checked)}
                        />
                        <span>Enable built-in Docker registry</span>
                    </label>
                    <Field
                        label="Registry domain"
                        name="domain"
                        dir="ltr"
                        placeholder="registry.example.com"
                        disabled={!can.admin}
                        value={form.data.domain}
                        onChange={(e) => form.setData('domain', e.target.value)}
                    />
                    {(form.errors.domain ?? form.errors.tls_mode) && (
                        <ErrorNote>{form.errors.domain ?? form.errors.tls_mode}</ErrorNote>
                    )}
                    {status === 'registry-updated' && <p className="text-xs text-accent">{t.common.saved}</p>}
                    {can.admin && (
                        <Button type="submit" disabled={form.processing}>
                            {form.processing ? t.common.saving : t.common.save}
                        </Button>
                    )}
                </form>
            </Panel>

            {created_token && (
                <Panel title="New registry token">
                    <div className="space-y-3 p-4">
                        <p className="text-xs text-muted">Copy this token now; it will not be shown again.</p>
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

            <Panel title="Access tokens">
                <form
                    onSubmit={createToken}
                    className="flex max-w-xl flex-wrap items-end gap-3 border-b border-line p-4"
                >
                    <div className="min-w-[12rem] flex-1">
                        <Field
                            label={t.common.name}
                            name="name"
                            required
                            placeholder="ci-push"
                            value={tokenForm.data.name}
                            onChange={(e) => tokenForm.setData('name', e.target.value)}
                        />
                    </div>
                    <label className="block space-y-1 text-xs text-muted">
                        <span>Scope</span>
                        <select
                            value={tokenForm.data.scope}
                            onChange={(e) => tokenForm.setData('scope', e.target.value)}
                            className="block h-9 border border-line bg-bg px-3 text-sm text-fg"
                        >
                            <option value="push">Push & pull</option>
                            <option value="pull">Pull only</option>
                        </select>
                    </label>
                    <Button type="submit" disabled={tokenForm.processing}>
                        Create token
                    </Button>
                    {tokenForm.errors.name && (
                        <div className="w-full">
                            <ErrorNote>{tokenForm.errors.name}</ErrorNote>
                        </div>
                    )}
                </form>

                {tokens.length === 0 ? (
                    <Empty title="No registry tokens" />
                ) : (
                    <ul className="divide-y divide-line">
                        {tokens.map((tok) => (
                            <li key={tok.id} className="flex items-center justify-between gap-3 px-4 py-3 text-sm">
                                <span>{tok.name}</span>
                                <div className="flex items-center gap-3">
                                    <Badge tone="muted">{tok.scope}</Badge>
                                    {can.remove && (
                                        <ConfirmButton
                                            label={t.common.remove}
                                            confirm={t.common.yesRemove}
                                            onConfirm={() => router.delete(`/registry/builtin/tokens/${tok.id}`)}
                                        />
                                    )}
                                </div>
                            </li>
                        ))}
                    </ul>
                )}
            </Panel>
        </div>
    );
}

BuiltinRegistry.layout = (page: ReactNode) => <AppLayout>{page}</AppLayout>;

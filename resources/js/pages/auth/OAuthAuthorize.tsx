import { Head, usePage } from '@inertiajs/react';
import { useState } from 'react';

import { AuthCard, Button, ErrorNote } from '@legacy/components/ui';
import { useT } from '@legacy/lib/i18n';

import { postJSON } from '@/lib/passkeys';
import type { SharedProps } from '@/types';

type OAuthRequest = {
    response_type: string;
    client_id: string;
    redirect_uri: string;
    state: string;
    scope: string;
    code_challenge: string;
    code_challenge_method: string;
    resource: string;
};

type ClientInfo = {
    client_name: string;
    client_id: string;
    verified: boolean;
    redirect_host: string;
    scope: 'read' | 'write';
    role: string;
};

type Props = {
    problem: string;
    request: OAuthRequest;
    client: ClientInfo | null;
};

export default function OAuthAuthorize({ problem, request, client }: Props) {
    const { name, auth } = usePage<SharedProps>().props;
    const t = useT();
    const [readOnly, setReadOnly] = useState(false);
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState<string | null>(null);

    if (problem || !client) {
        const message = (problem && t.mcp.errors[problem as keyof typeof t.mcp.errors]) || t.mcp.errors.invalid;

        return (
            <>
                <Head title={t.mcp.badTitle} />
                <AuthCard product={name} title={t.mcp.badTitle} subtitle={t.mcp.consentSubtitle}>
                    <p className="text-sm text-muted">{message}</p>
                </AuthCard>
            </>
        );
    }

    async function respond(approve: boolean) {
        setError(null);
        setBusy(true);
        try {
            const { redirect } = await postJSON<{ redirect: string }>('/oauth/authorize', {
                ...request,
                approve,
                read_only: readOnly,
            });
            window.location.assign(redirect);
        } catch (err) {
            setError(err instanceof Error ? err.message : String(err));
            setBusy(false);
        }
    }

    const readOnlyAsked = client.scope === 'read';

    return (
        <>
            <Head title={t.mcp.consentTitle} />
            <AuthCard product={name} title={t.mcp.consentTitle} subtitle={t.mcp.consentSubtitle}>
                <dl className="space-y-3 text-sm">
                    <div>
                        <dt className="text-xs text-muted">{t.mcp.application}</dt>
                        <dd className="[overflow-wrap:anywhere] text-accent">{client.client_name}</dd>
                        <dd className="text-xs text-muted">{client.verified ? t.mcp.verified : t.mcp.unverified}</dd>
                    </div>
                    <div>
                        <dt className="text-xs text-muted">{t.mcp.returnsTo}</dt>
                        <dd className="[overflow-wrap:anywhere]" dir="ltr">
                            {client.redirect_host}
                        </dd>
                    </div>
                    <div>
                        <dt className="text-xs text-muted">{t.mcp.account}</dt>
                        <dd className="[overflow-wrap:anywhere]" dir="ltr">
                            {auth.user?.email}
                        </dd>
                    </div>
                </dl>

                <fieldset className="mt-5 space-y-2">
                    <legend className="mb-2 text-xs text-muted">{t.mcp.access}</legend>
                    {readOnlyAsked ? (
                        <p className="text-sm">
                            {t.mcp.readOnly} <span className="text-xs text-muted">— {t.mcp.readOnlyAsked}</span>
                        </p>
                    ) : (
                        <>
                            <Choice
                                checked={!readOnly}
                                onChange={() => setReadOnly(false)}
                                label={t.mcp.full(client.role)}
                                hint={t.mcp.fullHint}
                            />
                            <Choice
                                checked={readOnly}
                                onChange={() => setReadOnly(true)}
                                label={t.mcp.readOnly}
                                hint={t.mcp.readOnlyHint}
                            />
                        </>
                    )}
                </fieldset>

                <p className="mt-5 mb-5 text-xs text-muted">{t.mcp.check}</p>
                {error && <ErrorNote>{error}</ErrorNote>}
                <div className="mt-4 flex gap-3">
                    <Button type="button" className="flex-1" disabled={busy} onClick={() => respond(true)}>
                        {busy ? t.mcp.approving : t.mcp.approve}
                    </Button>
                    <Button type="button" variant="ghost" disabled={busy} onClick={() => respond(false)}>
                        {t.mcp.deny}
                    </Button>
                </div>
            </AuthCard>
        </>
    );
}

function Choice(props: { checked: boolean; onChange: () => void; label: string; hint: string }) {
    return (
        <label className="flex cursor-pointer gap-3 border border-line p-3 has-[:checked]:border-accent">
            <input
                type="radio"
                name="access"
                className="mt-1 accent-[var(--color-accent)]"
                checked={props.checked}
                onChange={props.onChange}
            />
            <span>
                <span className="block text-sm">{props.label}</span>
                <span className="block text-xs text-muted">{props.hint}</span>
            </span>
        </label>
    );
}

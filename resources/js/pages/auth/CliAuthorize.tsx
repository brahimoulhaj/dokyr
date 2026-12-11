import { Head, usePage } from '@inertiajs/react';
import { useState } from 'react';

import { AuthCard, Button, ErrorNote } from '@legacy/components/ui';
import { useT } from '@legacy/lib/i18n';

import { postJSON } from '@/lib/passkeys';
import type { SharedProps } from '@/types';

type Props = {
    valid: boolean;
    port: number;
    state: string;
    challenge: string;
    device: string;
    code: string;
};

export default function CliAuthorize({ valid, port, state, challenge, device, code }: Props) {
    const { name, auth } = usePage<SharedProps>().props;
    const t = useT();
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState<string | null>(null);

    if (!valid) {
        return (
            <>
                <Head title={t.cli.badTitle} />
                <AuthCard product={name} title={t.cli.badTitle} subtitle={t.cli.badSubtitle}>
                    <p className="text-sm text-muted">{t.cli.badBody}</p>
                </AuthCard>
            </>
        );
    }

    async function approve() {
        setError(null);
        setBusy(true);
        try {
            const { redirect } = await postJSON<{ redirect: string }>('/cli/authorize', {
                port,
                state,
                challenge,
                device,
            });
            window.location.assign(redirect);
        } catch (err) {
            setError(err instanceof Error ? err.message : String(err));
            setBusy(false);
        }
    }

    function deny() {
        const back = new URLSearchParams({ error: 'access_denied', state });
        window.location.assign(`http://127.0.0.1:${port}/callback?${back}`);
    }

    return (
        <>
            <Head title={t.cli.title} />
            <AuthCard product={name} title={t.cli.title} subtitle={t.cli.subtitle}>
                <dl className="space-y-3 text-sm">
                    <div>
                        <dt className="text-xs text-muted">{t.cli.device}</dt>
                        <dd className="[overflow-wrap:anywhere]" dir="ltr">
                            {device || '—'}
                        </dd>
                    </div>
                    {code && (
                        <div>
                            <dt className="text-xs text-muted">{t.cli.code}</dt>
                            <dd className="font-pixel text-lg tracking-widest text-accent" dir="ltr">
                                {code.slice(0, 16)}
                            </dd>
                        </div>
                    )}
                    <div>
                        <dt className="text-xs text-muted">{t.cli.account}</dt>
                        <dd className="[overflow-wrap:anywhere]" dir="ltr">
                            {auth.user?.email}
                        </dd>
                    </div>
                </dl>
                <p className="mt-5 text-xs text-muted">{t.cli.checkCode}</p>
                <p className="mt-2 mb-5 text-xs text-muted">{t.cli.grants}</p>
                {error && <ErrorNote>{error}</ErrorNote>}
                <div className="mt-4 flex gap-3">
                    <Button type="button" className="flex-1" disabled={busy} onClick={approve}>
                        {busy ? t.cli.approving : t.cli.approve}
                    </Button>
                    <Button type="button" variant="ghost" disabled={busy} onClick={deny}>
                        {t.cli.deny}
                    </Button>
                </div>
            </AuthCard>
        </>
    );
}

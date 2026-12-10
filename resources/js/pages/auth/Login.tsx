import { Head, router, useForm, usePage } from '@inertiajs/react';
import { Fingerprint } from '@phosphor-icons/react';
import { type FormEvent, useState } from 'react';

import { AuthCard, Button, ErrorNote, Field } from '@legacy/components/ui';
import { useT } from '@legacy/lib/i18n';

import { loginWithPasskey, passkeysSupported } from '@/lib/passkeys';
import type { SharedProps } from '@/types';

type Props = {
    passkeys?: boolean;
};

export default function Login({ passkeys = false }: Props) {
    const { name } = usePage<SharedProps>().props;
    const t = useT();
    const form = useForm({ email: '', password: '' });
    const [passkeyBusy, setPasskeyBusy] = useState(false);
    const [passkeyError, setPasskeyError] = useState<string | null>(null);
    const supported = passkeysSupported();

    function submit(e: FormEvent) {
        e.preventDefault();
        setPasskeyError(null);
        form.post('/login', { onFinish: () => form.reset('password') });
    }

    async function signInWithPasskey() {
        setPasskeyError(null);
        setPasskeyBusy(true);
        try {
            const { redirect } = await loginWithPasskey();
            router.visit(redirect);
        } catch (err) {
            if (err instanceof DOMException && err.name === 'NotAllowedError') {
                setPasskeyError(t.security.cancelled);
            } else {
                setPasskeyError(err instanceof Error ? err.message : String(err));
            }
        } finally {
            setPasskeyBusy(false);
        }
    }

    const error = form.errors.email ?? form.errors.password;

    return (
        <>
            <Head title={t.auth.signIn} />
            <AuthCard product={name} title={t.auth.signIn} subtitle={t.auth.signInSubtitle}>
                <form onSubmit={submit} className="space-y-4">
                    <Field
                        label={t.common.email}
                        name="email"
                        type="email"
                        dir="ltr"
                        autoComplete="username"
                        required
                        autoFocus
                        value={form.data.email}
                        onChange={(e) => form.setData('email', e.target.value)}
                    />
                    <Field
                        label={t.common.password}
                        name="password"
                        dir="ltr"
                        type="password"
                        autoComplete="current-password"
                        required
                        value={form.data.password}
                        onChange={(e) => form.setData('password', e.target.value)}
                    />
                    {error && <ErrorNote>{error}</ErrorNote>}
                    <Button type="submit" className="w-full" disabled={form.processing || passkeyBusy}>
                        {form.processing ? t.auth.signingIn : t.auth.signIn}
                    </Button>
                </form>
                {passkeys && (
                    <div className="mt-4 space-y-2 border-t border-line pt-4">
                        <Button
                            type="button"
                            variant="ghost"
                            className="w-full justify-center gap-2"
                            disabled={form.processing || passkeyBusy || !supported}
                            onClick={signInWithPasskey}
                        >
                            <Fingerprint size={16} />
                            {passkeyBusy ? t.auth.signingIn : t.security.signInPasskey}
                        </Button>
                        <p className="text-center text-xs text-muted">
                            {supported ? t.security.enrollHint : t.security.unsupported}
                        </p>
                    </div>
                )}
                {passkeyError && (
                    <div className="mt-3">
                        <ErrorNote>{passkeyError}</ErrorNote>
                    </div>
                )}
            </AuthCard>
        </>
    );
}

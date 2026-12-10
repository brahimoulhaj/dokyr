import { Head, router, useForm, usePage } from '@inertiajs/react';
import { Fingerprint, GithubLogo } from '@phosphor-icons/react';
import { type FormEvent, useState } from 'react';

import { AuthCard, Button, ErrorNote, Field } from '@legacy/components/ui';
import { useT } from '@legacy/lib/i18n';

import { loginWithPasskey, passkeysSupported, postJSON } from '@/lib/passkeys';
import type { SharedProps } from '@/types';

type Props = {
    passkeys?: boolean;
    github?: boolean;
    auth_error?: string;
};

export default function Login({ passkeys = false, github = false, auth_error = '' }: Props) {
    const { name } = usePage<SharedProps>().props;
    const t = useT();
    const form = useForm({ email: '', password: '' });
    const [passkeyBusy, setPasskeyBusy] = useState(false);
    const [githubBusy, setGithubBusy] = useState(false);
    const [methodError, setMethodError] = useState<string | null>(null);
    const supported = passkeysSupported();
    const busy = form.processing || passkeyBusy || githubBusy;

    function submit(e: FormEvent) {
        e.preventDefault();
        setMethodError(null);
        form.post('/login', { onFinish: () => form.reset('password') });
    }

    async function signInWithPasskey() {
        setMethodError(null);
        setPasskeyBusy(true);
        try {
            const { redirect } = await loginWithPasskey();
            router.visit(redirect);
        } catch (err) {
            if (err instanceof DOMException && err.name === 'NotAllowedError') {
                setMethodError(t.security.cancelled);
            } else {
                setMethodError(err instanceof Error ? err.message : String(err));
            }
        } finally {
            setPasskeyBusy(false);
        }
    }

    async function signInWithGitHub() {
        setMethodError(null);
        setGithubBusy(true);
        try {
            const { url } = await postJSON<{ url: string }>('/api/auth/github/start', {});
            window.location.assign(url);
        } catch (err) {
            setMethodError(err instanceof Error ? err.message : String(err));
            setGithubBusy(false);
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
                    <Button type="submit" className="w-full" disabled={busy}>
                        {form.processing ? t.auth.signingIn : t.auth.signIn}
                    </Button>
                </form>
                {(passkeys || github) && (
                    <div className="mt-4 space-y-2 border-t border-line pt-4">
                        {passkeys && (
                            <Button
                                type="button"
                                variant="ghost"
                                className="w-full justify-center gap-2"
                                disabled={busy || !supported}
                                onClick={signInWithPasskey}
                            >
                                <Fingerprint size={16} />
                                {passkeyBusy ? t.auth.signingIn : t.security.signInPasskey}
                            </Button>
                        )}
                        {github && (
                            <Button
                                type="button"
                                variant="ghost"
                                className="w-full justify-center gap-2"
                                disabled={busy}
                                onClick={signInWithGitHub}
                            >
                                <GithubLogo size={16} />
                                {t.security.signInGitHub}
                            </Button>
                        )}
                        {passkeys && (
                            <p className="text-center text-xs text-muted">
                                {supported ? t.security.enrollHint : t.security.unsupported}
                            </p>
                        )}
                    </div>
                )}
                {methodError && (
                    <div className="mt-3">
                        <ErrorNote>{methodError}</ErrorNote>
                    </div>
                )}
                {auth_error && (
                    <div className="mt-3">
                        <ErrorNote>{t.security.githubError}</ErrorNote>
                    </div>
                )}
            </AuthCard>
        </>
    );
}

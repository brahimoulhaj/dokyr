import { Head, useForm, usePage } from '@inertiajs/react';
import type { FormEvent } from 'react';

import { AuthCard, Button, ErrorNote, Field } from '@legacy/components/ui';
import { useT } from '@legacy/lib/i18n';

import type { SharedProps } from '@/types';

export default function Login() {
    const { name } = usePage<SharedProps>().props;
    const t = useT();
    const form = useForm({ email: '', password: '' });

    function submit(e: FormEvent) {
        e.preventDefault();
        form.post('/login', { onFinish: () => form.reset('password') });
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
                    <Button type="submit" className="w-full" disabled={form.processing}>
                        {form.processing ? t.auth.signingIn : t.auth.signIn}
                    </Button>
                </form>
            </AuthCard>
        </>
    );
}

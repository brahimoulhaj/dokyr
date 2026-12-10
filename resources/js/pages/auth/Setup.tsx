import { Head, useForm, usePage } from '@inertiajs/react';
import { type FormEvent, useState } from 'react';

import { AuthCard, Button, ErrorNote, Field } from '@legacy/components/ui';
import { useT } from '@legacy/lib/i18n';

import type { SharedProps } from '@/types';

type Props = {
    token: string;
    slug: string;
    weak_passwords: boolean;
};

export default function Setup({ token, slug, weak_passwords }: Props) {
    const { name } = usePage<SharedProps>().props;
    const t = useT();
    const form = useForm({ token, email: '', password: '' });
    const [confirm, setConfirm] = useState('');
    const [mismatch, setMismatch] = useState(false);

    function submit(e: FormEvent) {
        e.preventDefault();
        const differs = form.data.password !== confirm;
        setMismatch(differs);
        if (differs) return;

        form.post('/setup', {
            onFinish: () => {
                form.reset('password');
                setConfirm('');
            },
        });
    }

    if (!token) {
        return (
            <>
                <Head title={t.auth.setupNeeded} />
                <AuthCard product={name} title={t.auth.setupNeeded} subtitle={t.auth.noOwnerYet}>
                    <p className="text-sm text-muted">{t.auth.setupNeededBody}</p>
                    <pre
                        dir="ltr"
                        className="mt-3 overflow-x-auto border border-line bg-bg px-3 py-2 text-xs text-accent"
                    >
                        {slug} setup-token
                    </pre>
                </AuthCard>
            </>
        );
    }

    const error = form.errors.token ?? form.errors.email ?? form.errors.password;

    return (
        <>
            <Head title={t.auth.createOwnerTitle} />
            <AuthCard product={name} title={t.auth.createOwnerTitle} subtitle={t.auth.createOwnerSubtitle}>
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
                        type="password"
                        dir="ltr"
                        autoComplete="new-password"
                        required
                        minLength={weak_passwords ? 1 : 8}
                        hint={weak_passwords ? undefined : t.auth.passwordHint}
                        value={form.data.password}
                        onChange={(e) => form.setData('password', e.target.value)}
                    />
                    <Field
                        label={t.auth.confirmPassword}
                        name="confirm"
                        type="password"
                        dir="ltr"
                        autoComplete="new-password"
                        required
                        value={confirm}
                        onChange={(e) => setConfirm(e.target.value)}
                    />
                    {mismatch && <ErrorNote>{t.auth.mismatch}</ErrorNote>}
                    {!mismatch && error && <ErrorNote>{error}</ErrorNote>}
                    <Button type="submit" className="w-full" disabled={form.processing}>
                        {form.processing ? t.common.creating : t.auth.createOwner}
                    </Button>
                </form>
            </AuthCard>
        </>
    );
}

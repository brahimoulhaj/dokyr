import { Head, useForm, usePage } from '@inertiajs/react';
import { type FormEvent, useState } from 'react';

import { AuthCard, Button, ErrorNote, Field } from '@legacy/components/ui';
import { useT } from '@legacy/lib/i18n';

import type { Role, SharedProps } from '@/types';

type Props = {
    token: string;
    invite: { email: string; role: Role } | null;
    weak_passwords: boolean;
};

export default function Invite({ token, invite, weak_passwords }: Props) {
    const { name } = usePage<SharedProps>().props;
    const t = useT();
    const form = useForm({ token, password: '' });
    const [confirm, setConfirm] = useState('');
    const [mismatch, setMismatch] = useState(false);

    function submit(e: FormEvent) {
        e.preventDefault();
        const differs = form.data.password !== confirm;
        setMismatch(differs);
        if (differs) return;

        form.post('/invite', {
            onFinish: () => {
                form.reset('password');
                setConfirm('');
            },
        });
    }

    if (!invite) {
        return (
            <>
                <Head title={t.users.badInviteTitle} />
                <AuthCard product={name} title={t.users.badInviteTitle} subtitle={t.users.badInviteSubtitle}>
                    <p className="text-sm text-muted">{t.users.badInviteBody}</p>
                </AuthCard>
            </>
        );
    }

    const error = form.errors.token ?? form.errors.password;

    return (
        <>
            <Head title={t.users.joinTitle} />
            <AuthCard
                product={name}
                title={t.users.joinTitle}
                subtitle={t.users.joinSubtitle(t.users.roles[invite.role] ?? invite.role)}
            >
                <form onSubmit={submit} className="space-y-4">
                    <Field
                        label={t.common.email}
                        name="email"
                        type="email"
                        dir="ltr"
                        autoComplete="username"
                        readOnly
                        value={invite.email}
                    />
                    <Field
                        label={t.common.password}
                        name="password"
                        type="password"
                        dir="ltr"
                        autoComplete="new-password"
                        required
                        autoFocus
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
                        {form.processing ? t.common.creating : t.users.join}
                    </Button>
                </form>
            </AuthCard>
        </>
    );
}

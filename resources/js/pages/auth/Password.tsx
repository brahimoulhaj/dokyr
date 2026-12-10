import { Head, useForm, usePage } from '@inertiajs/react';
import type { FormEvent, ReactNode } from 'react';

import { Button, ErrorNote, Field, PageHeader, Panel } from '@legacy/components/ui';
import { useT } from '@legacy/lib/i18n';

import AppLayout from '@/layouts/AppLayout';
import type { SharedProps } from '@/types';

type Props = {
    weak_passwords: boolean;
};

export default function Password({ weak_passwords }: Props) {
    const { status } = usePage<SharedProps & { status?: string | null }>().props;
    const t = useT();
    const form = useForm({
        current_password: '',
        password: '',
        password_confirmation: '',
    });

    function submit(e: FormEvent) {
        e.preventDefault();
        form.put('/password', {
            preserveScroll: true,
            onSuccess: () => form.reset(),
            onError: () => form.reset('current_password', 'password', 'password_confirmation'),
        });
    }

    const error = form.errors.current_password ?? form.errors.password ?? form.errors.password_confirmation;

    return (
        <div className="max-w-lg space-y-6">
            <Head title={t.common.password} />
            <PageHeader title={t.common.password} />
            <Panel>
                <form onSubmit={submit} className="space-y-4 p-5">
                    <Field
                        label={t.security.currentPassword}
                        name="current_password"
                        type="password"
                        dir="ltr"
                        autoComplete="current-password"
                        required
                        value={form.data.current_password}
                        onChange={(e) => form.setData('current_password', e.target.value)}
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
                        name="password_confirmation"
                        type="password"
                        dir="ltr"
                        autoComplete="new-password"
                        required
                        value={form.data.password_confirmation}
                        onChange={(e) => form.setData('password_confirmation', e.target.value)}
                    />
                    {error && <ErrorNote>{error}</ErrorNote>}
                    {status === 'password-updated' && <p className="text-xs text-accent">{t.common.saved}</p>}
                    <Button type="submit" disabled={form.processing}>
                        {form.processing ? t.common.saving : t.common.save}
                    </Button>
                </form>
            </Panel>
        </div>
    );
}

Password.layout = (page: ReactNode) => <AppLayout>{page}</AppLayout>;

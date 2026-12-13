import { Head, router, useForm } from '@inertiajs/react';
import { type FormEvent, type ReactNode, useState } from 'react';

import { Badge, Button, ConfirmButton, Empty, ErrorNote, Field, PageHeader, Panel } from '@/components/ui';
import { timeAgo } from '@/lib/format';
import { useT } from '@/lib/i18n';

import { PasswordConfirmDialog } from '@/components/password-confirm-dialog';
import { postJSON, unlockHostWithPasskey } from '@/lib/passkeys';
import AppLayout from '@/layouts/AppLayout';

type LastRun = {
    id: string;
    source: string;
    actor: string;
    started_at: string;
    finished_at: string | null;
    exit_code: number;
    error: string;
};

type CronJobItem = {
    id: string;
    name: string;
    schedule: string;
    command: string;
    user: string;
    enabled: boolean;
    next_run: string | null;
    last_run: LastRun | null;
    created_at: string;
};

type Props = {
    jobs: CronJobItem[];
    passkey: boolean;
};

const needsUnlock = (message?: string) => !!message?.startsWith('confirm your password');

export default function CronJobs({ jobs, passkey }: Props) {
    const t = useT();
    const [showForm, setShowForm] = useState(false);
    const [deleting, setDeleting] = useState<string | null>(null);
    const [retry, setRetry] = useState<(() => void) | null>(null);

    const form = useForm({
        name: '',
        schedule: '0 3 * * *',
        command: '',
        user: 'root',
        enabled: true,
    });

    function submit(e?: FormEvent) {
        e?.preventDefault();
        form.post('/cron', {
            onSuccess: () => {
                form.reset();
                setShowForm(false);
            },
            onError: (errors) => {
                if (needsUnlock(errors.command)) {
                    form.clearErrors();
                    setRetry(() => submit);
                }
            },
        });
    }

    function toggleEnabled(job: CronJobItem) {
        router.patch(
            `/cron/${job.id}`,
            {
                name: job.name,
                schedule: job.schedule,
                command: job.command,
                user: job.user,
                enabled: !job.enabled,
            },
            { onError: (errors) => needsUnlock(errors.command) && setRetry(() => () => toggleEnabled(job)) },
        );
    }

    function remove(id: string) {
        setDeleting(id);
        router.delete(`/cron/${id}`, {
            onFinish: () => setDeleting(null),
        });
    }

    const error = form.errors.name ?? form.errors.schedule ?? form.errors.command ?? form.errors.user;

    return (
        <div className="space-y-6">
            <Head title="Cron jobs" />
            <PageHeader
                title="Cron jobs"
                actions={<Button onClick={() => setShowForm((v) => !v)}>New cron job</Button>}
            />

            {showForm && (
                <Panel title="New cron job">
                    <form onSubmit={submit} className="max-w-xl space-y-4 p-5">
                        <div className="grid gap-4 sm:grid-cols-2">
                            <Field
                                label={t.common.name}
                                name="name"
                                maxLength={80}
                                value={form.data.name}
                                onChange={(e) => form.setData('name', e.target.value)}
                                placeholder="Nightly cleanup"
                            />
                            <Field
                                label="Schedule (UTC cron)"
                                name="schedule"
                                dir="ltr"
                                required
                                value={form.data.schedule}
                                onChange={(e) => form.setData('schedule', e.target.value)}
                                placeholder="0 3 * * *"
                            />
                        </div>
                        <div className="grid gap-4 sm:grid-cols-3">
                            <div className="sm:col-span-2">
                                <Field
                                    label="Command"
                                    name="command"
                                    dir="ltr"
                                    required
                                    value={form.data.command}
                                    onChange={(e) => form.setData('command', e.target.value)}
                                    placeholder="echo hello"
                                />
                            </div>
                            <Field
                                label="Run as user"
                                name="user"
                                dir="ltr"
                                value={form.data.user}
                                onChange={(e) => form.setData('user', e.target.value)}
                                placeholder="root"
                            />
                        </div>
                        {error && <ErrorNote>{error}</ErrorNote>}
                        <div className="flex gap-2">
                            <Button type="submit" disabled={form.processing}>
                                {form.processing ? t.common.saving : t.common.save}
                            </Button>
                            <Button type="button" variant="ghost" onClick={() => setShowForm(false)}>
                                {t.common.cancel}
                            </Button>
                        </div>
                    </form>
                </Panel>
            )}

            {retry && (
                <PasswordConfirmDialog
                    action={{
                        title: t.shell.hostTerminal,
                        confirm: t.shell.openTerminal,
                        onConfirm: (password) => postJSON('/host-terminal/unlock', { password }),
                        onPasskey: passkey ? unlockHostWithPasskey : undefined,
                    }}
                    onClose={() => setRetry(null)}
                    onComplete={() => {
                        const again = retry;
                        setRetry(null);
                        again();
                    }}
                />
            )}

            <Panel title="Scheduled jobs">
                {jobs.length === 0 ? (
                    <Empty title="No cron jobs configured" />
                ) : (
                    <ul className="divide-y divide-line">
                        {jobs.map((job) => (
                            <li
                                key={job.id}
                                className="flex flex-wrap items-center justify-between gap-3 px-4 py-3 text-sm"
                            >
                                <div className="min-w-0 flex-1 space-y-1">
                                    <div className="flex flex-wrap items-center gap-2">
                                        <span className="font-medium">{job.name || job.command}</span>
                                        <Badge tone={job.enabled ? 'accent' : 'muted'}>
                                            {job.enabled ? 'Enabled' : 'Paused'}
                                        </Badge>
                                        <Badge tone="muted">{job.schedule}</Badge>
                                        <span className="text-xs text-muted">as {job.user}</span>
                                    </div>
                                    <p dir="ltr" className="truncate font-mono text-xs text-muted">
                                        {job.command}
                                    </p>
                                    {job.last_run && (
                                        <p className="text-xs text-muted">
                                            Last run {timeAgo(job.last_run.started_at)} · exit {job.last_run.exit_code}
                                            {job.last_run.error ? ` (${job.last_run.error})` : ''}
                                        </p>
                                    )}
                                </div>
                                <div className="flex items-center gap-2">
                                    <Button variant="ghost" onClick={() => toggleEnabled(job)}>
                                        {job.enabled ? 'Pause' : 'Enable'}
                                    </Button>
                                    <ConfirmButton
                                        label={t.common.remove}
                                        confirm={t.common.yesRemove}
                                        pending={deleting === job.id}
                                        onConfirm={() => remove(job.id)}
                                    />
                                </div>
                            </li>
                        ))}
                    </ul>
                )}
            </Panel>
        </div>
    );
}

CronJobs.layout = (page: ReactNode) => <AppLayout>{page}</AppLayout>;

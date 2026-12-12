import { router, useForm } from '@inertiajs/react';
import { useState, type FormEvent } from 'react';

import { Button, CheckOption, ConfirmButton, ErrorNote, Field, Panel } from '@/components/ui';
import { useT } from '@/lib/i18n';

import type { MailRelay } from './ServerTypes';

// Providers whose SMTP relay most people use; "other" is any SMTP server.
const relayProviders = [
    { id: 'brevo', label: 'Brevo', host: 'smtp-relay.brevo.com', port: 587 },
    { id: 'ses', label: 'Amazon SES', host: 'email-smtp.eu-west-1.amazonaws.com', port: 587 },
    { id: 'mailgun', label: 'Mailgun', host: 'smtp.mailgun.org', port: 587 },
    { id: 'other', label: '', host: '', port: 587 },
] as const;

export default function RelayPanel({ relay, canEdit }: { relay?: MailRelay; canEdit: boolean }) {
    const t = useT();
    const tm = t.mail;
    const [editing, setEditing] = useState(false);
    return (
        <Panel
            title={tm.relay}
            actions={
                canEdit &&
                !editing && (
                    <Button type="button" variant="ghost" className="h-7 px-2 text-xs" onClick={() => setEditing(true)}>
                        {relay ? t.common.edit : tm.relaySet}
                    </Button>
                )
            }
        >
            {editing ? (
                <RelayForm relay={relay} onDone={() => setEditing(false)} />
            ) : (
                <div className="space-y-2 p-4 text-sm">
                    <p className="text-xs text-muted">{tm.relayHint}</p>
                    {relay ? (
                        <p>
                            {tm.relayVia}{' '}
                            <code dir="ltr">
                                {relay.host}:{relay.port}
                            </code>
                            {relay.username && (
                                <span className="text-muted">
                                    {' '}
                                    · <span dir="ltr">{relay.username}</span>
                                </span>
                            )}
                        </p>
                    ) : (
                        <p className="text-muted">{tm.relayNone}</p>
                    )}
                    {relay && <p className="text-xs text-muted">{tm.relaySpf}</p>}
                </div>
            )}
        </Panel>
    );
}

function RelayForm({ relay, onDone }: { relay?: MailRelay; onDone: () => void }) {
    const t = useT();
    const tm = t.mail;
    const known = relayProviders.find((p) => p.host && relay?.host === p.host);
    const [provider, setProvider] = useState<string>(relay ? (known?.id ?? 'other') : 'brevo');
    const [removing, setRemoving] = useState(false);
    const form = useForm({
        host: relay?.host ?? relayProviders[0].host,
        port: String(relay?.port ?? 587),
        tls: relay?.tls ?? false,
        username: relay?.username ?? '',
        password: '',
    });
    const errors = Object.values(form.errors);

    function pick(id: string) {
        setProvider(id);
        const p = relayProviders.find((x) => x.id === id);
        if (p && p.host) {
            form.setData((data) => ({ ...data, host: p.host, port: String(p.port), tls: false }));
        }
    }

    function submit(e: FormEvent) {
        e.preventDefault();
        form.transform((data) => ({
            host: data.host.trim(),
            port: Number(data.port) || 587,
            tls: data.tls,
            username: data.username.trim(),
            password: data.password,
        }));
        form.put('/mail/relay', { preserveScroll: true, onSuccess: onDone });
    }

    function remove() {
        setRemoving(true);
        router.delete('/mail/relay', { preserveScroll: true, onSuccess: onDone, onFinish: () => setRemoving(false) });
    }

    const keep = !!relay?.has_password && form.data.username.trim() === (relay?.username ?? '');
    return (
        <form onSubmit={submit} className="space-y-4 p-4">
            <p className="text-xs text-muted">{tm.relayHint}</p>
            <div className="flex flex-wrap gap-2" role="radiogroup" aria-label={tm.relayProvider}>
                {relayProviders.map((p) => (
                    <Button
                        key={p.id}
                        type="button"
                        variant={provider === p.id ? 'primary' : 'ghost'}
                        className="h-8 px-3 text-xs"
                        role="radio"
                        aria-checked={provider === p.id}
                        onClick={() => pick(p.id)}
                    >
                        {p.label || tm.relayOther}
                    </Button>
                ))}
            </div>
            <div className="grid gap-4 sm:grid-cols-[1fr_7rem]">
                <Field
                    name="relay-host"
                    label={tm.relayHost}
                    dir="ltr"
                    required
                    value={form.data.host}
                    onChange={(e) => form.setData('host', e.target.value)}
                    autoComplete="off"
                    spellCheck={false}
                    placeholder="smtp.example.com"
                />
                <Field
                    name="relay-port"
                    label={tm.relayPort}
                    dir="ltr"
                    inputMode="numeric"
                    value={form.data.port}
                    onChange={(e) =>
                        form.setData((data) => ({
                            ...data,
                            port: e.target.value,
                            tls: e.target.value.trim() === '465',
                        }))
                    }
                />
            </div>
            <CheckOption checked={form.data.tls} onChange={(on) => form.setData('tls', on)} label={tm.relayTls} />
            <div className="grid gap-4 sm:grid-cols-2">
                <Field
                    name="relay-username"
                    label={tm.relayUser}
                    dir="ltr"
                    value={form.data.username}
                    onChange={(e) => form.setData('username', e.target.value)}
                    autoComplete="off"
                    spellCheck={false}
                />
                <Field
                    name="relay-password"
                    label={tm.relayPassword}
                    type="password"
                    dir="ltr"
                    value={form.data.password}
                    onChange={(e) => form.setData('password', e.target.value)}
                    autoComplete="new-password"
                    placeholder={keep ? tm.relayPasswordKeep : ''}
                />
            </div>
            {errors.length > 0 && <ErrorNote>{errors[0]}</ErrorNote>}
            <div className="flex flex-wrap gap-2">
                <Button type="submit" disabled={!form.data.host.trim() || form.processing}>
                    {form.processing ? t.common.saving : t.common.save}
                </Button>
                {relay && (
                    <ConfirmButton
                        label={tm.relayRemove}
                        confirm={t.common.yesRemove}
                        pending={removing}
                        onConfirm={remove}
                    />
                )}
                <Button type="button" variant="ghost" onClick={onDone}>
                    {t.common.cancel}
                </Button>
            </div>
        </form>
    );
}

import { Head, Link, router, useForm } from '@inertiajs/react';
import { type FormEvent, type ReactNode, useState } from 'react';

import { Badge, Button, ConfirmButton, Empty, ErrorNote, Field, PageHeader, Panel } from '@/components/ui';
import { timeAgo } from '@/lib/format';
import { useT } from '@/lib/i18n';

import AppLayout from '@/layouts/AppLayout';
import { useCan } from '@/lib/can';
import { type SettingsTab, useSettingsTabLabels, useSettingsTabs } from '@/lib/settings-tabs';

type Props = {
    tab: SettingsTab;
    general: {
        panel_domain: string;
        acme_email: string;
        update_auto: boolean;
    };
    builds: {
        cpus: number;
        memory_mb: number;
        concurrent: number;
    };
    passkeys: Array<{ id: string; name: string; last_used_at: string | null; created_at: string }>;
    github: { login: string; created_at: string } | null;
    users: Array<{ id: string; email: string; role: string; created_at: string }>;
    invites: Array<{ id: string; email: string; role: string; expires_at: string; created_at: string }>;
    created_invite: string;
    orgs: Array<{ id: string; name: string; slug: string; status: string }>;
    s3_connections: Array<{ id: string; name: string; endpoint: string; bucket: string }>;
    channels: Array<{ id: string; name: string; kind: string; last_error: string; created_at: string }>;
    alert_rules: Array<{ id: string; event: string; channel_id: string; enabled: boolean }>;
};

export default function Settings({
    tab,
    general,
    builds,
    passkeys,
    github,
    users,
    invites,
    created_invite,
    orgs,
    s3_connections,
    channels,
    alert_rules,
}: Props) {
    const t = useT();
    const can = useCan();
    const tabs = useSettingsTabs();
    const labels = useSettingsTabLabels();
    const activeTab: SettingsTab = tabs.includes(tab) ? tab : 'general';

    const generalForm = useForm({
        panel_domain: general.panel_domain,
        acme_email: general.acme_email,
        update_auto: general.update_auto,
    });

    const buildsForm = useForm({
        cpus: String(builds.cpus),
        memory_mb: String(builds.memory_mb),
        concurrent: String(builds.concurrent),
    });

    const inviteForm = useForm({
        email: '',
        role: 'maintainer',
    });

    const orgForm = useForm({
        name: '',
        slug: '',
    });

    const channelForm = useForm({
        name: '',
        kind: 'webhook',
        url: '',
    });

    const [removing, setRemoving] = useState<string | null>(null);

    function saveGeneral(e: FormEvent) {
        e.preventDefault();
        generalForm.patch('/settings/general');
    }

    function saveBuilds(e: FormEvent) {
        e.preventDefault();
        buildsForm.transform((data) => ({
            cpus: Number(data.cpus) || 0,
            memory_mb: Number(data.memory_mb) || 0,
            concurrent: Number(data.concurrent) || 0,
        }));
        buildsForm.patch('/settings/builds');
    }

    function submitInvite(e: FormEvent) {
        e.preventDefault();
        inviteForm.post('/settings/users/invite', {
            onSuccess: () => inviteForm.reset(),
        });
    }

    function submitOrg(e: FormEvent) {
        e.preventDefault();
        orgForm.post('/settings/orgs', {
            onSuccess: () => orgForm.reset(),
        });
    }

    function submitChannel(e: FormEvent) {
        e.preventDefault();
        channelForm.post('/settings/notifications/channels', {
            onSuccess: () => channelForm.reset(),
        });
    }

    function deleteResource(path: string, id: string) {
        setRemoving(id);
        router.delete(path, {
            onFinish: () => setRemoving(null),
        });
    }

    return (
        <div className="space-y-6">
            <Head title={t.common.settings} />
            <PageHeader title={t.common.settings} />

            <nav aria-label={t.common.settings} className="flex flex-wrap gap-1 border-b border-line pb-2">
                {tabs.map((item) => (
                    <Link
                        key={item}
                        href={`/settings?tab=${item}`}
                        preserveScroll
                        className={`px-3 py-1.5 text-sm transition-colors ${
                            activeTab === item ? 'bg-accent/10 font-medium text-accent' : 'text-muted hover:text-fg'
                        }`}
                    >
                        {labels[item]}
                    </Link>
                ))}
            </nav>

            {activeTab === 'general' && (
                <div className="space-y-6">
                    <Panel
                        title={t.settings.general}
                        actions={
                            <Link href="/onboarding" className="text-xs text-accent hover:underline">
                                Setup wizard
                            </Link>
                        }
                    >
                        <form onSubmit={saveGeneral} className="max-w-lg space-y-4 p-5">
                            <Field
                                label="Panel domain"
                                name="panel_domain"
                                dir="ltr"
                                placeholder="panel.example.com"
                                disabled={!can.remove}
                                value={generalForm.data.panel_domain}
                                onChange={(e) => generalForm.setData('panel_domain', e.target.value)}
                            />
                            <Field
                                label="ACME certificate email"
                                name="acme_email"
                                type="email"
                                dir="ltr"
                                placeholder="ops@example.com"
                                disabled={!can.remove}
                                value={generalForm.data.acme_email}
                                onChange={(e) => generalForm.setData('acme_email', e.target.value)}
                            />
                            <label className="flex items-center gap-2 text-sm">
                                <input
                                    type="checkbox"
                                    disabled={!can.remove}
                                    checked={generalForm.data.update_auto}
                                    onChange={(e) => generalForm.setData('update_auto', e.target.checked)}
                                />
                                <span>Apply panel updates automatically</span>
                            </label>
                            {can.remove && (
                                <Button type="submit" disabled={generalForm.processing}>
                                    {generalForm.processing ? t.common.saving : t.common.save}
                                </Button>
                            )}
                        </form>
                    </Panel>
                </div>
            )}

            {activeTab === 'security' && (
                <div className="space-y-6">
                    <Panel
                        title="Password and sessions"
                        actions={
                            <Link href="/password" className="text-xs text-accent hover:underline">
                                Change password
                            </Link>
                        }
                    >
                        <div className="flex flex-wrap items-center justify-between gap-4 p-4 text-sm">
                            <p className="text-muted">
                                Changing your password automatically signs out all other browser sessions.
                            </p>
                            <Link href="/tokens" className="text-xs text-accent hover:underline">
                                Manage API tokens
                            </Link>
                        </div>
                    </Panel>

                    <Panel title="Passkeys">
                        {passkeys.length === 0 ? (
                            <Empty title="No passkeys registered for this host" />
                        ) : (
                            <ul className="divide-y divide-line">
                                {passkeys.map((pk) => (
                                    <li key={pk.id} className="flex items-center justify-between px-4 py-3 text-sm">
                                        <div>
                                            <span className="block font-medium">{pk.name}</span>
                                            <span className="text-xs text-muted">
                                                Added {timeAgo(pk.created_at)}
                                                {pk.last_used_at ? ` · Last used ${timeAgo(pk.last_used_at)}` : ''}
                                            </span>
                                        </div>
                                        <ConfirmButton
                                            label={t.common.remove}
                                            confirm={t.common.yesRemove}
                                            pending={removing === pk.id}
                                            onConfirm={() => deleteResource(`/settings/passkeys/${pk.id}`, pk.id)}
                                        />
                                    </li>
                                ))}
                            </ul>
                        )}
                    </Panel>

                    <Panel title="GitHub sign-in">
                        <div className="p-4 text-sm">
                            {github ? (
                                <p>
                                    Linked to <span className="font-mono">@{github.login}</span> (linked{' '}
                                    {timeAgo(github.created_at)})
                                </p>
                            ) : (
                                <p className="text-muted">No GitHub account linked to your user.</p>
                            )}
                        </div>
                    </Panel>
                </div>
            )}

            {activeTab === 'users' && can.manageUsers && (
                <div className="space-y-6">
                    {created_invite && (
                        <Panel title="Invite link created">
                            <div className="p-4">
                                <code dir="ltr" className="block break-all font-mono text-xs">
                                    {created_invite}
                                </code>
                            </div>
                        </Panel>
                    )}

                    <Panel title="Invite user">
                        <form onSubmit={submitInvite} className="flex max-w-xl flex-wrap items-end gap-3 p-4">
                            <div className="min-w-[14rem] flex-1">
                                <Field
                                    label="Email"
                                    name="email"
                                    type="email"
                                    dir="ltr"
                                    required
                                    value={inviteForm.data.email}
                                    onChange={(e) => inviteForm.setData('email', e.target.value)}
                                />
                            </div>
                            <label className="block space-y-1 text-xs text-muted">
                                <span>Role</span>
                                <select
                                    value={inviteForm.data.role}
                                    onChange={(e) => inviteForm.setData('role', e.target.value)}
                                    className="block h-9 border border-line bg-bg px-3 text-sm text-fg"
                                >
                                    <option value="maintainer">Maintainer</option>
                                    <option value="admin">Admin</option>
                                </select>
                            </label>
                            <Button type="submit" disabled={inviteForm.processing}>
                                Send invite
                            </Button>
                            {inviteForm.errors.email && (
                                <div className="w-full">
                                    <ErrorNote>{inviteForm.errors.email}</ErrorNote>
                                </div>
                            )}
                        </form>
                    </Panel>

                    <Panel title="Members">
                        <ul className="divide-y divide-line">
                            {users.map((u) => (
                                <li key={u.id} className="flex items-center justify-between px-4 py-3 text-sm">
                                    <span>{u.email}</span>
                                    <Badge tone="muted">{u.role}</Badge>
                                </li>
                            ))}
                        </ul>
                    </Panel>

                    {invites.length > 0 && (
                        <Panel title="Pending invites">
                            <ul className="divide-y divide-line">
                                {invites.map((inv) => (
                                    <li key={inv.id} className="flex items-center justify-between px-4 py-3 text-sm">
                                        <div>
                                            <span className="block">{inv.email}</span>
                                            <span className="text-xs text-muted">{inv.role}</span>
                                        </div>
                                        <ConfirmButton
                                            label={t.common.remove}
                                            confirm={t.common.yesRemove}
                                            pending={removing === inv.id}
                                            onConfirm={() =>
                                                deleteResource(`/settings/users/invites/${inv.id}`, inv.id)
                                            }
                                        />
                                    </li>
                                ))}
                            </ul>
                        </Panel>
                    )}
                </div>
            )}

            {activeTab === 'teams' && (
                <div className="space-y-6">
                    {can.remove && (
                        <Panel title="Create team">
                            <form onSubmit={submitOrg} className="flex max-w-xl flex-wrap items-end gap-3 p-4">
                                <div className="min-w-[12rem] flex-1">
                                    <Field
                                        label={t.common.name}
                                        name="name"
                                        required
                                        value={orgForm.data.name}
                                        onChange={(e) => orgForm.setData('name', e.target.value)}
                                    />
                                </div>
                                <div className="min-w-[10rem] flex-1">
                                    <Field
                                        label="Slug"
                                        name="slug"
                                        dir="ltr"
                                        required
                                        value={orgForm.data.slug}
                                        onChange={(e) => orgForm.setData('slug', e.target.value)}
                                    />
                                </div>
                                <Button type="submit" disabled={orgForm.processing}>
                                    Create
                                </Button>
                                {(orgForm.errors.name || orgForm.errors.slug) && (
                                    <div className="w-full">
                                        <ErrorNote>{orgForm.errors.name ?? orgForm.errors.slug}</ErrorNote>
                                    </div>
                                )}
                            </form>
                        </Panel>
                    )}

                    <Panel title="Your teams">
                        <ul className="divide-y divide-line">
                            {orgs.map((o) => (
                                <li key={o.id} className="flex items-center justify-between px-4 py-3 text-sm">
                                    <div>
                                        <span className="block font-medium">{o.name}</span>
                                        <span dir="ltr" className="text-xs text-muted">
                                            {o.slug}
                                        </span>
                                    </div>
                                    <Badge tone={o.status === 'active' ? 'accent' : 'warn'}>{o.status}</Badge>
                                </li>
                            ))}
                        </ul>
                    </Panel>
                </div>
            )}

            {activeTab === 'builds' && (
                <Panel title={t.settingsBuilds.title}>
                    <form onSubmit={saveBuilds} className="max-w-lg space-y-4 p-5">
                        <Field
                            label="CPU limit (0 = unlimited)"
                            name="cpus"
                            type="number"
                            step="0.5"
                            min="0"
                            disabled={!can.remove}
                            value={buildsForm.data.cpus}
                            onChange={(e) => buildsForm.setData('cpus', e.target.value)}
                        />
                        <Field
                            label="Memory limit in MB (0 = unlimited)"
                            name="memory_mb"
                            type="number"
                            min="0"
                            disabled={!can.remove}
                            value={buildsForm.data.memory_mb}
                            onChange={(e) => buildsForm.setData('memory_mb', e.target.value)}
                        />
                        <Field
                            label="Concurrent builds"
                            name="concurrent"
                            type="number"
                            disabled={!can.remove}
                            value={buildsForm.data.concurrent}
                            onChange={(e) => buildsForm.setData('concurrent', e.target.value)}
                        />
                        {(buildsForm.errors.cpus ?? buildsForm.errors.memory_mb ?? buildsForm.errors.concurrent) && (
                            <ErrorNote>
                                {buildsForm.errors.cpus ?? buildsForm.errors.memory_mb ?? buildsForm.errors.concurrent}
                            </ErrorNote>
                        )}
                        {can.remove && <Button type="submit">{t.common.save}</Button>}
                    </form>
                </Panel>
            )}

            {activeTab === 'storage' && (
                <Panel
                    title="Storage & backups"
                    actions={
                        <div className="flex gap-3">
                            <Link href="/storage" className="text-xs text-accent hover:underline">
                                {t.shell.storage}
                            </Link>
                            {can.remove && (
                                <Link href="/backups" className="text-xs text-accent hover:underline">
                                    {t.settingsBackup.title}
                                </Link>
                            )}
                        </div>
                    }
                >
                    {s3_connections.length === 0 ? (
                        <Empty title="No S3 connections configured" />
                    ) : (
                        <ul className="divide-y divide-line">
                            {s3_connections.map((c) => (
                                <li key={c.id} className="flex items-center justify-between px-4 py-3 text-sm">
                                    <div>
                                        <span className="block">{c.name}</span>
                                        <span dir="ltr" className="text-xs text-muted">
                                            {c.endpoint}
                                        </span>
                                    </div>
                                    <Badge tone="muted">{c.bucket}</Badge>
                                </li>
                            ))}
                        </ul>
                    )}
                </Panel>
            )}

            {activeTab === 'notifications' && (
                <div className="space-y-6">
                    {can.remove && (
                        <Panel title="Add notification channel">
                            <form onSubmit={submitChannel} className="max-w-lg space-y-4 p-5">
                                <Field
                                    label={t.common.name}
                                    name="name"
                                    required
                                    value={channelForm.data.name}
                                    onChange={(e) => channelForm.setData('name', e.target.value)}
                                />
                                <label className="block space-y-1 text-xs text-muted">
                                    <span>Kind</span>
                                    <select
                                        value={channelForm.data.kind}
                                        onChange={(e) => channelForm.setData('kind', e.target.value)}
                                        className="block h-9 w-full border border-line bg-bg px-3 text-sm text-fg"
                                    >
                                        <option value="webhook">Webhook</option>
                                        <option value="slack">Slack</option>
                                        <option value="discord">Discord</option>
                                    </select>
                                </label>
                                <Field
                                    label="Webhook URL"
                                    name="url"
                                    dir="ltr"
                                    required
                                    placeholder="https://hooks.example.com/..."
                                    value={channelForm.data.url}
                                    onChange={(e) => channelForm.setData('url', e.target.value)}
                                />
                                <Button type="submit" disabled={channelForm.processing}>
                                    {t.common.save}
                                </Button>
                            </form>
                        </Panel>
                    )}

                    <Panel title="Notification channels">
                        {channels.length === 0 ? (
                            <Empty title="No notification channels configured" />
                        ) : (
                            <ul className="divide-y divide-line">
                                {channels.map((ch) => (
                                    <li key={ch.id} className="flex items-center justify-between px-4 py-3 text-sm">
                                        <div>
                                            <span className="block font-medium">{ch.name}</span>
                                            <span className="text-xs text-muted">{ch.kind}</span>
                                        </div>
                                        {can.remove && (
                                            <ConfirmButton
                                                label={t.common.remove}
                                                confirm={t.common.yesRemove}
                                                pending={removing === ch.id}
                                                onConfirm={() =>
                                                    deleteResource(`/settings/notifications/channels/${ch.id}`, ch.id)
                                                }
                                            />
                                        )}
                                    </li>
                                ))}
                            </ul>
                        )}
                    </Panel>

                    {alert_rules.length > 0 && (
                        <Panel title="Alert rules">
                            <ul className="divide-y divide-line">
                                {alert_rules.map((r) => (
                                    <li key={r.id} className="flex items-center justify-between px-4 py-3 text-sm">
                                        <span>{r.event}</span>
                                        <Badge tone={r.enabled ? 'accent' : 'muted'}>
                                            {r.enabled ? 'Enabled' : 'Disabled'}
                                        </Badge>
                                    </li>
                                ))}
                            </ul>
                        </Panel>
                    )}
                </div>
            )}
        </div>
    );
}

Settings.layout = (page: ReactNode) => <AppLayout>{page}</AppLayout>;

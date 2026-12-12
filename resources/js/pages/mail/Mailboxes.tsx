import { useState, type FormEvent } from 'react';

import { Sheet, SheetActions } from '@/components/sheet';
import { Button, ConfirmButton, Empty, ErrorNote, Field, Panel, QueryState } from '@/components/ui';
import { useCan } from '@/lib/can';
import { useT } from '@/lib/i18n';

import {
    reloadDomains,
    sendJson,
    useAction,
    useJson,
    type AppPassword,
    type MailAccount,
    type MailDomain,
} from './api';

export default function Mailboxes({ domain }: { domain: MailDomain }) {
    const tm = useT().mail;
    const can = useCan();
    const accounts = useJson<MailAccount[]>(`/mail/domains/${domain.id}/accounts`);
    const [sheet, setSheet] = useState<'new' | MailAccount | null>(null);
    const [shown, setShown] = useState<MailAccount | null>(null);
    const [smtp, setSmtp] = useState(false);

    function changed() {
        accounts.reload();
        reloadDomains();
    }

    return (
        <Panel
            title={tm.mailboxes}
            actions={
                can.admin && (
                    <div className="flex gap-2">
                        <Button
                            type="button"
                            variant="ghost"
                            className="h-8 px-3 text-xs"
                            onClick={() => setSmtp(true)}
                        >
                            {tm.smtp}
                        </Button>
                        <Button type="button" className="h-8 px-3 text-xs" onClick={() => setSheet('new')}>
                            {tm.addMailbox}
                        </Button>
                    </div>
                )
            }
        >
            {!accounts.data ? (
                <div className="p-4">
                    <QueryState loading={accounts.pending} error={accounts.error} what={tm.what} />
                </div>
            ) : accounts.data.length === 0 ? (
                <Empty title={tm.noMailboxes} />
            ) : (
                <ul className="divide-y divide-line">
                    {accounts.data.map((a) => (
                        <MailboxRow key={a.id} account={a} domain={domain} onEdit={() => setSheet(a)} />
                    ))}
                </ul>
            )}
            <Sheet
                open={sheet !== null}
                onOpenChange={(o) => !o && setSheet(null)}
                title={sheet === 'new' ? tm.addMailboxTitle : tm.edit}
            >
                {sheet !== null && (
                    <MailboxForm
                        domain={domain}
                        account={sheet === 'new' ? undefined : sheet}
                        onChanged={changed}
                        onDone={(made) => {
                            setSheet(null);
                            if (made?.password) setShown(made);
                        }}
                    />
                )}
            </Sheet>
            <Sheet
                open={shown !== null}
                onOpenChange={(o) => !o && setShown(null)}
                title={tm.passwordTitle}
                description={shown ? tm.passwordDescription(shown.address) : undefined}
            >
                {shown && <PasswordShown account={shown} onDone={() => setShown(null)} />}
            </Sheet>
            <Sheet open={smtp} onOpenChange={setSmtp} title={tm.smtpTitle} description={tm.smtpHint}>
                {smtp && <SmtpForApp domain={domain} onCreated={changed} onDone={() => setSmtp(false)} />}
            </Sheet>
        </Panel>
    );
}

function MailboxRow({ account: a, domain, onEdit }: { account: MailAccount; domain: MailDomain; onEdit: () => void }) {
    const [sheet, setSheet] = useState<'app-passwords' | 'alerts' | null>(null);
    const tm = useT().mail;
    const can = useCan();

    return (
        <li className="flex flex-wrap items-center justify-between gap-x-6 gap-y-2 px-4 py-3">
            <div className="min-w-0">
                <p className="flex flex-wrap items-center gap-2 text-sm">
                    <span dir="ltr" className="truncate">
                        {a.address}
                    </span>
                    {a.display_name && <span className="text-xs text-muted">{a.display_name}</span>}
                </p>
                <p className="text-xs text-muted">
                    {a.used_mb !== undefined && tm.used(a.used_mb, a.quota_mb)}
                    {a.aliases.length > 0 && (
                        <span dir="ltr"> · {a.aliases.map((x) => `${x}@${domain.name}`).join(', ')}</span>
                    )}
                </p>
            </div>
            {can.admin && (
                <div className="flex flex-wrap items-center gap-2">
                    <Button type="button" variant="ghost" onClick={onEdit}>
                        {tm.edit}
                    </Button>
                    <Button type="button" variant="ghost" onClick={() => setSheet('app-passwords')}>
                        {tm.appPasswords}
                    </Button>
                    <Button type="button" variant="ghost" onClick={() => setSheet('alerts')}>
                        {tm.alerts}
                    </Button>
                </div>
            )}
            <Sheet
                open={sheet === 'app-passwords'}
                onOpenChange={(o) => !o && setSheet(null)}
                title={tm.appPasswords}
                description={tm.appPasswordsHint}
            >
                {sheet === 'app-passwords' && <AppPasswords account={a} />}
            </Sheet>
            <Sheet
                open={sheet === 'alerts'}
                onOpenChange={(o) => !o && setSheet(null)}
                title={tm.alertsTitle}
                description={tm.alertsHint}
            >
                {sheet === 'alerts' && <AlertsForm account={a} onDone={() => setSheet(null)} />}
            </Sheet>
        </li>
    );
}

function MailboxForm({
    domain,
    account,
    onChanged,
    onDone,
}: {
    domain: MailDomain;
    account?: MailAccount;
    onChanged: () => void;
    onDone: (made?: MailAccount) => void;
}) {
    const t = useT();
    const tm = t.mail;
    const [localPart, setLocalPart] = useState(account?.local_part ?? '');
    const [displayName, setDisplayName] = useState(account?.display_name ?? '');
    const [quota, setQuota] = useState(String(account?.quota_mb ?? 0));
    const [aliases, setAliases] = useState(account?.aliases.join(', ') ?? '');
    const [password, setPassword] = useState('');
    const reset = useAction(
        (id: string) => sendJson<MailAccount>('PUT', `/mail/accounts/${id}/password`, {}),
        (made) => onDone(made),
    );
    const remove = useAction(
        (id: string) => sendJson('DELETE', `/mail/accounts/${id}`),
        () => {
            onChanged();
            onDone();
        },
    );
    const save = useAction(
        () => {
            const body = {
                display_name: displayName.trim(),
                quota_mb: Number(quota) || 0,
                aliases: aliases
                    .split(',')
                    .map((s) => s.trim().toLowerCase())
                    .filter(Boolean),
            };
            return account
                ? sendJson<MailAccount>('PUT', `/mail/accounts/${account.id}`, body)
                : sendJson<MailAccount>('POST', `/mail/domains/${domain.id}/accounts`, {
                      ...body,
                      local_part: localPart.trim(),
                      password,
                  });
        },
        (made) => {
            onChanged();
            onDone(made);
        },
    );

    function submit(e: FormEvent) {
        e.preventDefault();
        void save.run();
    }

    return (
        <form onSubmit={submit} className="space-y-5 p-5">
            {account ? (
                <p className="text-sm">
                    <span className="text-muted">{tm.address}: </span>
                    <span dir="ltr">{account.address}</span>
                </p>
            ) : (
                <div>
                    <label htmlFor="mail-local" className="mb-1 block text-xs text-muted">
                        {tm.address}
                    </label>
                    <div dir="ltr" className="flex items-center gap-2">
                        <input
                            id="mail-local"
                            required
                            autoFocus
                            value={localPart}
                            onChange={(e) => setLocalPart(e.target.value.toLowerCase())}
                            autoComplete="off"
                            spellCheck={false}
                            placeholder="anna"
                            className="h-9 min-w-0 flex-1 border border-line bg-bg px-3 text-sm outline-none focus:border-accent"
                        />
                        <span className="text-sm text-muted">@{domain.name}</span>
                    </div>
                    <p className="mt-1 text-xs text-muted">{tm.localPartHint}</p>
                </div>
            )}
            <Field
                name="mail-display"
                label={tm.displayName}
                maxLength={100}
                value={displayName}
                onChange={(e) => setDisplayName(e.target.value)}
            />
            <Field
                name="mail-quota"
                type="number"
                min={0}
                label={tm.quota}
                hint={tm.quotaHint}
                value={quota}
                onChange={(e) => setQuota(e.target.value)}
            />
            <Field
                name="mail-aliases"
                dir="ltr"
                label={tm.aliases}
                hint={tm.aliasesHint}
                value={aliases}
                onChange={(e) => setAliases(e.target.value)}
                spellCheck={false}
            />
            {!account && (
                <Field
                    name="mail-password"
                    type="password"
                    autoComplete="new-password"
                    label={tm.password}
                    hint={tm.passwordHint}
                    value={password}
                    onChange={(e) => setPassword(e.target.value)}
                />
            )}
            {save.error && <ErrorNote>{save.error.message}</ErrorNote>}
            {account && (
                <div className="space-y-2 border-t border-line pt-4">
                    <p className="text-xs text-muted">{tm.mailboxActions}</p>
                    <div className="flex flex-wrap gap-2">
                        <ConfirmButton
                            variant="ghost"
                            label={tm.resetPassword}
                            confirm={tm.yesReset}
                            pending={reset.pending}
                            onConfirm={() => void reset.run(account.id)}
                        />
                        <ConfirmButton
                            label={tm.deleteMailbox}
                            confirm={tm.yesDeleteMailbox}
                            pending={remove.pending}
                            onConfirm={() => void remove.run(account.id)}
                        />
                    </div>
                    {(reset.error || remove.error) && <ErrorNote>{(reset.error ?? remove.error)?.message}</ErrorNote>}
                </div>
            )}
            <SheetActions>
                <Button type="submit" disabled={(!account && !localPart.trim()) || save.pending}>
                    {save.pending ? t.common.working : account ? tm.save : tm.create}
                </Button>
                <Button type="button" variant="ghost" onClick={() => onDone()}>
                    {t.common.cancel}
                </Button>
            </SheetActions>
        </form>
    );
}

type SmtpCredentials = {
    account: MailAccount;
    host: string;
    port: number;
    port_tls: number;
    username: string;
    password: string;
    from: string;
};

/** SMTP access for an app hosted elsewhere: a sending address and an app password, shown once. */
function SmtpForApp({ domain, onCreated, onDone }: { domain: MailDomain; onCreated: () => void; onDone: () => void }) {
    const t = useT();
    const tm = t.mail;
    const [localPart, setLocalPart] = useState('noreply');
    const [name, setName] = useState('');
    const [copied, setCopied] = useState<'' | 'list' | 'env'>('');
    const [c, setCredentials] = useState<SmtpCredentials | null>(null);
    const create = useAction(
        () =>
            sendJson<SmtpCredentials>('POST', `/mail/domains/${domain.id}/smtp`, {
                local_part: localPart.trim(),
                description: name.trim(),
            }),
        (c) => {
            setCredentials(c);
            onCreated();
        },
    );
    async function copy(what: 'list' | 'env', text: string) {
        try {
            await navigator.clipboard.writeText(text);
            setCopied(what);
            setTimeout(() => setCopied(''), 1500);
        } catch {
            /* no clipboard */
        }
    }

    if (c) {
        const rows: [string, string][] = [
            [tm.smtpHost, c.host],
            [tm.smtpPort, String(c.port)],
            [tm.smtpSecurity, tm.smtpStartTLS],
            [tm.smtpUser, c.username],
            [tm.password, c.password],
            [tm.smtpFrom, c.from],
        ];
        const env = [
            `SMTP_HOST=${c.host}`,
            `SMTP_PORT=${c.port}`,
            'SMTP_SECURE=false',
            `SMTP_USER=${c.username}`,
            `SMTP_PASSWORD=${c.password}`,
            `SMTP_FROM=${c.from}`,
        ].join('\n');
        return (
            <div className="space-y-5 p-5">
                <p className="text-sm text-muted">{tm.smtpMade}</p>
                <dl className="divide-y divide-line border border-line text-sm">
                    {rows.map(([label, value]) => (
                        <div key={label} className="grid grid-cols-[8rem_1fr] gap-3 px-3 py-2">
                            <dt className="text-muted">{label}</dt>
                            <dd>
                                <code dir="ltr" className="break-all select-all">
                                    {value}
                                </code>
                            </dd>
                        </div>
                    ))}
                </dl>
                <div className="space-y-2">
                    <p className="text-xs text-muted">{tm.smtpEnv}</p>
                    <pre dir="ltr" className="overflow-x-auto border border-line bg-bg px-3 py-2 text-xs select-all">
                        {env}
                    </pre>
                </div>
                <SheetActions>
                    <Button
                        type="button"
                        variant="ghost"
                        onClick={() => void copy('list', rows.map(([l, v]) => `${l}: ${v}`).join('\n'))}
                    >
                        {copied === 'list' ? t.common.copied : tm.copyAll}
                    </Button>
                    <Button type="button" variant="ghost" onClick={() => void copy('env', env)}>
                        {copied === 'env' ? t.common.copied : `${t.common.copy} .env`}
                    </Button>
                    <Button type="button" onClick={onDone}>
                        {tm.done}
                    </Button>
                </SheetActions>
            </div>
        );
    }

    function submit(e: FormEvent) {
        e.preventDefault();
        void create.run();
    }

    return (
        <form onSubmit={submit} className="space-y-5 p-5">
            <div className="space-y-1.5">
                <Field
                    name="smtp-local-part"
                    label={tm.smtpFromAddress}
                    dir="ltr"
                    required
                    value={localPart}
                    onChange={(e) => setLocalPart(e.target.value)}
                    autoComplete="off"
                    spellCheck={false}
                />
                <p className="text-xs text-muted" dir="ltr">
                    {(localPart.trim() || 'noreply').toLowerCase()}@{domain.name}
                </p>
            </div>
            <Field
                name="smtp-app-name"
                label={tm.smtpAppName}
                hint={tm.smtpAppNameHint}
                maxLength={64}
                required
                value={name}
                onChange={(e) => setName(e.target.value)}
                placeholder="Shop"
            />
            {create.error && <ErrorNote>{create.error.message}</ErrorNote>}
            <SheetActions>
                <Button type="submit" disabled={!name.trim() || !localPart.trim() || create.pending}>
                    {create.pending ? t.common.working : tm.smtpCreate}
                </Button>
                <Button type="button" variant="ghost" onClick={onDone}>
                    {t.common.cancel}
                </Button>
            </SheetActions>
        </form>
    );
}

function PasswordShown({ account, onDone }: { account: MailAccount; onDone: () => void }) {
    const t = useT();
    const [copied, setCopied] = useState(false);

    async function copy() {
        try {
            await navigator.clipboard.writeText(account.password ?? '');
            setCopied(true);
        } catch {
            /* no clipboard */
        }
    }

    return (
        <div className="space-y-4 p-5">
            <code dir="ltr" className="block border border-line bg-bg px-3 py-2 text-sm select-all">
                {account.password}
            </code>
            <SheetActions>
                <Button type="button" variant="ghost" onClick={() => void copy()}>
                    {copied ? t.common.copied : t.common.copy}
                </Button>
                <Button type="button" onClick={onDone}>
                    {t.mail.done}
                </Button>
            </SheetActions>
        </div>
    );
}

function AppPasswords({ account }: { account: MailAccount }) {
    const t = useT();
    const tm = t.mail;
    const list = useJson<AppPassword[]>(`/mail/accounts/${account.id}/app-passwords`);
    const [name, setName] = useState('');
    const [made, setMade] = useState<AppPassword | null>(null);
    const create = useAction(
        () => sendJson<AppPassword>('POST', `/mail/accounts/${account.id}/app-passwords`, { description: name.trim() }),
        (p) => {
            setMade(p);
            setName('');
            list.reload();
        },
    );
    const [revoking, setRevoking] = useState('');
    const revoke = useAction(
        (id: string) => {
            setRevoking(id);
            return sendJson('DELETE', `/mail/accounts/${account.id}/app-passwords/${id}`);
        },
        (_result, id) => {
            setMade((m) => (m?.id === id ? null : m));
            list.reload();
        },
    );

    function submit(e: FormEvent) {
        e.preventDefault();
        void create.run();
    }

    return (
        <div className="space-y-5 p-5">
            {made && (
                <div className="space-y-2 border border-accent/40 bg-accent/5 p-3">
                    <p className="text-xs text-muted">{tm.appPasswordMade(made.description)}</p>
                    <code dir="ltr" className="block text-sm break-all select-all">
                        {made.secret}
                    </code>
                </div>
            )}
            {!list.data ? (
                <QueryState loading={list.pending} error={list.error} what={tm.what} />
            ) : list.data.length === 0 ? (
                <p className="text-sm text-muted">{tm.noAppPasswords}</p>
            ) : (
                <ul className="divide-y divide-line border border-line">
                    {list.data.map((p) => (
                        <li key={p.id} className="flex items-center justify-between gap-3 px-3 py-2 text-sm">
                            <span className="truncate">{p.description || p.id}</span>
                            <ConfirmButton
                                label={tm.revoke}
                                confirm={tm.yesRevoke}
                                pending={revoke.pending && revoking === p.id}
                                onConfirm={() => void revoke.run(p.id)}
                            />
                        </li>
                    ))}
                </ul>
            )}
            <form onSubmit={submit} className="space-y-3">
                <Field
                    name="app-password-name"
                    label={tm.appPasswordName}
                    maxLength={64}
                    required
                    value={name}
                    onChange={(e) => setName(e.target.value)}
                    placeholder="iPhone"
                />
                {(create.error || revoke.error) && <ErrorNote>{(create.error ?? revoke.error)?.message}</ErrorNote>}
                <Button type="submit" disabled={!name.trim() || create.pending}>
                    {create.pending ? t.common.working : tm.newAppPassword}
                </Button>
            </form>
        </div>
    );
}

function AlertsForm({ account, onDone }: { account: MailAccount; onDone: () => void }) {
    const t = useT();
    const tm = t.mail;
    const [to, setTo] = useState('');
    const [made, setMade] = useState(false);
    const create = useAction(
        () => sendJson('POST', `/mail/accounts/${account.id}/notification-channel`, { to: to.trim() }),
        () => setMade(true),
    );

    function submit(e: FormEvent) {
        e.preventDefault();
        void create.run();
    }

    if (made) {
        return (
            <div className="space-y-4 p-5">
                <p className="text-sm">{tm.alertsMade}</p>
                <SheetActions>
                    <Button type="button" onClick={onDone}>
                        {tm.done}
                    </Button>
                </SheetActions>
            </div>
        );
    }

    return (
        <form onSubmit={submit} className="space-y-5 p-5">
            <Field
                name="alerts-to"
                dir="ltr"
                label={tm.alertsTo}
                hint={tm.alertsToHint}
                required
                value={to}
                onChange={(e) => setTo(e.target.value)}
                placeholder="ops@example.com"
            />
            {create.error && <ErrorNote>{create.error.message}</ErrorNote>}
            <SheetActions>
                <Button type="submit" disabled={!to.trim() || create.pending}>
                    {create.pending ? t.common.working : tm.create}
                </Button>
                <Button type="button" variant="ghost" onClick={onDone}>
                    {t.common.cancel}
                </Button>
            </SheetActions>
        </form>
    );
}

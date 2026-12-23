import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { toast } from '@yusufceng1z/ding-react';
import { useState, type FormEvent } from 'react';
import { Sheet, SheetActions } from '@/components/sheet';
import { DnsHintText } from './settings/dns';
import { Link, Head, usePage } from '@inertiajs/react';
import { useSettingsTabs, useSettingsTabLabels, type SettingsTab } from '@/lib/settings-tabs';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import type { ReactNode } from 'react';
import type { SharedProps } from '@/types';
import AppLayout from '@/layouts/AppLayout';
import { SecuritySettings } from './settings/settings-security';
import { PanelUpdates } from './settings/settings-updates';
import { BuildSettingsSection } from './settings/settings-builds';
import { StorageSettings } from './settings/settings-storage';
import { NotificationSettings } from './settings/settings-notifications';
import { UsersSettings } from './settings/settings-users';
import { OrgsSettings } from './settings/settings-orgs';
import { ServersSettings } from './settings/settings-servers';
import { useCan } from '@/lib/can';
import {
    Button,
    CheckOption,
    ConfirmButton,
    cx,
    ErrorNote,
    Field,
    HttpOnlyChoice,
    PageHeader,
    Panel,
    QueryState,
} from '@/components/ui';
import { rich, useT } from '@/lib/i18n';
import { api, ApiError, panelDnsQuery, panelSettingsQuery, type PanelSettings } from './settings/api';

export default function Settings({ tab: requested }: { tab: SettingsTab }) {
    const [client] = useState(
        () =>
            new QueryClient({
                defaultOptions: { queries: { retry: false, refetchOnWindowFocus: false, refetchOnReconnect: false } },
            }),
    );
    const t = useT();
    const tabs = useSettingsTabs();
    const tab = tabs.includes(requested) ? requested : 'general';
    const label = useSettingsTabLabels();
    const { updates } = usePage<SharedProps>().props;
    return (
        <QueryClientProvider client={client}>
            <Head title={t.common.settings} />
            <div className="space-y-6">
                <PageHeader
                    title={t.common.settings}
                    actions={
                        <Link href="/onboarding?step=0" className="text-xs text-muted hover:text-fg">
                            {t.settings.setupGuide}
                        </Link>
                    }
                />
                <nav
                    className="flex gap-1 overflow-x-auto overflow-y-hidden border-b border-line"
                    aria-label={t.settings.sections}
                >
                    {tabs.map((name) => (
                        <Link
                            key={name}
                            href={`/settings?tab=${name}`}
                            className={cx(
                                'border-b-2 px-3 py-1.5 text-sm whitespace-nowrap',
                                name === tab ? 'border-accent text-fg' : 'border-transparent text-muted hover:text-fg',
                            )}
                            aria-current={name === tab ? 'page' : undefined}
                        >
                            {label[name]}
                        </Link>
                    ))}
                </nav>
                {tab === 'general' && (
                    <>
                        {updates && <PanelUpdates />}
                        <PanelDomain />
                    </>
                )}
                {tab === 'security' && <SecuritySettings />}
                {tab === 'users' && <UsersSettings />}
                {tab === 'teams' && <OrgsSettings />}
                {tab === 'servers' && <ServersSettings />}
                {tab === 'builds' && <BuildSettingsSection />}
                {tab === 'storage' && <StorageSettings />}
                {tab === 'notifications' && <NotificationSettings />}
            </div>
        </QueryClientProvider>
    );
}
Settings.layout = (page: ReactNode) => <AppLayout>{page}</AppLayout>;

/** The panel domain section; `bare` drops the section title where the page already names it. */
export function PanelDomain({ bare = false }: { bare?: boolean }) {
    const settings = useQuery(panelSettingsQuery);
    const t = useT();
    const can = useCan();
    const [open, setOpen] = useState(false);
    const current = settings.data;
    return (
        <Panel
            title={bare ? undefined : t.settings.panelDomain}
            actions={
                current &&
                can.admin && (
                    <Button variant="ghost" className="h-7 px-2 text-xs" onClick={() => setOpen(true)}>
                        {current.domain ? t.common.edit : t.settings.setDomain}
                    </Button>
                )
            }
        >
            {!current && (
                <div className="p-4">
                    <QueryState loading={settings.isPending} error={settings.error} what={t.settings.what} />
                </div>
            )}
            {current && (
                <div className="space-y-1 p-4 text-sm">
                    {current.domain ? (
                        <CurrentDomain domain={current.domain} httpOnly={current.tls_mode === 'http_only'} />
                    ) : (
                        <p className="text-muted">{t.settings.noDomain}</p>
                    )}
                    {current.domain && (
                        <p className="text-xs text-muted">
                            {current.ip_access === false ? t.settings.ipOff : t.settings.ipOn}
                        </p>
                    )}
                </div>
            )}
            <Sheet
                open={open}
                onOpenChange={setOpen}
                title={t.settings.panelDomain}
                description={t.settings.domainHint}
            >
                {open && current && <PanelDomainForm current={current} onDone={() => setOpen(false)} />}
            </Sheet>
        </Panel>
    );
}

function PanelDomainForm({ current, onDone }: { current: PanelSettings; onDone: () => void }) {
    const queryClient = useQueryClient();
    const t = useT();
    const [domain, setDomain] = useState(current.domain);
    const [email, setEmail] = useState(current.acme_email);
    const [httpOnly, setHttpOnly] = useState(current.tls_mode === 'http_only');
    const [ipAccess, setIpAccess] = useState(current.ip_access !== false);
    const hasDomain = domain.trim() !== '';
    const onIP = /^[\d.]+$|^\[?[0-9a-f:]+\]?$/i.test(location.hostname);

    const save = useMutation({
        mutationFn: (body: PanelSettings) => api<PanelSettings>('/settings/panel', { method: 'PUT', body }),
        onSuccess: (s) => {
            queryClient.setQueryData(panelSettingsQuery.queryKey, s);
            onDone();
            toast.success(
                !s.domain
                    ? t.settings.removedNotice
                    : s.tls_mode === 'http_only'
                      ? t.settings.savedHttpOnly(`http://${s.domain}`)
                      : t.settings.savedTls(`https://${s.domain}`),
            );
        },
        onError: (e) => {
            // 503: saved, but the proxy is down; it picks the setting up when it is back.
            if (e instanceof ApiError && e.code === 'proxy_unavailable')
                void queryClient.invalidateQueries({ queryKey: panelSettingsQuery.queryKey });
        },
    });

    const dirty =
        domain.trim().toLowerCase() !== current.domain ||
        email.trim() !== current.acme_email ||
        httpOnly !== (current.tls_mode === 'http_only') ||
        (hasDomain && ipAccess !== (current.ip_access !== false));

    function submit(e: FormEvent) {
        e.preventDefault();
        save.mutate({
            domain,
            acme_email: email,
            tls_mode: httpOnly ? 'http_only' : 'auto',
            ip_access: !hasDomain || ipAccess,
        });
    }

    return (
        <>
            <form onSubmit={submit} className="space-y-5 p-5">
                <div className="space-y-5">
                    <Field
                        label={t.settings.domain}
                        name="panel-domain"
                        placeholder="panel.example.com"
                        dir="ltr"
                        value={domain}
                        onChange={(e) => setDomain(e.target.value)}

                        autoComplete="off"
                        spellCheck={false}
                    />
                    <Field
                        label={t.settings.certEmail}
                        name="acme-email"
                        type="email"
                        placeholder="ops@example.com"
                        dir="ltr"
                        value={email}
                        onChange={(e) => setEmail(e.target.value)}
                        hintTooltip
                        hint={t.settings.certEmailHint}
                    />
                </div>
                <div className="space-y-3">
                    <HttpOnlyChoice checked={httpOnly} onChange={setHttpOnly} />
                    <CheckOption
                        checked={hasDomain && !ipAccess}
                        disabled={!hasDomain}
                        onChange={(off) => setIpAccess(!off)}
                        label={t.settings.disableIp}
                        hint={
                            <>
                                {t.settings.disableIpHint}
                                {!hasDomain && ` ${t.settings.needsDomain}`}
                                {hasDomain && !ipAccess && (
                                    <span className="mt-1 block">
                                        {rich(t.settings.lockedOut, {
                                            cmd: () => (
                                                <code className="text-fg" dir="ltr">
                                                    ssh -L 8080:127.0.0.1:8080 root@server
                                                </code>
                                            ),
                                        })}
                                    </span>
                                )}
                            </>
                        }
                    />
                    {hasDomain && !ipAccess && onIP && <p className="text-xs text-warn">{t.settings.onIpWarning}</p>}
                </div>
                {save.error && <ErrorNote>{save.error.message}</ErrorNote>}
                <SheetActions>
                    <Button type="submit" disabled={!dirty || save.isPending}>
                        {save.isPending ? t.common.saving : t.common.save}
                    </Button>
                    {current.domain && (
                        <ConfirmButton
                            label={t.settings.removeDomain}
                            confirm={t.common.yesRemove}
                            pending={save.isPending}
                            onConfirm={() =>
                                save.mutate({
                                    domain: '',
                                    acme_email: current.acme_email,
                                    tls_mode: 'auto',
                                    ip_access: true,
                                })
                            }
                        />
                    )}
                    <Button type="button" variant="ghost" onClick={onDone}>
                        {t.common.cancel}
                    </Button>
                </SheetActions>
            </form>
        </>
    );
}

function CurrentDomain({ domain, httpOnly }: { domain: string; httpOnly: boolean }) {
    const dns = useQuery(panelDnsQuery(domain));
    const t = useT();
    const url = `${httpOnly ? 'http' : 'https'}://${domain}`;
    return (
        <>
            <p>
                {rich(t.settings.servedOn, {
                    url: () => (
                        <a
                            href={url}
                            target="_blank"
                            rel="noreferrer"
                            dir="ltr"
                            className="[overflow-wrap:anywhere] text-accent hover:underline"
                        >
                            {url}
                        </a>
                    ),
                })}
                {httpOnly && <span className="text-xs text-muted"> {t.settings.httpOnlyNote}</span>}
            </p>
            <p className="text-xs text-muted">
                <DnsHintText dns={dns} />
            </p>
        </>
    );
}

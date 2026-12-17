import { Head, Link, router, useForm } from '@inertiajs/react';
import { type FormEvent, type ReactNode, useState } from 'react';

import { useCan } from '@/lib/can';
import { usePowerDNS, useZones } from '@/lib/powerdns';
import { groupDomains, rootDomain } from '@/lib/domain-groups';
import { DomainSetup, PowerDNSPanel, ZonePanel } from '@/components/powerdns';
import { ConfirmDialog } from '@/components/confirm-dialog';
import { Sheet, SheetActions } from '@/components/sheet';
import { Badge, Button, CheckOption, ErrorNote, Field, PageHeader, Panel } from '@/components/ui';
import AppLayout from '@/layouts/AppLayout';
import { useT } from '@/lib/i18n';

import { type Group, type Route, RoutingBoard } from './projects/RoutingBoard';

type Redirect = { id: string; hostname: string; target: string; tls_mode: string };
type BuiltIn = { host: string; http_only: boolean; kind: 'panel' | 'registry' | 'storage' | 'mailServer'; to: string };

type Props = {
    hostname: string;
    mailDomains: Record<string, string>;
    tab: string;
    routes: Route[];
    groups: Group[];
    modes: Record<string, string>;
    ports: { http: number; https: number };
    redirects: Redirect[];
    builtin: BuiltIn[];
};

const hostHref = (host: string, httpOnly: boolean) => `${httpOnly ? 'http' : 'https'}://${host}`;

export default function Routing({
    routes,
    groups,
    modes,
    ports,
    redirects,
    builtin,
    hostname,
    mailDomains,
    tab,
}: Props) {
    const t = useT();
    const tr = t.routing;
    const can = useCan();
    const status = usePowerDNS();
    const zones = useZones();
    const [adding, setAdding] = useState(false);
    const [filter, setFilter] = useState('');
    const hosts = new Map<string, Set<string>>();
    const counts = new Map<string, number>();
    function add(host: string, label?: string) {
        const labels = hosts.get(host) ?? new Set<string>();
        if (label) labels.add(label);
        hosts.set(host, labels);
    }
    for (const r of routes) {
        add(r.hostname);
        counts.set(r.hostname, (counts.get(r.hostname) ?? 0) + 1);
    }
    redirects.forEach((r) => add(r.hostname, tr.redirects));
    builtin.forEach((b) => add(b.host, tr[b.kind]));
    Object.keys(mailDomains).forEach((h) => add(h, 'Mail'));
    const dnsEnabled = can.serverOwner && status.data?.enabled;
    const managed = dnsEnabled ? (zones.data ?? []) : [];
    managed.forEach((h) => add(h, 'PowerDNS'));
    const domains = groupDomains(hosts, counts);
    const path = (name: string) => '/domains/' + encodeURIComponent(name);
    if (!hostname)
        return (
            <div className="space-y-6">
                <Head title={tr.domains} />
                <PageHeader
                    title={tr.domains}
                    actions={<Button onClick={() => setAdding(true)}>+ {tr.addDomain}</Button>}
                />
                <Panel
                    title={tr.domains + ' (' + domains.size + ')'}
                    actions={
                        <input
                            type="search"
                            aria-label={tr.filterHosts}
                            placeholder={tr.filterHosts}
                            className="border border-line bg-bg p-2 text-xs"
                            value={filter}
                            onChange={(e) => setFilter(e.target.value)}
                        />
                    }
                >
                    {[...domains.keys()]
                        .sort()
                        .filter((h) => [h, ...domains.get(h)!.children].some((v) => v.includes(filter.toLowerCase())))
                        .map((h) => {
                            const group = domains.get(h)!;
                            return (
                                <div key={h} className="flex flex-wrap items-center gap-3 border-t border-line px-4">
                                    <Link
                                        href={path(h)}
                                        className="flex min-w-0 flex-1 flex-wrap items-center gap-3 py-4 text-sm hover:text-accent"
                                    >
                                        <span dir="ltr" className="me-auto break-all">
                                            {h}
                                        </span>
                                        {!!group.children.length && (
                                            <Badge tone="muted">
                                                {group.children.length} {tr.hosts}
                                            </Badge>
                                        )}
                                        {!!group.routes && (
                                            <Badge tone="muted">
                                                {group.routes} {tr.what}
                                            </Badge>
                                        )}
                                        {group.labels.has('Mail') && <Badge tone="muted">Mail</Badge>} →
                                    </Link>
                                    {can.serverOwner && h.includes('.') && (
                                        <Link href={path(h) + '?tab=dns'} className="py-2 text-xs text-accent">
                                            {tr.dnsRecords}
                                        </Link>
                                    )}
                                </div>
                            );
                        })}
                    {!domains.size && <p className="p-4 text-muted">{tr.none}</p>}
                </Panel>
                {can.serverOwner && <PowerDNSPanel />}
                <Sheet open={adding} onOpenChange={setAdding} title={tr.addDomain}>
                    {adding && (
                        <DomainSetup
                            onOpen={(name, dns) => {
                                setAdding(false);
                                router.visit(path(name) + (dns ? '?tab=dns' : ''));
                            }}
                        />
                    )}
                </Sheet>
            </div>
        );
    const belongs = (h: string) => h === hostname || h.endsWith('.' + hostname);
    const tabs = [
        ['hosts', tr.hosts],
        ['redirects', tr.redirects],
    ];
    if (can.serverOwner && !hostname.startsWith('*.')) tabs.push(['dns', tr.dnsRecords]);
    const current = tabs.some(([id]) => tab === id) ? tab : 'hosts';
    const mail = mailDomains[hostname];
    const root = rootDomain(hostname);
    return (
        <div className="space-y-5" key={hostname}>
            <Head title={hostname} />
            <PageHeader
                title={hostname}
                crumbs={
                    <>
                        <Link href="/domains">← {tr.domains}</Link>
                        {root !== hostname && <Link href={path(root)}> / {root}</Link>}
                    </>
                }
                actions={
                    mail ? (
                        <Link href={'/mail?domain=' + mail}>Mail →</Link>
                    ) : (
                        can.admin &&
                        !hostname.startsWith('*.') && (
                            <Link href={'/mail?add=' + encodeURIComponent(hostname)} className="text-sm text-accent">
                                {tr.enableMail}
                            </Link>
                        )
                    )
                }
            />
            <nav className="flex gap-5 border-b border-line text-sm">
                {tabs.map(([id, label]) => (
                    <Link
                        key={id}
                        className={'pb-2 ' + (current === id ? 'border-b-2 border-accent text-accent' : 'text-muted')}
                        href={path(hostname) + '?tab=' + id}
                    >
                        {label}
                    </Link>
                ))}
            </nav>
            {current === 'dns' ? (
                <ZonePanel name={hostname} mail={!!mail} />
            ) : current === 'redirects' ? (
                <Redirects domain={hostname} redirects={redirects.filter((r) => belongs(r.hostname))} />
            ) : (
                <>
                    <RoutingBoard
                        domain={hostname}
                        routes={routes.filter((r) => belongs(r.hostname))}
                        groups={groups}
                        modes={modes}
                        ports={ports}
                    />
                    <BuiltInHosts hosts={builtin.filter((b) => belongs(b.host))} />
                    {[...hosts.keys()]
                        .filter((h) => h !== hostname && belongs(h) && (mailDomains[h] || managed.includes(h)))
                        .map((h) => (
                            <Link key={h} className="block text-sm text-accent" href={path(h)}>
                                {h} →
                            </Link>
                        ))}
                </>
            )}
        </div>
    );
}

Routing.layout = (page: ReactNode) => <AppLayout>{page}</AppLayout>;

/** The panel, the built-in registry and the built-in storage have hostnames of their own.
 * They are not routes to apps, but they are part of what the proxy serves. */
function BuiltInHosts({ hosts }: { hosts: BuiltIn[] }) {
    const t = useT();
    const tr = t.routing;
    if (hosts.length === 0) return null;
    return (
        <Panel title={tr.builtIn}>
            <p className="border-b border-line px-4 py-3 text-xs text-muted">{tr.builtInHint}</p>
            <ul className="divide-y divide-line">
                {hosts.map((h) => (
                    <li
                        key={h.host}
                        className="flex flex-wrap items-center justify-between gap-x-6 gap-y-2 px-4 py-3 text-sm"
                    >
                        <span className="flex min-w-0 flex-wrap items-center gap-3">
                            <a
                                href={hostHref(h.host, h.http_only)}
                                target="_blank"
                                rel="noreferrer"
                                dir="ltr"
                                className="text-fg [overflow-wrap:anywhere] hover:text-accent"
                            >
                                {h.host}
                            </a>
                            <span aria-hidden className="text-muted rtl:-scale-x-100">
                                →
                            </span>
                            <span className="text-muted">{tr[h.kind]}</span>
                            {h.http_only && <Badge tone="muted">{t.common.httpOnly}</Badge>}
                        </span>
                        <Link href={h.to} className="text-xs text-muted hover:text-fg">
                            {tr.configure}
                        </Link>
                    </li>
                ))}
            </ul>
        </Panel>
    );
}

/** Hostnames that only send their visitors to another one (www to the apex, an old name to the new). */
function Redirects({ redirects, domain }: { redirects: Redirect[]; domain: string }) {
    const t = useT();
    const tr = t.routing;
    const [adding, setAdding] = useState(false);
    const [removing, setRemoving] = useState<string | null>(null);
    function remove(id: string) {
        setRemoving(id);
        router.delete(`/redirects/${id}`, { preserveScroll: true, onFinish: () => setRemoving(null) });
    }
    return (
        <>
            <Panel
                title={tr.redirects}
                actions={
                    <Button type="button" variant="ghost" onClick={() => setAdding(true)}>
                        {tr.redirectAdd}
                    </Button>
                }
            >
                <p className="border-b border-line px-4 py-3 text-xs text-muted">{tr.redirectsHint}</p>
                {redirects.length === 0 ? (
                    <p className="px-4 py-6 text-center text-sm text-muted">{tr.redirectNone}</p>
                ) : (
                    <ul className="divide-y divide-line">
                        {redirects.map((r) => (
                            <li
                                key={r.id}
                                className="flex flex-wrap items-center justify-between gap-x-6 gap-y-2 px-4 py-3 text-sm"
                            >
                                <span className="flex min-w-0 flex-wrap items-center gap-3">
                                    <a
                                        href={hostHref(r.hostname, r.tls_mode === 'http_only')}
                                        target="_blank"
                                        rel="noreferrer"
                                        dir="ltr"
                                        className="text-fg [overflow-wrap:anywhere] hover:text-accent"
                                    >
                                        {r.hostname}
                                    </a>
                                    <span aria-hidden className="text-muted rtl:-scale-x-100">
                                        →
                                    </span>
                                    <span dir="ltr" className="text-muted [overflow-wrap:anywhere]">
                                        {r.target}
                                    </span>
                                    {r.tls_mode === 'http_only' && <Badge tone="muted">{t.common.httpOnly}</Badge>}
                                </span>
                                <ConfirmDialog
                                    label={tr.redirectRemove}
                                    title={tr.redirectRemoveTitle}
                                    message={tr.redirectRemoveMessage(r.hostname)}
                                    confirm={tr.redirectRemove}
                                    pending={removing === r.id}
                                    disabled={removing !== null}
                                    onConfirm={() => remove(r.id)}
                                />
                            </li>
                        ))}
                    </ul>
                )}
            </Panel>
            <Sheet open={adding} onOpenChange={setAdding} title={tr.redirectAdd} description={tr.redirectSheet}>
                {adding && <RedirectForm domain={domain} onDone={() => setAdding(false)} />}
            </Sheet>
        </>
    );
}

function RedirectForm({ onDone, domain }: { onDone: () => void; domain: string }) {
    const t = useT();
    const tr = t.routing;
    const form = useForm({ hostname: domain, target: '', http_only: false });
    function submit(e: FormEvent) {
        e.preventDefault();
        form.transform((data) => ({
            hostname: data.hostname,
            target: data.target,
            tls_mode: data.http_only ? 'http_only' : 'auto',
        }));
        form.post('/redirects', { preserveScroll: true, onSuccess: onDone });
    }
    const error = form.errors.hostname ?? form.errors.target;
    return (
        <form onSubmit={submit} className="space-y-5 p-5">
            <Field
                name="redirect-hostname"
                dir="ltr"
                required
                autoFocus
                placeholder="www.example.com"
                autoComplete="off"
                spellCheck={false}
                label={tr.redirectFrom}
                hint={tr.redirectFromHint}
                hintTooltip
                value={form.data.hostname}
                onChange={(e) => form.setData('hostname', e.target.value)}
            />
            <Field
                name="redirect-target"
                dir="ltr"
                required
                placeholder="example.com"
                autoComplete="off"
                spellCheck={false}
                label={tr.redirectTo}
                hint={tr.redirectToHint}
                hintTooltip
                value={form.data.target}
                onChange={(e) => form.setData('target', e.target.value)}
            />
            <CheckOption
                checked={form.data.http_only}
                onChange={(v) => form.setData('http_only', v)}
                label={tr.redirectHttpOnly}
                hint={tr.redirectHttpOnlyHint}
            />
            {error && <ErrorNote>{error}</ErrorNote>}
            <SheetActions>
                <Button
                    type="submit"
                    disabled={!form.data.hostname.trim() || !form.data.target.trim() || form.processing}
                >
                    {form.processing ? t.common.saving : tr.redirectAdd}
                </Button>
                <Button type="button" variant="ghost" disabled={form.processing} onClick={onDone}>
                    {t.common.cancel}
                </Button>
            </SheetActions>
        </form>
    );
}

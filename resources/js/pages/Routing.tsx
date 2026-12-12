import { Head, Link, router, useForm } from '@inertiajs/react';
import { type FormEvent, type ReactNode, useState } from 'react';

import { ConfirmDialog } from '@/components/confirm-dialog';
import { Sheet, SheetActions } from '@/components/sheet';
import { Badge, Button, CheckOption, ErrorNote, Field, PageHeader, Panel } from '@/components/ui';
import AppLayout from '@/layouts/AppLayout';
import { useT } from '@/lib/i18n';

import { type Group, type Route, RoutingBoard } from './projects/RoutingBoard';

type Redirect = { id: string; hostname: string; target: string; tls_mode: string };
type BuiltIn = { host: string; http_only: boolean; kind: 'panel' | 'registry' | 'storage'; to: string };

type Props = {
    routes: Route[];
    groups: Group[];
    modes: Record<string, string>;
    ports: { http: number; https: number };
    redirects: Redirect[];
    builtin: BuiltIn[];
};

const hostHref = (host: string, httpOnly: boolean) => `${httpOnly ? 'http' : 'https'}://${host}`;

/** The Routing page: everything the proxy sends somewhere. Routes to apps are edited here
 * (and on each app); the hostnames the panel answers on itself are listed for reference. */
export default function Routing({ routes, groups, modes, ports, redirects, builtin }: Props) {
    const t = useT();
    return (
        <div className="space-y-6">
            <Head title={t.routing.title} />
            <PageHeader title={t.routing.title} />
            <RoutingBoard routes={routes} groups={groups} modes={modes} ports={ports} />
            <Redirects redirects={redirects} />
            <BuiltInHosts hosts={builtin} />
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
function Redirects({ redirects }: { redirects: Redirect[] }) {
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
                {adding && <RedirectForm onDone={() => setAdding(false)} />}
            </Sheet>
        </>
    );
}

function RedirectForm({ onDone }: { onDone: () => void }) {
    const t = useT();
    const tr = t.routing;
    const form = useForm({ hostname: '', target: '', http_only: false });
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

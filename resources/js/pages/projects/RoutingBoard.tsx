import { Link, router, useForm } from '@inertiajs/react';
import { useState, type FormEvent } from 'react';
import { useCan } from '@/lib/can';
import { useT } from '@/lib/i18n';
import { ActionsMenu } from '@/components/actions-menu';
import { ConfirmModal } from '@/components/confirm-dialog';
import { ListToolbar, SearchBox, fold } from '@/components/list-controls';
import { Sheet, SheetActions } from '@/components/sheet';
import { Badge, Button, CheckOption, cx, Empty, ErrorNote, Field, HttpOnlyChoice, Panel } from '@/components/ui';
import { DnsBadge, DnsRecords, dnsRail, dnsState, useDNS } from './RouteDNS';

export type Route = {
    url: string;
    id: string;
    hostname: string;
    path: string;
    app_id: string;
    app_name: string;
    project_id?: string;
    strip_prefix: boolean;
    tls_mode: string;
    host_count: number;
};
export type Group = { id: string; name: string; apps: { id: string; name: string; project_id: string }[] };
type BoardProps = {
    domain?: string;
    ports: { http: number; https: number };
    /** Set on a project's tab; without it the board shows every route of the panel. */
    projectId?: string;
    routes: Route[];
    groups: Group[];
    modes: Record<string, string>;
};
const isWildcard = (host: string) => host.startsWith('*.');
/** The project a route's endpoints live under, and where they send the page back to. */
const owner = (route: Route, projectId?: string) => projectId ?? route.project_id ?? '';
const back = (projectId?: string) => (projectId ? '' : '?return=routing');

/** What the route form opens with: a route to edit, or a hostname and an app to start from. */
type Draft = { route?: Route; hostname?: string };

/** What someone typed for a route ("https://Shop.example.com/api/") as a hostname and a path. */
function splitAddress(address: string): { host: string; path: string } {
    const bare = address.trim().replace(/^[a-z]+:\/\//i, '');
    const slash = bare.indexOf('/');
    const host = (slash < 0 ? bare : bare.slice(0, slash)).toLowerCase().replace(/\.$/, '');
    const path = slash < 0 ? '/' : '/' + bare.slice(slash + 1).replace(/^\/+|\/+$/g, '');
    return { host, path };
}

const addressOf = (r: { hostname: string; path: string }) => r.hostname + (r.path === '/' ? '' : r.path);

export function RoutingBoard({ domain, projectId, routes, groups, modes, ports }: BoardProps) {
    const t = useT();
    const tr = t.routing;
    const [draft, setDraft] = useState<Draft | null>(null);
    const [query, setQuery] = useState('');
    const q = fold(query.trim());
    const hosts = Array.from(
        Map.groupBy(routes, (r) => r.hostname),
        ([hostname, own]) => ({ hostname, own, total: own[0].host_count }),
    );
    const shown = hosts
        .map((h) => ({
            ...h,
            routes: h.own.filter((r) => [addressOf(r), r.app_name].some((value) => fold(value).includes(q))),
        }))
        .filter((h) => h.routes.length);
    const filterable = !!domain || routes.length > 8;
    return (
        <div className="space-y-4">
            <div className="flex flex-wrap items-start justify-between gap-x-6 gap-y-3">
                <p className="max-w-2xl text-sm text-muted">{projectId ? tr.projectIntro : tr.intro}</p>
                <Button onClick={() => setDraft({ hostname: domain })}>{tr.add}</Button>
            </div>

            {hosts.length === 0 && (
                <Panel>
                    <Empty title={projectId ? tr.appNone : tr.none}>
                        <p>{tr.noneHint}</p>
                        <Button className="mt-5" onClick={() => setDraft({ hostname: domain })}>
                            {tr.add}
                        </Button>
                    </Empty>
                </Panel>
            )}
            {hosts.length > 0 && (
                <>
                    {filterable && (
                        <ListToolbar>
                            <SearchBox value={query} onChange={setQuery} label={tr.filter} />
                        </ListToolbar>
                    )}
                    <Panel>
                        {shown.length === 0 && <p className="px-4 py-6 text-center text-sm text-muted">{tr.noMatch}</p>}
                        <div className="divide-y divide-line">
                            {shown.map((h) => (
                                <HostSection
                                    key={h.hostname}
                                    hostname={h.hostname}
                                    routes={h.routes}
                                    total={h.total}
                                    hidden={h.total - h.own.length}
                                    projectId={projectId}
                                    groups={groups}
                                    onRoute={(route) => setDraft(route ? { route } : { hostname: h.hostname })}
                                />
                            ))}
                        </div>
                    </Panel>
                </>
            )}
            <Sheet
                open={draft !== null}
                onOpenChange={(o) => !o && setDraft(null)}
                title={draft?.route ? tr.edit : tr.add}
                description={tr.addressHint}
            >
                {draft && (
                    <RouteForm
                        draft={draft}
                        projectId={projectId}
                        groups={groups}
                        modes={modes}
                        ports={ports}
                        onDone={() => setDraft(null)}
                    />
                )}
            </Sheet>
        </div>
    );
}

const rowAction =
    'h-7 border border-transparent px-2 text-xs text-muted transition-colors hover:border-line-strong hover:text-fg disabled:opacity-50';

/** One hostname: a line with where its DNS points and how it is served, then its paths.
 * total counts every route of the hostname, hidden those this view leaves out. */
function HostSection({
    hostname,
    routes,
    total,
    hidden,
    projectId,
    groups,
    onRoute,
}: {
    hostname: string;
    routes: Route[];
    total: number;
    hidden: number;
    projectId?: string;
    groups: Group[];
    onRoute: (r?: Route) => void;
}) {
    const t = useT();
    const tr = t.routing;
    const can = useCan();
    const [pending, setPending] = useState(false);
    const [open, setOpen] = useState(!!projectId);
    const [error, setError] = useState('');
    const home = owner(routes[0], projectId);
    const dns = useDNS(`/projects/${home}/apps/${routes[0].app_id}/route-hosts/${encodeURIComponent(hostname)}/dns`);
    const state = dnsState(dns);
    const [confirming, setConfirming] = useState(false);
    const httpOnly = routes[0].tls_mode === 'http_only';
    const host = `/projects/${home}/route-hosts/${encodeURIComponent(hostname)}${back(projectId)}`;
    function changeHost(remove: boolean) {
        setPending(true);
        setError('');
        const options = {
            preserveScroll: true,
            onFinish: () => setPending(false),
            onError: () => setError(remove ? tr.removeHostFailed : tr.switchFailed),
        };
        if (remove) router.delete(host, options);
        else router.patch(host, { tls_mode: httpOnly ? 'auto' : 'http_only' }, options);
    }
    return (
        <section>
            <div className="relative flex items-start justify-between gap-x-4 bg-bg/60 py-1.5 ps-5 pe-3">
                {/* The rail repeats the DNS state, so a long page can be scanned down its edge. */}
                <span
                    aria-hidden
                    className={cx('absolute inset-y-0 start-0 w-1 transition-colors duration-300', dnsRail[state])}
                />
                <div className="flex min-h-8 min-w-0 flex-1 flex-wrap items-center gap-x-3 gap-y-1.5">
                    {/* The hostname in the body font: the pixel font of panel titles has no lowercase. */}
                    <a
                        href={isWildcard(hostname) ? undefined : new URL(routes[0].url).origin}
                        target="_blank"
                        rel="noreferrer"
                        dir="ltr"
                        className="text-sm font-medium leading-tight text-fg [overflow-wrap:anywhere] hover:text-accent"
                    >
                        {isWildcard(hostname) ? hostname : new URL(routes[0].url).host}
                    </a>
                    <DnsBadge state={state} />
                    {httpOnly && <Badge tone="muted">{t.common.httpOnly}</Badge>}
                    {!projectId && (
                        <button
                            type="button"
                            aria-expanded={open}
                            className="ms-auto text-xs text-accent"
                            onClick={() => setOpen(!open)}
                        >
                            {routes[0].app_name}
                            {routes.length > 1 ? ' +' + (routes.length - 1) : ''} {open ? '▴' : '▾'}
                        </button>
                    )}
                    {open && <DnsRecords dns={dns} />}
                </div>
                <ActionsMenu
                    label={tr.actions}
                    ariaLabel={tr.actionsFor(hostname)}
                    disabled={pending}
                    items={[
                        { label: tr.add, onSelect: () => onRoute() },
                        { label: httpOnly ? t.app.useHttps : t.common.httpOnly, onSelect: () => changeHost(false) },
                        ...(can.remove
                            ? [{ label: tr.removeHost, danger: true, onSelect: () => setConfirming(true) }]
                            : []),
                    ]}
                />
            </div>
            {error && <ErrorNote>{error}</ErrorNote>}
            <ul hidden={!open}>
                {routes.map((r) => (
                    <RouteRow
                        key={r.id}
                        route={r}
                        projectId={projectId}
                        project={projectId ? undefined : groups.find((g) => g.id === r.project_id)?.name}
                        onEdit={() => onRoute(r)}
                    />
                ))}
                {hidden > 0 && (
                    <li className="py-1 ps-5 pe-3 text-xs text-muted">
                        <Link
                            href={'/domains/' + encodeURIComponent(hostname)}
                            className="underline decoration-dotted underline-offset-2 hover:text-fg"
                        >
                            {tr.others(hidden)}
                        </Link>
                    </li>
                )}
            </ul>
            <ConfirmModal
                open={confirming}
                onOpenChange={setConfirming}
                title={tr.removeHostTitle}
                message={tr.removeHostMessage(hostname, total)}
                confirm={t.common.yesRemove}
                onConfirm={() => changeHost(true)}
            />
        </section>
    );
}

function RouteRow({
    route,
    projectId,
    project,
    onEdit,
}: {
    route: Route;
    projectId?: string;
    project?: string;
    onEdit: () => void;
}) {
    const t = useT();
    const tr = t.routing;
    const can = useCan();
    const [armed, setArmed] = useState(false);
    const address = addressOf(route);
    const remove = useForm({});
    return (
        <li className="flex flex-wrap items-center justify-between gap-x-4 py-0.5 ps-5 pe-3 hover:bg-raised">
            <div className="flex min-w-0 flex-wrap items-center gap-x-3 text-sm">
                <code dir="ltr" className="min-w-28 text-fg [overflow-wrap:anywhere]">
                    {route.path}
                </code>
                <span aria-hidden className="text-muted rtl:-scale-x-100">
                    →
                </span>
                <span className="min-w-0">
                    <Link
                        href={`/projects/${owner(route, projectId)}/apps/${route.app_id}?tab=routing`}
                        className="hover:text-accent hover:underline"
                    >
                        {route.app_name}
                    </Link>
                    {project && <span className="ms-2 text-xs text-muted">{project}</span>}
                </span>
                {route.strip_prefix && <Badge tone="muted">{tr.stripped}</Badge>}
            </div>
            <span className="flex items-center gap-1">
                {armed ? (
                    <>
                        <button
                            type="button"
                            disabled={remove.processing}
                            onClick={() =>
                                remove.delete(
                                    `/projects/${owner(route, projectId)}/routes/${route.id}${back(projectId)}`,
                                    {
                                        preserveScroll: true,
                                    },
                                )
                            }
                            className="h-7 border border-danger/60 px-2 text-xs text-danger transition-colors hover:bg-danger hover:text-bg disabled:opacity-50"
                        >
                            {remove.processing ? t.common.working : t.common.yesRemove}
                        </button>
                        <button
                            type="button"
                            disabled={remove.processing}
                            onClick={() => setArmed(false)}
                            className={rowAction}
                        >
                            {t.common.cancel}
                        </button>
                    </>
                ) : (
                    <>
                        <button
                            type="button"
                            onClick={onEdit}
                            aria-label={`${t.common.edit}: ${address}`}
                            className={rowAction}
                        >
                            {t.common.edit}
                        </button>
                        {can.remove && (
                            <button
                                type="button"
                                onClick={() => setArmed(true)}
                                aria-label={`${tr.removeRoute}: ${address}`}
                                className={cx(rowAction, 'hover:border-danger/60 hover:text-danger')}
                            >
                                {tr.removeRoute}
                            </button>
                        )}
                    </>
                )}
            </span>
        </li>
    );
}

/** One address field does it: "shop.example.com" or "shop.example.com/api", then the app. */
function RouteForm({
    draft,
    projectId,
    groups,
    modes,
    ports,
    onDone,
}: Omit<BoardProps, 'routes'> & { draft: Draft; onDone: () => void }) {
    const t = useT();
    const tr = t.routing;
    const save = useForm({ hostname: '', app_id: '', strip_prefix: false, tls_mode: '' });
    const { route } = draft;
    // On a hostname that already serves "/", the next route is a path of it.
    const start = route ? addressOf(route) : draft.hostname ? draft.hostname + '/' : '';
    const [address, setAddress] = useState(start);
    const [picked, setPicked] = useState(route?.app_id ?? '');
    const [strip, setStrip] = useState(route?.strip_prefix ?? false);
    const [httpOnly, setHttpOnly] = useState(false);
    const apps = groups.flatMap((g) => g.apps);
    // On a project's page a new route starts with one of its apps.
    const target = apps.find((a) => a.id === picked) ?? apps.find((a) => a.project_id === projectId) ?? apps[0];
    const { host, path } = splitAddress(address);
    const existing = Object.hasOwn(modes, host);
    const fresh = !route && !!host && !existing;
    const scheme = (existing ? modes[host] === 'http_only' : httpOnly) ? 'http://' : 'https://';
    const port = scheme === 'http://' ? ports.http : ports.https;
    const suffix = port && port !== (scheme === 'http://' ? 80 : 443) ? ':' + port : '';
    function submit(e: FormEvent) {
        e.preventDefault();
        if (!target) return;
        save.transform(() => ({
            hostname: address,
            app_id: target.id,
            strip_prefix: path !== '/' && strip,
            tls_mode: fresh && httpOnly ? 'http_only' : '',
        }));
        const options = { onSuccess: onDone, preserveScroll: true };
        if (route) save.patch(`/projects/${owner(route, projectId)}/routes/${route.id}${back(projectId)}`, options);
        else save.post(projectId ? `/projects/${projectId}/routes` : '/routing', options);
    }
    if (!apps.length) return <p className="p-5 text-sm text-muted">{tr.noApps}</p>;
    return (
        <form onSubmit={submit} className="space-y-5 p-5">
            <Field
                label={tr.address}
                name="route-address"
                required
                autoFocus
                dir="ltr"
                placeholder="shop.example.com/api"
                list="route-hostnames"
                value={address}
                onChange={(e) => setAddress(e.target.value.trim())}
                autoComplete="off"
                autoCapitalize="none"
                spellCheck={false}
            />
            <datalist id="route-hostnames">
                {Object.keys(modes)
                    .sort()
                    .map((h) => (
                        <option key={h} value={h} />
                    ))}
            </datalist>
            <label className="block space-y-1.5 text-xs text-muted">
                {tr.app}
                <select
                    value={target?.id ?? ''}
                    onChange={(e) => setPicked(e.target.value)}
                    className="block h-9 w-full border border-line bg-bg px-2 text-sm text-fg disabled:opacity-60"
                >
                    {groups.map((g) => (
                        <optgroup key={g.id} label={g.name}>
                            {g.apps.map((a) => (
                                <option key={a.id} value={a.id}>
                                    {a.name}
                                </option>
                            ))}
                        </optgroup>
                    ))}
                </select>
            </label>
            {host && target && (
                <p className="flex flex-wrap items-center gap-2 border border-line bg-bg px-3 py-2 text-xs text-muted">
                    <code dir="ltr" className="text-fg [overflow-wrap:anywhere]">
                        {isWildcard(host) ? '' : scheme}
                        {addressOf({ hostname: host + suffix, path })}
                    </code>
                    <span aria-hidden className="rtl:-scale-x-100">
                        →
                    </span>
                    <span className="text-fg">{target.name}</span>
                </p>
            )}
            {path !== '/' && <CheckOption checked={strip} onChange={setStrip} label={tr.strip} hint={tr.stripHint} />}
            {fresh && <HttpOnlyChoice checked={httpOnly} onChange={setHttpOnly} />}
            {save.hasErrors && <ErrorNote>{Object.values(save.errors)[0]}</ErrorNote>}
            <SheetActions>
                <Button type="submit" disabled={save.processing || !host || !target}>
                    {save.processing ? t.common.saving : route ? t.common.save : tr.add}
                </Button>
                <Button type="button" variant="ghost" onClick={onDone}>
                    {t.common.cancel}
                </Button>
            </SheetActions>
        </form>
    );
}

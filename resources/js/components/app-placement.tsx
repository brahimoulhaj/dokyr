import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { api } from '@/pages/settings/api';
import type { App } from '@/pages/apps/detail-types';
import { useT } from '@/lib/i18n';
import { useCan } from '@/lib/can';
import { appStatus } from '@/lib/format';
import { Badge, ErrorNote, Panel } from './ui';

export type Availability = 'active' | 'pause' | 'drain';
export type Node = {
    id: string;
    version: string;
    hostname: string;
    address: string;
    role: 'manager' | 'worker';
    state: string;
    availability: Availability;
    cpus: number;
    memory_bytes: number;
    architecture: string;
    engine: string;
};

type RuntimeApp = {
    id: string;
    name: string;
    eligible: boolean;
    persistent: boolean;
    locked: boolean;
    runtime: string;
    current: string;
    registry_image: boolean;
    hosts: string[] | null;
    desired_hosts: string[] | null;
};

export const nodesKey = ['docker', 'nodes'] as const;
type Inventory = {
    wireguard_prepare?: string;
    degraded?: string;
    repairing?: string;
    enabled: boolean;
    mode: string;
    replicas: number;
    nodes: Node[];
    apps: RuntimeApp[] | null;
};

export function useServers() {
    const owner = useCan().serverOwner;
    const query = useQuery({
        queryKey: nodesKey,
        queryFn: () => api<Inventory>('/docker/nodes'),
        enabled: owner,
        staleTime: 5000,
        refetchInterval: 15000,
    });
    return { ...query, owner, data: owner ? query.data : undefined };
}

function locations(data: Inventory, app: RuntimeApp) {
    if (app.current === 'standalone') return data.nodes.filter((n) => n.role === 'manager');
    const ids = new Set(app.hosts);
    return data.nodes.filter((n) => ids.has(n.id));
}

export function ServerBadges({ data, id }: { data?: Inventory; id: string }) {
    const t = useT().servers;
    const app = data?.apps?.find((a) => a.id === id);
    if (!data || !app?.current) return null;
    const servers = locations(data, app);
    return (
        <span className="flex flex-wrap gap-1">
            {servers.map((n) => (
                <span
                    key={n.id}
                    dir="ltr"
                    className="max-w-full truncate border border-line bg-raised px-1.5 py-0.5 font-mono text-xs text-muted"
                >
                    {n.hostname || n.id}
                </span>
            ))}
            {!servers.length && <Badge tone="muted">{t.noTasks}</Badge>}
        </span>
    );
}

export function AppPlacement({ app, settings = false }: { app: App; settings?: boolean }) {
    const { data, error, owner } = useServers();
    const labels = useT();
    const t = labels.servers;
    if (!owner) return null;
    if (error)
        return (
            <Panel title={t.placement}>
                <p className="p-4 text-sm text-warn">{t.unavailable}</p>
            </Panel>
        );
    const runtime = data?.apps?.find((a) => a.id === app.id);
    if (!data || !runtime) return null;
    if (settings)
        return (
            <Panel title={t.placement}>
                <p className="border-b border-line px-4 py-3 text-xs text-muted">{t.scope}</p>
                <RuntimeRow app={runtime} nodes={data.nodes} hybrid={data.mode === 'hybrid'} replicas={data.replicas} />
            </Panel>
        );
    if (!runtime.current) return null;
    const standalone = runtime.current === 'standalone';
    const desired = runtime.desired_hosts ?? runtime.hosts ?? [];
    const ids = standalone ? locations(data, runtime).map((n) => n.id) : [...new Set(desired)].sort();
    const status = appStatus(app, false);
    return (
        <Panel title={t.placement} actions={<Badge tone="muted">{standalone ? t.container : 'Swarm'}</Badge>}>
            {!ids.length ? (
                <p className="p-4 text-sm text-muted">{app.desired_state === 'stopped' ? status.label : t.noTasks}</p>
            ) : (
                <div className="overflow-x-auto">
                    <table className="w-full text-start text-xs sm:text-sm max-sm:[&_th]:px-2 max-sm:[&_td]:px-2 max-sm:[&_tr>:nth-child(2)]:hidden">
                        <thead className="text-xs text-muted">
                            <tr>
                                {[t.server, t.role, t.replicas, t.status].map((label) => (
                                    <th key={label} className="px-4 py-2 text-start font-normal">
                                        {label}
                                    </th>
                                ))}
                            </tr>
                        </thead>
                        <tbody>
                            {ids.map((id) => {
                                const node = data.nodes.find((n) => n.id === id);
                                const running = runtime.hosts?.filter((host) => host === id).length ?? 0;
                                const total = desired.filter((host) => host === id).length;
                                const ready = running === total && node?.state === 'ready';
                                return (
                                    <tr key={id} className="border-t border-line">
                                        <td className="break-all px-4 py-3">
                                            <bdi className="font-mono">{node?.hostname || id || t.pending}</bdi>
                                            {node && (
                                                <span className="block text-xs text-muted sm:hidden">
                                                    {t[node.role]}
                                                </span>
                                            )}
                                        </td>
                                        <td className="px-4 py-3">{node ? t[node.role] : '—'}</td>
                                        <td className="px-4 py-3 tabular-nums" dir="ltr">
                                            {standalone ? '—' : running + '/' + total}
                                        </td>
                                        <td className="px-4 py-3">
                                            {standalone ? (
                                                <Badge tone={status.tone}>{status.label}</Badge>
                                            ) : (
                                                <Badge tone={ready ? 'accent' : 'warn'}>
                                                    {ready
                                                        ? labels.format.status.running
                                                        : node && node.state !== 'ready'
                                                          ? t.unavailable
                                                          : t.pending}
                                                </Badge>
                                            )}
                                        </td>
                                    </tr>
                                );
                            })}
                        </tbody>
                    </table>
                </div>
            )}
        </Panel>
    );
}

export function RuntimeRow({
    app,
    nodes,
    hybrid,
    replicas,
}: {
    app: RuntimeApp;
    nodes: Node[];
    hybrid: boolean;
    replicas: number;
}) {
    const ready = (n: Node) => n.state === 'ready' && n.availability === 'active';
    const workers = nodes.filter((n) => n.role === 'worker');
    const hosts = app.hosts?.map((id) => nodes.find((n) => n.id === id)?.hostname || id);
    const spread = Math.max(2, replicas);
    const missing = app.runtime.startsWith('worker:') && !workers.some((n) => app.runtime === 'worker:' + n.id);
    const t = useT().servers;
    const client = useQueryClient();
    const change = useMutation({
        mutationFn: (runtime: string) => api<void>('/docker/runtime/' + app.id, { method: 'PUT', body: { runtime } }),
        onSuccess: () => client.invalidateQueries({ queryKey: nodesKey }),
    });
    return (
        <div className="flex flex-wrap items-center justify-between gap-3 p-4 text-sm">
            <div>
                <strong className="break-all">{app.name}</strong>
                <p className="text-xs text-muted">
                    {t.current} · {app.current === 'swarm' ? 'Swarm' : app.current ? t.container : '—'}
                    {hosts?.length ? ' · ' + hosts.join(', ') : ''}
                </p>
                {app.eligible && !app.registry_image && <p className="text-xs text-muted">{t.imageOnly}</p>}
                {app.locked && <p className="text-xs text-muted">{t.pinned}</p>}
                {!app.eligible && <p className="text-xs text-muted">{t.blocked}</p>}
                {change.error && <ErrorNote>{change.error.message}</ErrorNote>}
            </div>
            <label className="flex flex-wrap items-center gap-2 text-xs">
                {t.next}
                <select
                    className="max-w-full border border-line bg-surface p-2"
                    disabled={app.locked || !app.eligible || change.isPending}
                    value={app.runtime}
                    onChange={(e) => change.mutate(e.target.value)}
                >
                    {(hybrid || app.persistent || !app.eligible) && <option value="standalone">{t.container}</option>}
                    {!app.persistent && <option value="swarm">Swarm · {t.manager}</option>}
                    <option
                        value="spread"
                        disabled={app.persistent || !app.registry_image || nodes.filter(ready).length < spread}
                    >
                        {t.spread} · {spread}
                    </option>
                    {missing && (
                        <option disabled value={app.runtime}>
                            {t.unavailable}
                        </option>
                    )}
                    {workers.map((n) => (
                        <option key={n.id} value={'worker:' + n.id} disabled={!app.registry_image || !ready(n)}>
                            {t.worker} · {n.hostname || n.id}
                            {ready(n) ? '' : ' · ' + t.unavailable}
                        </option>
                    ))}
                </select>
            </label>
        </div>
    );
}

export function ServerPicker({
    value,
    onChange,
    database = false,
    persistent = false,
}: {
    value: string;
    onChange: (value: string) => void;
    database?: boolean;
    persistent?: boolean;
}) {
    const t = useT().servers;
    const { data, owner, error } = useServers();
    if (!owner) return null;
    if (error) return <ErrorNote>{t.unavailable}</ErrorNote>;
    if (!data?.enabled) return null;
    const manager = data.nodes.find((n) => n.role === 'manager');
    const active = (n: Node) => n.state === 'ready' && n.availability === 'active';
    const spread = Math.max(2, data.replicas);
    return (
        <div className="space-y-1">
            <label className="block space-y-1 text-sm">
                <span>{database ? t.dbServer : t.appServer}</span>
                <select
                    className="block w-full min-w-0 border border-line bg-surface p-2"
                    value={value}
                    onChange={(e) => onChange(e.target.value)}
                >
                    <option value="">
                        {manager?.hostname || t.manager} · {t.manager}
                    </option>
                    {!database && !persistent && data.mode === 'hybrid' && (
                        <option value="swarm">Swarm · {t.manager}</option>
                    )}
                    {data.nodes
                        .filter((n) => n.role === 'worker')
                        .map((n) => (
                            <option key={n.id} value={database ? n.id : 'worker:' + n.id} disabled={!active(n)}>
                                {n.hostname || n.id} · {t.worker}
                                {active(n) ? '' : ' · ' + t.unavailable}
                            </option>
                        ))}
                    {!database && !persistent && (
                        <option value="spread" disabled={data.nodes.filter(active).length < spread}>
                            {t.spread} · {spread}
                        </option>
                    )}
                </select>
            </label>
            {(database || persistent) && <p className="text-xs text-muted">{t.pinned}</p>}
            {value && (database || persistent) && <p className="text-xs text-warn">{t.workerAccess}</p>}
        </div>
    );
}

export function DatabaseHost({ worker }: { worker?: string }) {
    const { data } = useServers();
    if (!data?.enabled) return null;
    const host = data.nodes.find((n) => (worker ? n.id === worker : n.role === 'manager'));
    return (
        <span
            className="inline-block max-w-full truncate border border-line px-1.5 align-middle font-mono text-xs"
            dir="ltr"
        >
            {host?.hostname || worker || host?.id}
        </span>
    );
}

import { useMutation, useQueryClient } from '@tanstack/react-query';
import { useRef, useState } from 'react';
import { Button, ConfirmButton, ErrorNote, Field, Panel, QueryState } from '@/components/ui';
import { Sheet } from '@/components/sheet';
import { api } from './api';
import { formatBytes } from '@/lib/format';
import { nodesKey, RuntimeRow, useServers, type Availability, type Node } from '@/components/app-placement';
import { useT } from '@/lib/i18n';

type Plan = { containers: number; overlay: string; resume: boolean };

function SwarmWarning({ text, reason }: { text: string; reason: string }) {
    return (
        <div role="alert" className="space-y-1 border border-warn/60 px-3 py-2 text-xs text-warn">
            <p>{text}</p>
            <p dir="ltr" className="whitespace-pre-line break-words font-mono">
                {reason}
            </p>
        </div>
    );
}

export function ServersSettings() {
    const t = useT().servers;
    const [snapshot, setSnapshot] = useState('');
    const [joining, setJoining] = useState(false);
    const query = useServers();
    if (!query.data || query.error) return <QueryState loading={query.isPending} error={query.error} what={t.title} />;
    if (!query.data.enabled) return <Migration onSuccess={setSnapshot} />;
    const { nodes, mode, replicas } = query.data;
    return (
        <>
            {query.data.degraded && <SwarmWarning text={t.degraded} reason={query.data.degraded} />}
            {query.data.repairing && <SwarmWarning text={t.repairing} reason={query.data.repairing} />}
            <Panel
                title={t.title}
                actions={
                    <Button type="button" onClick={() => setJoining(true)}>
                        {t.add}
                    </Button>
                }
            >
                <p className="border-b border-line px-4 py-3 text-sm text-muted">{t.scope}</p>
                <ul className="divide-y divide-line">
                    {nodes.map((node) => (
                        <NodeRow key={node.id} node={node} />
                    ))}
                </ul>
                <p className="border-t border-line px-4 py-3 text-xs text-muted">{t.help}</p>
            </Panel>
            {snapshot && (
                <p className="break-all text-xs text-muted">
                    {t.snapshot} · <code>{snapshot}</code>
                </p>
            )}
            {query.data.apps && query.data.apps.length > 0 && (
                <Panel title={t.runtimes}>
                    <ul className="divide-y divide-line">
                        {query.data.apps.map((app) => (
                            <li key={app.id}>
                                <RuntimeRow app={app} nodes={nodes} hybrid={mode === 'hybrid'} replicas={replicas} />
                            </li>
                        ))}
                    </ul>
                </Panel>
            )}
            <Sheet open={joining} onOpenChange={setJoining} title={t.add}>
                <div className="space-y-4 p-5 text-sm">
                    {query.data.wireguard_prepare ? (
                        <WireGuardWorker prepare={query.data.wireguard_prepare} />
                    ) : (
                        <>
                            <p>{t.managerStep}</p>
                            <pre className="overflow-x-auto border border-line bg-bg p-3 text-xs">
                                sudo docker swarm join-token worker
                            </pre>
                            <p>{t.workerStep}</p>
                        </>
                    )}
                </div>
            </Sheet>
        </>
    );
}

function NodeRow({ node }: { node: Node }) {
    const t = useT().servers;
    const client = useQueryClient();
    const change = useMutation({
        mutationFn: (availability: Availability) =>
            api<void>('/docker/nodes/' + node.id + '/availability', {
                method: 'PUT',
                body: { availability, version: node.version },
            }),
        onSettled: () => client.invalidateQueries({ queryKey: nodesKey }),
    });
    return (
        <li className="space-y-3 p-4">
            <div className="flex flex-wrap items-center justify-between gap-3">
                <div className="min-w-0 space-y-1">
                    <div className="flex flex-wrap items-center gap-2">
                        <strong className="break-all text-sm">{node.hostname || node.id}</strong>
                        <span className="border border-line px-1.5 text-xs text-muted">{t[node.role]}</span>
                        <span className={node.state === 'ready' ? 'text-xs text-accent' : 'text-xs text-danger'}>
                            {node.state}
                        </span>
                        <span className="text-xs text-muted">{t[node.availability]}</span>
                    </div>
                    <p dir="ltr" className="break-words font-mono text-xs text-muted">
                        {node.address} · {node.cpus} CPU · {formatBytes(node.memory_bytes)} · {node.architecture} ·
                        Docker {node.engine}
                    </p>
                </div>
                {node.role === 'worker' && (
                    <div key={node.version} className="flex flex-wrap gap-2">
                        {node.availability !== 'active' && (
                            <Button
                                type="button"
                                variant="ghost"
                                disabled={change.isPending}
                                onClick={() => change.mutate('active')}
                            >
                                {t.activate}
                            </Button>
                        )}
                        {node.availability === 'active' && (
                            <Button
                                type="button"
                                variant="ghost"
                                disabled={change.isPending}
                                onClick={() => change.mutate('pause')}
                            >
                                {t.pauseAction}
                            </Button>
                        )}
                        {node.availability !== 'drain' && (
                            <ConfirmButton
                                label={t.drainAction}
                                confirm={t.confirm}
                                disabled={change.isPending}
                                pending={change.isPending}
                                onConfirm={() => change.mutate('drain')}
                            />
                        )}
                    </div>
                )}
            </div>
            {change.error && <ErrorNote>{change.error.message}</ErrorNote>}
        </li>
    );
}

function Migration({ onSuccess }: { onSuccess: (snapshot: string) => void }) {
    const t = useT().servers;
    const client = useQueryClient();
    const [wireguard, setWireguard] = useState(false);
    const [address, setAddress] = useState('');
    const [backups, setBackups] = useState(false);
    const check = useMutation({ mutationFn: () => api<Plan>('/docker/migration') });
    const migrate = useMutation({
        mutationFn: () =>
            api<{ snapshot: string }>('/docker/migration', {
                method: 'POST',
                body: { address: wireguard ? '' : address.trim(), wireguard, backups },
            }),
        onSuccess: async ({ snapshot }) => {
            onSuccess(snapshot);
            await client.invalidateQueries({ queryKey: ['docker'] });
        },
    });
    const containers = useT().dockerMetrics.containers;
    const plan = check.data;
    return (
        <Panel title={t.title}>
            <div className="max-w-xl space-y-4 p-4 text-sm">
                <p>{t.standalone}</p>
                {plan && !migrate.error && (
                    <>
                        <p className="text-muted">{t.plan}</p>
                        <p className="font-mono text-xs">
                            {plan.overlay} · {containers} {plan.containers}
                        </p>
                        <label className="flex items-start gap-2">
                            <input
                                className="mt-1"
                                type="checkbox"
                                checked={wireguard}
                                onChange={(e) => setWireguard(e.target.checked)}
                            />
                            {t.wg}
                        </label>
                        {wireguard ? (
                            <p className="text-sm text-muted">{t.wgHint}</p>
                        ) : (
                            <Field
                                name="manager-address"
                                label={t.address}
                                value={address}
                                placeholder="10.0.0.5"
                                dir="ltr"
                                onChange={(e) => setAddress(e.target.value)}
                            />
                        )}
                        <label className="flex items-start gap-2">
                            <input
                                className="mt-1"
                                type="checkbox"
                                checked={backups}
                                onChange={(e) => setBackups(e.target.checked)}
                            />
                            {t.backups}
                        </label>
                        <Button
                            disabled={
                                (!wireguard && !address.trim()) || !backups || migrate.isPending || migrate.isSuccess
                            }
                            onClick={() => migrate.mutate()}
                        >
                            {plan.resume ? t.resume : t.enable}
                            {migrate.isPending && '…'}
                        </Button>
                    </>
                )}
                {(check.error || migrate.error) && <ErrorNote>{(check.error || migrate.error)?.message}</ErrorNote>}
                {(!plan || migrate.error) && (
                    <Button
                        disabled={check.isPending}
                        onClick={() => {
                            migrate.reset();
                            check.mutate();
                        }}
                    >
                        {check.error || migrate.error ? t.retry : t.check}
                        {check.isPending && '…'}
                    </Button>
                )}
            </div>
        </Panel>
    );
}

function Script({ code }: { code: string }) {
    const t = useT().common;
    const area = useRef<HTMLTextAreaElement>(null);
    const [copied, setCopied] = useState('');
    return (
        <div className="space-y-2">
            <textarea
                ref={area}
                dir="ltr"
                readOnly
                className="block w-full border border-line bg-bg p-2 font-mono text-xs"
                rows={5}
                value={code}
                onFocus={(e) => e.target.select()}
            />
            <Button
                variant="ghost"
                onClick={async () => {
                    try {
                        await navigator.clipboard.writeText(code);
                        setCopied(code);
                    } catch {
                        area.current?.select();
                        setCopied(document.execCommand('copy') ? code : '');
                    }
                }}
            >
                {copied === code ? t.copied : t.copy}
            </Button>
        </div>
    );
}

function WireGuardWorker({ prepare }: { prepare: string }) {
    const t = useT().servers;
    const [endpoint, setEndpoint] = useState('');
    const [key, setKey] = useState('');
    const peer = useMutation({
        mutationFn: () =>
            api<{ address: string; command: string }>('/docker/wireguard/peers', {
                method: 'POST',
                body: { endpoint: endpoint.trim(), public_key: key.trim() },
            }),
    });
    return (
        <>
            <p>{t.wgPrepare}</p>
            <Script code={prepare} />
            <Field
                name="wg-endpoint"
                label={t.wgEndpoint}
                dir="ltr"
                value={endpoint}
                disabled={peer.isPending}
                onChange={(e) => {
                    setEndpoint(e.target.value);
                    peer.reset();
                }}
            />
            <Field
                name="wg-public-key"
                label={t.wgKey}
                dir="ltr"
                value={key}
                disabled={peer.isPending}
                onChange={(e) => {
                    setKey(e.target.value);
                    peer.reset();
                }}
            />
            <Button
                disabled={!key.trim() || !endpoint.trim() || peer.isPending || peer.isSuccess}
                onClick={() => peer.mutate()}
            >
                {t.wgAuthorize}
            </Button>
            {peer.error && <ErrorNote>{peer.error.message}</ErrorNote>}
            {peer.data && (
                <>
                    <p>{t.wgToken}</p>
                    <Script code="sudo docker swarm join-token -q worker" />
                    <p>
                        {t.wgJoin} · <code>{peer.data.address}</code>
                    </p>
                    <Script code={peer.data.command} />
                </>
            )}
        </>
    );
}

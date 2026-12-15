import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Link } from '@inertiajs/react';
import { useEffect, useRef, useState } from 'react';
import { toast } from '@yusufceng1z/ding-react';
import { api } from '@/pages/settings/api';
import { useCan } from '@/lib/can';
import { useT } from '../lib/i18n';
import { dnsPath, statusKey, zoneKey, usePowerDNS, useZones, type DNSStatus } from '../lib/powerdns';
import { Button, CheckOption, ErrorNote, Field, Panel } from './ui';
import { ConfirmDialog } from './confirm-dialog';
import { Sheet, SheetActions } from './sheet';

export function PowerDNSPanel() {
    const qc = useQueryClient();
    const { data, error } = usePowerDNS();
    const [logs, setLogs] = useState<'container' | 'provisioning' | null>(null);
    const change = useMutation({
        mutationFn: (enabled: boolean) => api<DNSStatus>(dnsPath, { method: 'PUT', body: { enabled } }),
        onSuccess: (status) => {
            qc.setQueryData(statusKey, { ...data, ...status });
            qc.removeQueries({ queryKey: zoneKey });
        },
    });
    const failure = change.error?.message ?? error?.message ?? data?.error;
    return (
        <Panel
            title="PowerDNS"
            actions={
                <div className="flex flex-wrap gap-2">
                    {data?.operation && (
                        <Button variant="ghost" onClick={() => setLogs('provisioning')}>
                            Provisioning log
                        </Button>
                    )}
                    <Button variant="ghost" onClick={() => setLogs('container')}>
                        PowerDNS logs
                    </Button>
                    {data?.running && (
                        <ConfirmDialog
                            label="Disable"
                            title="Stop PowerDNS?"
                            message="Delegated domains may stop resolving. Move them to another provider first. Zone data will be kept."
                            confirm="Disable"
                            pending={change.isPending}
                            onConfirm={() => change.mutate(false)}
                        />
                    )}
                    {!data?.enabled && (
                        <Button disabled={!data || !!data.step || change.isPending} onClick={() => change.mutate(true)}>
                            {data?.running ? 'Retry connection' : 'Enable PowerDNS'}
                        </Button>
                    )}
                </div>
            }
        >
            <div className="space-y-2 p-4 text-sm text-muted">
                <p className="text-fg">
                    {data?.step ??
                        (data?.enabled ? 'Running' : data?.running ? 'Running · API unavailable' : 'Disabled')}
                </p>
                <p>
                    {data?.local
                        ? 'Local development only. DNS listens on 127.0.0.1:1053. Keep your public delegation unchanged.'
                        : 'Host authoritative DNS on this server. Enabling pulls the image in the background and publishes TCP and UDP port 53. Choose which domains to manage individually.'}
                </p>
                {data && <SharedNameservers status={data} />}
                {logs && <PowerDNSLogs initial={logs} onClose={() => setLogs(null)} />}
                {failure && <ErrorNote>{failure}</ErrorNote>}
            </div>
        </Panel>
    );
}

function SharedNameservers({ status }: { status: DNSStatus }) {
    const t = useT();
    const qc = useQueryClient();
    const hosts = status.nameservers ?? [];
    const [draft, setDraft] = useState<string[] | null>(null);
    const save = useMutation({
        mutationFn: (nameservers: string[]) =>
            api<{ nameservers: string[] }>(dnsPath + '/nameservers', {
                method: 'PUT',
                body: { nameservers },
            }),
        onSuccess: async () => {
            await qc.invalidateQueries({ queryKey: statusKey });
            setDraft(null);
        },
    });
    const editing = draft ?? hosts;
    return (
        <section className="space-y-3 border-t border-line pt-4 text-fg">
            <div className="flex items-center justify-between gap-2">
                <h3 className="font-medium">{t.routing.sharedNS}</h3>
                {!!hosts.length && (
                    <Button
                        variant="ghost"
                        disabled={save.isPending}
                        onClick={() => {
                            save.reset();
                            setDraft(draft ? null : hosts);
                        }}
                    >
                        {draft ? t.common.cancel : t.common.edit}
                    </Button>
                )}
            </div>
            <p className="text-xs leading-relaxed text-muted">{t.routing.sharedHint}</p>
            {!status.local && !!status.server_addresses?.length && (
                <p className="text-xs text-muted">
                    {t.routing.dnsIP} · <code dir="ltr">{status.server_addresses.join(', ')}</code>
                </p>
            )}
            {draft || !hosts.length ? (
                <form
                    className="space-y-3"
                    onSubmit={(e) => {
                        e.preventDefault();
                        save.mutate(editing.map((h) => h.trim()).filter(Boolean));
                    }}
                >
                    <div className="grid gap-3 sm:grid-cols-2">
                        {[0, 1].map((i) => (
                            <Field
                                key={i}
                                name={'ns' + i}
                                label={i ? 'NS 2 (' + t.common.optional + ')' : 'NS 1'}
                                required={!i}
                                dir="ltr"
                                placeholder={i ? 'ns2.example.com' : 'ns.example.com'}
                                disabled={save.isPending}
                                value={editing[i] ?? ''}
                                onChange={(e) => {
                                    const next = [...editing];
                                    next[i] = e.target.value;
                                    setDraft(next);
                                }}
                            />
                        ))}
                    </div>
                    {save.error && <ErrorNote>{save.error.message}</ErrorNote>}
                    <Button disabled={save.isPending || !editing[0]?.trim()}>{t.common.save}</Button>
                </form>
            ) : (
                hosts.map((host) => <CopyDNSValue key={host} value={host} />)
            )}
        </section>
    );
}

type RRSet = { name: string; type: string; ttl: number; records: { content: string; disabled: boolean }[] };
const types = ['A', 'AAAA', 'CNAME', 'MX', 'TXT', 'SRV', 'CAA'];
const hints: Record<string, string> = {
    A: '192.0.2.1',
    AAAA: '2001:db8::1',
    CNAME: 'www.example.com.',
    MX: '10 mail.example.com.',
    TXT: '"verification=value"',
    SRV: '0 5 443 server.example.com.',
    CAA: '0 issue "example.com"',
};

type Nameserver = { host: string; addresses: string[] };

function readNameservers(name: string, sets: RRSet[]): Nameserver[] {
    const normalize = (value: string) => value.toLowerCase().replace(/\.$/, '');
    const values = (host: string, types: string[]) =>
        sets
            .filter((set) => normalize(set.name) === host && types.includes(set.type))
            .flatMap((set) => set.records.filter((r) => !r.disabled).map((r) => r.content));
    return values(normalize(name), ['NS'])
        .map(normalize)
        .sort()
        .map((host) => ({ host, addresses: values(host, ['A', 'AAAA']) }));
}

function CopyDNSValue({ value }: { value: string }) {
    const t = useT();
    return (
        <div className="flex min-w-0 items-center justify-between gap-2">
            <code dir="ltr" className="select-all break-all text-sm">
                {value}
            </code>
            <button
                type="button"
                className="shrink-0 px-1 py-1 text-xs text-accent hover:underline"
                aria-label={t.common.copy + ' ' + value}
                onClick={async () => {
                    try {
                        await navigator.clipboard.writeText(value);
                        toast.success(t.common.copied);
                    } catch {
                        toast.error(t.routing.copyManually);
                    }
                }}
            >
                {t.common.copy}
            </button>
        </div>
    );
}

function RegistrarDetails({ name, sets }: { name: string; sets: RRSet[] }) {
    const tr = useT().routing;
    const servers = readNameservers(name, sets);
    return (
        <section className="space-y-3">
            {!servers.length ? (
                <ErrorNote>{tr.noNS}</ErrorNote>
            ) : (
                <>
                    <div className="grid gap-3 lg:grid-cols-2">
                        {servers.map(({ host, addresses }, i) => (
                            <div key={host} className="space-y-1 border border-line bg-bg p-3">
                                <p className="font-pixel text-xs text-muted">NS {i + 1}</p>
                                <CopyDNSValue value={host} />
                                {addresses.map((ip) => (
                                    <CopyDNSValue key={ip} value={ip} />
                                ))}
                                {!addresses.length && (host === name || host.endsWith('.' + name)) && (
                                    <p className="text-xs text-danger">{tr.missingGlue}</p>
                                )}
                            </div>
                        ))}
                    </div>
                    <p className="text-xs leading-relaxed text-muted">
                        {servers.some((s) => s.host === name || s.host.endsWith('.' + name))
                            ? tr.delegation
                            : tr.externalNS}
                    </p>
                </>
            )}
        </section>
    );
}

export function DomainSetup({ domain, onOpen }: { domain?: string; onOpen?: (name: string, dns: boolean) => void }) {
    const t = useT();
    const tr = t.routing;
    const qc = useQueryClient();
    const owner = useCan().serverOwner;
    const status = usePowerDNS();
    const zones = useZones();
    const [input, setInput] = useState(domain ?? '');
    const [external, setExternal] = useState(!domain);
    const hosts = status.data?.nameservers ?? [];
    const name = input.trim().toLowerCase().replace(/\.$/, '');
    const available = owner && status.data?.enabled;
    const hosted = available && !external;
    const validZone =
        name.length <= 249 &&
        /^(?:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z](?:[a-z0-9-]{0,61}[a-z0-9])?$/.test(name);
    const valid = hosted ? validZone : /^(\*\.)?[a-z0-9-]+(\.[a-z0-9-]+)*$/.test(name);
    const providerDomain = hosts.some((host) => host === name || host.endsWith('.' + name));
    const existing = zones.data?.includes(name);
    const [loadDNS, setLoadDNS] = useState(false);
    const [excluded, setExcluded] = useState<string[]>([]);
    const canImport = !!(hosted && valid && zones.data && !existing && hosts.length && !providerDomain);
    const importing = canImport && loadDNS;
    const preview = useQuery({
        queryKey: ['powerdns', 'discover', name],
        enabled: importing,
        retry: false,
        gcTime: 0,
        staleTime: Infinity,
        queryFn: () =>
            api<{ rrsets: RRSet[]; partial: boolean }>(dnsPath + '/discover?name=' + encodeURIComponent(name)),
    });
    const selected = importing
        ? preview.data?.rrsets.filter((set) => !excluded.includes(set.name + ':' + set.type))
        : [];
    const create = useMutation({
        mutationFn: () =>
            api<{ warning?: string } | null>(dnsPath + '/zones?name=' + encodeURIComponent(name), {
                method: 'POST',
                body: { rrsets: selected },
            }),
        onSuccess: async (result) => {
            if (result?.warning) toast.error(result.warning);
            else toast.success(tr.domainAdded);
            await qc.invalidateQueries({ queryKey: zoneKey });
            onOpen?.(name, true);
        },
    });
    const disabled =
        create.isPending ||
        (importing && (!selected?.length || preview.isFetching)) ||
        (owner && status.isPending) ||
        !valid ||
        (hosted && (!zones.data || (!existing && (!hosts.length || providerDomain))));
    return (
        <form
            className="space-y-5 p-5"
            onSubmit={(e) => {
                e.preventDefault();
                if (disabled) return;
                if (hosted && !existing) create.mutate();
                else onOpen?.(name, !!hosted);
            }}
        >
            {domain ? (
                <p className="break-all font-medium" dir="ltr">
                    {name}
                </p>
            ) : (
                <Field
                    name="domain"
                    label={tr.domainName}
                    autoFocus
                    required
                    dir="ltr"
                    autoComplete="off"
                    spellCheck={false}
                    placeholder="example.com"
                    disabled={create.isPending}
                    value={input}
                    onChange={(e) => {
                        create.reset();
                        setLoadDNS(false);
                        setExcluded([]);
                        setInput(e.target.value);
                    }}
                />
            )}
            {name && !valid && <ErrorNote>{tr.invalidDomain}</ErrorNote>}
            {available && !domain && (
                <CheckOption
                    label={tr.hostDNS}
                    checked={!external}
                    disabled={create.isPending}
                    onChange={(v) => setExternal(!v)}
                />
            )}
            {hosted ? (
                existing ? (
                    <p className="text-sm text-muted">{tr.alreadyHosted}</p>
                ) : (
                    <>
                        {!hosts.length ? (
                            <p className="text-sm text-muted">{tr.configureNS}</p>
                        ) : providerDomain ? (
                            <ErrorNote>{tr.providerDomain}</ErrorNote>
                        ) : (
                            <div className="space-y-2 border border-line bg-bg p-4">
                                <p className="text-xs text-muted">{tr.sharedNS}</p>
                                {hosts.map((host) => (
                                    <CopyDNSValue key={host} value={host} />
                                ))}
                                <p className="text-sm leading-relaxed text-muted">{tr.zoneHint}</p>
                            </div>
                        )}
                        {canImport && (
                            <section className="space-y-2">
                                <CheckOption
                                    label={tr.importDNS}
                                    checked={loadDNS}
                                    disabled={create.isPending}
                                    onChange={(v) => {
                                        create.reset();
                                        setExcluded([]);
                                        setLoadDNS(v);
                                    }}
                                />
                                <p className="text-xs leading-relaxed text-muted">{tr.importHint}</p>
                                {importing && (
                                    <>
                                        {preview.isFetching && <p role="status">{t.common.loading(tr.dnsRecords)}</p>}
                                        {preview.error && <ErrorNote>{preview.error.message}</ErrorNote>}
                                        {preview.data?.partial && <ErrorNote>{tr.partialDNS}</ErrorNote>}
                                        {preview.data &&
                                            (!preview.data.rrsets.length ? (
                                                <p className="text-sm">{tr.emptyDNS}</p>
                                            ) : (
                                                <div className="max-h-64 divide-y divide-line overflow-auto border border-line">
                                                    {preview.data.rrsets.map((set) => {
                                                        const key = set.name + ':' + set.type;
                                                        return (
                                                            <label
                                                                key={key}
                                                                className="flex cursor-pointer items-start gap-2 p-3 text-xs"
                                                            >
                                                                <input
                                                                    type="checkbox"
                                                                    disabled={create.isPending}
                                                                    checked={!excluded.includes(key)}
                                                                    onChange={(e) =>
                                                                        setExcluded(
                                                                            e.target.checked
                                                                                ? excluded.filter((k) => k !== key)
                                                                                : [...excluded, key],
                                                                        )
                                                                    }
                                                                />
                                                                <span dir="ltr" className="min-w-0 break-all">
                                                                    <strong>
                                                                        {set.type} · {set.name}
                                                                    </strong>{' '}
                                                                    · TTL {set.ttl}
                                                                    {set.records.map((r, i) => (
                                                                        <code className="block text-muted" key={i}>
                                                                            {r.content}
                                                                        </code>
                                                                    ))}
                                                                </span>
                                                            </label>
                                                        );
                                                    })}
                                                </div>
                                            ))}
                                        {(preview.error ||
                                            preview.data?.partial ||
                                            preview.data?.rrsets.length === 0) && (
                                            <Button
                                                type="button"
                                                variant="ghost"
                                                disabled={preview.isFetching || create.isPending}
                                                onClick={() => {
                                                    void preview.refetch();
                                                }}
                                            >
                                                {tr.retryDNS}
                                            </Button>
                                        )}
                                    </>
                                )}
                            </section>
                        )}
                        {zones.error && <ErrorNote>{zones.error.message}</ErrorNote>}
                        {create.error && <ErrorNote>{create.error.message}</ErrorNote>}
                    </>
                )
            ) : (
                <p className="text-sm leading-relaxed text-muted">{tr.externalHint}</p>
            )}
            <Button disabled={disabled}>
                {create.isPending
                    ? t.common.working
                    : hosted
                      ? existing
                          ? tr.dnsRecords
                          : domain
                            ? tr.setupDNS
                            : tr.addDomain
                      : tr.continueRoutes}
            </Button>
        </form>
    );
}

export function ZonePanel({ name, mail }: { name: string; mail: boolean }) {
    const qc = useQueryClient();
    const status = usePowerDNS();
    const zones = useZones();
    const tr = useT().routing;
    const [draft, setDraft] = useState<RRSet | null>(null);
    const path = dnsPath + '/zones?name=' + encodeURIComponent(name);
    const active = !!zones.data?.includes(name);
    const zone = useQuery({
        queryKey: [...zoneKey, name],
        enabled: active && !!status.data?.enabled,
        queryFn: () => api<{ rrsets: RRSet[] }>(path),
    });
    const save = useMutation({
        mutationFn: ({ action, set }: { action: 'mail' | 'DELETE' | 'REPLACE'; set?: RRSet }) => {
            if (action === 'mail')
                return api<null>(dnsPath + '/mail?name=' + encodeURIComponent(name), { method: 'POST' });
            return api<null>(path, { method: 'PATCH', body: { ...set, changetype: action } });
        },
        onSuccess: () => {
            setDraft(null);
            toast.success('DNS updated');
        },
        onSettled: () => {
            void qc.invalidateQueries({ queryKey: zoneKey });
        },
    });
    if (!status.data?.enabled)
        return (
            <Panel title="DNS">
                <p className="p-4 text-sm text-muted">
                    Manage records with your DNS provider or{' '}
                    <Link className="text-accent" href="/domains">
                        enable PowerDNS
                    </Link>
                    .
                </p>
            </Panel>
        );
    const sets = zone.data?.rrsets ?? [];
    const error = zones.error ?? zone.error ?? save.error;
    return (
        <Panel
            title="DNS records"
            actions={
                active && (
                    <Button
                        onClick={() => {
                            save.reset();
                            setDraft({ name: '', type: 'A', ttl: 300, records: [] });
                        }}
                    >
                        Add record
                    </Button>
                )
            }
        >
            {error && (
                <div className="p-4">
                    <ErrorNote>{error.message}</ErrorNote>
                </div>
            )}
            {!active && zones.data && <DomainSetup domain={name} />}
            {zone.data && (
                <>
                    <div className="space-y-3 border-b border-line p-4 text-sm">
                        <details>
                            <summary className="cursor-pointer text-accent">{tr.registrarNS}</summary>
                            <RegistrarDetails name={name} sets={sets} />
                        </details>
                        {mail && (
                            <Button
                                variant="ghost"
                                disabled={save.isPending}
                                onClick={() => save.mutate({ action: 'mail' })}
                            >
                                Sync missing mail records
                            </Button>
                        )}
                    </div>
                    <ul className="divide-y divide-line">
                        {sets.map((set) => (
                            <li key={set.name + set.type} className="flex flex-wrap items-center gap-3 p-4 text-sm">
                                <div className="min-w-0 flex-1 space-y-1 break-all" dir="ltr">
                                    <p>
                                        {set.name} <span className="text-accent">{set.type}</span>{' '}
                                        <span className="text-xs text-muted">TTL {set.ttl}</span>
                                    </p>
                                    {set.records.map((r) => (
                                        <p className="text-xs text-muted" key={r.content}>
                                            {r.disabled && <span className="text-warn">Disabled · </span>}
                                            {r.content}
                                        </p>
                                    ))}
                                </div>
                                {types.includes(set.type) && (
                                    <>
                                        <Button
                                            variant="ghost"
                                            onClick={() => {
                                                save.reset();
                                                setDraft(set);
                                            }}
                                        >
                                            Edit
                                        </Button>
                                        <ConfirmDialog
                                            label="Delete"
                                            title="Delete this record set?"
                                            message={'Remove all ' + set.type + ' values for ' + set.name}
                                            confirm="Delete"
                                            disabled={save.isPending}
                                            onConfirm={() => save.mutate({ action: 'DELETE', set })}
                                        />
                                    </>
                                )}
                            </li>
                        ))}
                    </ul>
                </>
            )}
            <Sheet
                open={!!draft}
                onOpenChange={() => setDraft(null)}
                title={draft?.name ? 'Edit record set' : 'Add record'}
            >
                {draft && (
                    <RecordForm
                        name={name}
                        initial={draft}
                        sets={sets}
                        pending={save.isPending}
                        error={save.error}
                        submit={(set) => save.mutate({ action: 'REPLACE', set })}
                    />
                )}
            </Sheet>
        </Panel>
    );
}

function RecordForm({
    name,
    initial,
    sets,
    pending,
    error,
    submit,
}: {
    name: string;
    initial: RRSet;
    sets: RRSet[];
    pending: boolean;
    error: Error | null;
    submit: (set: RRSet) => void;
}) {
    const [host, setHost] = useState(initial.name || '@');
    const [type, setType] = useState(initial.type);
    const [ttl, setTTL] = useState(initial.ttl);
    const [values, setValues] = useState(initial.records.map((r) => r.content).join('\n'));
    const [disabled, setDisabled] = useState(
        () => new Set(initial.records.filter((r) => r.disabled).map((r) => r.content)),
    );
    const contents = [
        ...new Set(
            values
                .split('\n')
                .map((line) => line.trim())
                .filter(Boolean),
        ),
    ];
    const h = host.trim().toLowerCase();
    const fqdn =
        h === '@' || h === name
            ? name + '.'
            : h.endsWith('.')
              ? h
              : h.endsWith('.' + name)
                ? h + '.'
                : h + '.' + name + '.';
    const duplicate = !initial.name && sets.some((s) => s.name === fqdn && s.type === type);
    return (
        <form
            className="space-y-5 p-5"
            onSubmit={(e) => {
                e.preventDefault();
                const records = contents.map((content) => ({ content, disabled: disabled.has(content) }));
                submit({ name: fqdn, type, ttl, records });
            }}
        >
            <Field
                name="host"
                label="Name"
                hint="@ for the domain, or a subdomain such as www"
                value={host}
                disabled={!!initial.name}
                required
                onChange={(e) => setHost(e.target.value)}
            />
            <label className="block text-sm">
                Type
                <select
                    className="mt-2 block w-full border border-line bg-bg p-2"
                    value={type}
                    disabled={!!initial.name}
                    onChange={(e) => setType(e.target.value)}
                >
                    {types.map((t) => (
                        <option key={t}>{t}</option>
                    ))}
                </select>
            </label>
            <Field
                name="ttl"
                label="TTL in seconds"
                type="number"
                min={1}
                required
                value={ttl}
                onChange={(e) => setTTL(Number(e.target.value))}
            />
            <label className="block text-sm">
                Values in DNS format, one per line
                <textarea
                    dir="ltr"
                    className="mt-2 block w-full border border-line bg-bg p-2"
                    rows={5}
                    placeholder={hints[type]}
                    required
                    value={values}
                    onChange={(e) => setValues(e.target.value)}
                />
            </label>
            {contents.map((content) => (
                <label key={content} className="flex items-center gap-2 text-xs">
                    <input
                        type="checkbox"
                        checked={disabled.has(content)}
                        onChange={(e) => {
                            const next = new Set(disabled);
                            if (e.target.checked) next.add(content);
                            else next.delete(content);
                            setDisabled(next);
                        }}
                    />
                    Disable{' '}
                    <span dir="ltr" className="break-all">
                        {content}
                    </span>
                </label>
            ))}
            {duplicate && <ErrorNote>Edit the existing record set to add another value.</ErrorNote>}
            {error && <ErrorNote>{error.message}</ErrorNote>}
            <SheetActions>
                <Button disabled={pending || duplicate || !values.trim()}>Save records</Button>
            </SheetActions>
        </form>
    );
}

type DNSLine = { at: string; text: string };

export function PowerDNSLogs({ initial, onClose }: { initial: 'container' | 'provisioning'; onClose: () => void }) {
    const [source, setSource] = useState(initial);
    const status = usePowerDNS().data;
    const op = status?.operation;
    const provisioning = source === 'provisioning';
    const box = useRef<HTMLPreElement>(null);
    const follow = useRef(true);
    const log = useQuery({
        queryKey: ['powerdns', 'logs', source, op?.id],
        queryFn: () =>
            api<DNSLine[]>(dnsPath + '/logs' + (provisioning ? '?operation=' + encodeURIComponent(op!.id) : '')),
        enabled: !provisioning || !!op,
        retry: false,
        refetchInterval: provisioning ? (status?.step ? 1000 : false) : 2500,
    });
    useEffect(() => {
        if (follow.current && box.current) box.current.scrollTop = box.current.scrollHeight;
    }, [log.data]);
    return (
        <Sheet
            open
            onOpenChange={(open) => {
                if (!open) onClose();
            }}
            title="PowerDNS logs"
        >
            <div className="min-h-0">
                <div className="flex gap-2 border-b border-line p-3">
                    <Button
                        variant={provisioning ? 'primary' : 'ghost'}
                        disabled={!op}
                        onClick={() => {
                            follow.current = true;
                            setSource('provisioning');
                        }}
                    >
                        Provisioning
                    </Button>
                    <Button
                        variant={!provisioning ? 'primary' : 'ghost'}
                        onClick={() => {
                            follow.current = true;
                            setSource('container');
                        }}
                    >
                        Container
                    </Button>
                </div>
                <p className="px-4 py-2 text-xs text-muted">
                    {provisioning ? (status?.step ?? 'Last operation') : 'Last 200 lines · refreshes automatically'}
                </p>
                {log.error && <ErrorNote>{log.error.message}</ErrorNote>}
                <pre
                    ref={box}
                    dir="ltr"
                    aria-live="polite"
                    onScroll={(e) => {
                        const el = e.currentTarget;
                        follow.current = el.scrollHeight - el.clientHeight - el.scrollTop < 24;
                    }}
                    className="min-h-0 flex-1 overflow-auto bg-bg p-4 font-mono text-xs leading-5 whitespace-pre-wrap break-words"
                >
                    {log.data?.length
                        ? log.data.map((line, index) => (
                              <div key={index}>
                                  <span className="text-muted">{new Date(line.at).toLocaleTimeString()} </span>
                                  {line.text}
                              </div>
                          ))
                        : log.isLoading
                          ? 'Loading…'
                          : 'No log entries yet.'}
                </pre>
            </div>
        </Sheet>
    );
}

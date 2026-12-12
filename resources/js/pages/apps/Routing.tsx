import { router, useForm } from '@inertiajs/react';
import { type FormEvent, useEffect, useState } from 'react';

import { ActionsMenu } from '@/components/actions-menu';
import { ConfirmModal } from '@/components/confirm-dialog';
import { Sheet, SheetActions } from '@/components/sheet';
import { Badge, Button, CheckOption, Empty, ErrorNote, Field, HelpTip, Panel } from '@/components/ui';
import { useCan } from '@/lib/can';
import { useT } from '@/lib/i18n';

import type { AppRoute } from './detail-types';

export function AppRouting({ base, routes }: { base: string; routes: AppRoute[] }) {
    const t = useT();
    const can = useCan();
    const [editing, setEditing] = useState<AppRoute | null | undefined>();
    const [removing, setRemoving] = useState<AppRoute>();
    const hosts = Map.groupBy(routes, (route) => route.hostname);
    return (
        <div className="space-y-4">
            <div className="flex flex-wrap items-center justify-between gap-3">
                <p className="text-xs text-muted">{t.routing.appIntro}</p>
                <Button onClick={() => setEditing(null)}>{t.routing.add}</Button>
            </div>
            {hosts.size === 0 ? (
                <Panel>
                    <Empty title={t.routing.appNone}>{t.routing.appNoneHint}</Empty>
                </Panel>
            ) : (
                Array.from(hosts, ([hostname, paths]) => (
                    <Panel key={hostname}>
                        <div className="flex flex-wrap items-center gap-3 border-b border-line px-4 py-2.5">
                            <div className="min-w-0 grow text-sm">
                                {hostname.startsWith('*.') ? (
                                    <span dir="ltr">{hostname}</span>
                                ) : (
                                    <a
                                        href={new URL(paths[0].url).origin}
                                        target="_blank"
                                        rel="noreferrer"
                                        dir="ltr"
                                        className="text-accent hover:underline"
                                    >
                                        {new URL(paths[0].url).host} ↗
                                    </a>
                                )}
                            </div>
                            <DNSStatus endpoint={`${base}/route-hosts/${encodeURIComponent(hostname)}/dns`} />
                            <ActionsMenu
                                ariaLabel={t.routing.actionsFor(hostname)}
                                label={t.routing.actions}
                                items={paths.flatMap((route) => [
                                    {
                                        label: `${t.common.edit}: ${route.hostname}${route.path === '/' ? '' : route.path}`,
                                        onSelect: () => setEditing(route),
                                    },
                                    ...(can.remove
                                        ? [
                                              {
                                                  label: `${t.routing.removeRoute}: ${route.hostname}${route.path === '/' ? '' : route.path}`,
                                                  onSelect: () => setRemoving(route),
                                                  danger: true,
                                              },
                                          ]
                                        : []),
                                ])}
                            />
                        </div>
                        <ul className="divide-y divide-line">
                            {paths.map((route) => (
                                <li key={route.id} className="flex items-center gap-3 px-4 py-2.5 text-xs">
                                    <span className="font-mono" dir="ltr">
                                        {route.path}
                                    </span>
                                    {route.strip_prefix && <span className="text-muted">{t.routing.stripped}</span>}
                                </li>
                            ))}
                        </ul>
                    </Panel>
                ))
            )}
            <Sheet
                open={editing !== undefined}
                onOpenChange={(open) => {
                    if (!open) setEditing(undefined);
                }}
                title={editing ? t.routing.edit : t.routing.add}
            >
                {editing !== undefined && (
                    <RouteForm
                        key={editing?.id ?? 'new'}
                        route={editing}
                        base={base}
                        onClose={() => setEditing(undefined)}
                    />
                )}
            </Sheet>
            <ConfirmModal
                open={!!removing}
                onOpenChange={(open) => {
                    if (!open) setRemoving(undefined);
                }}
                title={t.routing.removeRoute}
                message={removing ? `${removing.hostname}${removing.path}` : ''}
                confirm={t.common.yesRemove}
                onConfirm={() => {
                    if (removing) router.delete(`${base}/routes/${removing.id}`, { preserveScroll: true });
                }}
            />
        </div>
    );
}

function RouteForm({ route, base, onClose }: { route: AppRoute | null; base: string; onClose: () => void }) {
    const t = useT();
    const form = useForm({
        hostname: route ? `${route.hostname}${route.path === '/' ? '' : route.path}` : '',
        strip_prefix: route?.strip_prefix ?? false,
        tls_mode: route?.tls_mode ?? 'auto',
    });
    function submit(event: FormEvent) {
        event.preventDefault();
        if (route) form.patch(`${base}/routes/${route.id}`, { preserveScroll: true, onSuccess: onClose });
        else form.post(`${base}/routes`, { preserveScroll: true, onSuccess: onClose });
    }
    return (
        <form className="gap-5 p-5" onSubmit={submit}>
            <Field
                label={t.routing.address}
                name="hostname"
                dir="ltr"
                required
                maxLength={512}
                hint={t.routing.addressHint}
                value={form.data.hostname}
                onChange={(e) => form.setData('hostname', e.target.value)}
                placeholder="shop.example.com/api"
            />
            <CheckOption
                label={t.routing.strip}
                hint={t.routing.stripHint}
                checked={form.data.strip_prefix}
                onChange={(checked) => form.setData('strip_prefix', checked)}
            />
            {!route && (
                <CheckOption
                    label={t.routing.redirectHttpOnly}
                    hint={t.routing.redirectHttpOnlyHint}
                    checked={form.data.tls_mode === 'http_only'}
                    onChange={(checked) => form.setData('tls_mode', checked ? 'http_only' : 'auto')}
                />
            )}
            {Object.values(form.errors)[0] && <ErrorNote>{Object.values(form.errors)[0]}</ErrorNote>}
            <SheetActions>
                <Button type="submit" disabled={form.processing}>
                    {route ? t.common.save : t.routing.add}
                </Button>
                <Button type="button" variant="ghost" onClick={onClose}>
                    {t.common.cancel}
                </Button>
            </SheetActions>
        </form>
    );
}

function DNSStatus({ endpoint }: { endpoint: string }) {
    const t = useT().dns;
    const [attempt, setAttempt] = useState(0);
    const [result, setResult] = useState<{ addresses: string[]; resolves: boolean } | null>();
    useEffect(() => {
        const request = new AbortController();
        setResult(undefined);
        void fetch(endpoint, { headers: { Accept: 'application/json' }, signal: request.signal })
            .then((response) => {
                if (!response.ok) throw new Error(String(response.status));
                return response.json() as Promise<{ addresses: string[]; resolves: boolean }>;
            })
            .then((data) => {
                if (!request.signal.aborted) setResult(data);
            })
            .catch(() => {
                if (!request.signal.aborted) setResult(null);
            });
        return () => request.abort();
    }, [endpoint, attempt]);

    let label = t.checkingShort;
    let hint = t.checking;
    if (result === null) {
        label = t.checkFailed;
        hint = t.failed;
    } else if (result?.resolves) {
        label = t.unconfirmed;
        hint = t.unknown(result.addresses.join(', '));
    } else if (result) {
        label = t.noRecord;
        hint = t.notResolving;
    }
    return (
        <div className="flex items-center gap-2">
            <Badge tone={result?.resolves ? 'muted' : 'warn'}>{label}</Badge>
            <HelpTip label={t.about}>{hint}</HelpTip>
            <Button
                variant="ghost"
                className="h-8 px-2 text-xs"
                onClick={() => setAttempt((value) => value + 1)}
                disabled={result === undefined}
            >
                {t.checkAgain}
            </Button>
        </div>
    );
}

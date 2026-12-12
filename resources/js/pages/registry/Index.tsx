import { Head, Link, useForm } from '@inertiajs/react';
import { useState, type FormEvent, type ReactNode } from 'react';
import { Sheet, SheetActions } from '@/components/sheet';
import { Badge, Button, ConfirmButton, ErrorNote, Field, Panel, PageHeader } from '@/components/ui';
import { dateTime, timeAgo } from '@/lib/format';
import { useCan } from '@/lib/can';
import { useT } from '@/lib/i18n';
import AppLayout from '@/layouts/AppLayout';
import { BuiltinForm, StateBadge, useRegistry, type RegistrySettings } from '@/components/builtin-registry';
type Registry = { ID: string; Name: string; Server: string; Username: string; CreatedAt: string };
type SheetKind = 'external' | 'builtin' | null;
export default function RegistryIndex({ registries }: { registries: Registry[] | null }) {
    const t = useT(),
        tr = t.registries,
        can = useCan();
    const { settings } = useRegistry();
    const [sheet, setSheet] = useState<SheetKind>(null);
    const builtinOn = settings.enabled && !!settings.domain;
    const canEnable = can.admin && !builtinOn;
    const empty = !builtinOn && !registries?.length;
    return (
        <div className="space-y-6">
            <Head title={tr.title} />
            <PageHeader
                title={tr.title}
                subtitle={tr.listIntro}
                actions={
                    !empty && (
                        <>
                            <Button variant="ghost" onClick={() => setSheet('external')}>
                                {tr.addExternal}
                            </Button>
                            {canEnable && <Button onClick={() => setSheet('builtin')}>{tr.enableBuiltin}</Button>}
                        </>
                    )
                }
            />
            {empty && <EmptyRegistries canEnable={canEnable} onPick={setSheet} />}
            {!empty && (
                <Panel>
                    <ul className="divide-y divide-line">
                        {builtinOn && <BuiltinRow settings={settings} />}
                        {registries?.map((r) => (
                            <ExternalRow key={r.ID} registry={r} />
                        ))}
                    </ul>
                </Panel>
            )}

            <Sheet
                open={sheet === 'external'}
                onOpenChange={(o) => !o && setSheet(null)}
                title={tr.addExternal}
                description={tr.intro}
            >
                <AddExternal onDone={() => setSheet(null)} />
            </Sheet>
            <Sheet
                open={sheet === 'builtin'}
                onOpenChange={(o) => !o && setSheet(null)}
                title={t.builtinRegistry.enableTitle}
                description={t.builtinRegistry.intro}
            >
                <BuiltinForm saved={settings} mode="enable" onDone={() => setSheet(null)} />
            </Sheet>
        </div>
    );
}

/** No registry at all: say what each kind is for, and offer both. */
function EmptyRegistries({ canEnable, onPick }: { canEnable: boolean; onPick: (k: SheetKind) => void }) {
    const tr = useT().registries;
    return (
        <section className="relative overflow-hidden border border-dashed border-line-strong bg-surface px-6 py-14 text-center">
            {/* A faint stack of image layers, the registry's subject. */}
            <div aria-hidden className="mx-auto mb-6 flex w-24 flex-col items-center gap-1">
                <span className="h-2 w-16 border border-line-strong" />
                <span className="h-2 w-20 border border-line-strong" />
                <span className="h-2 w-24 border border-accent/70 bg-accent/10" />
            </div>
            <p className="font-pixel text-sm uppercase">{tr.none}</p>
            <p className="mx-auto mt-3 max-w-md text-sm text-muted">{tr.noneHint}</p>
            <div className="mt-8 flex flex-col items-center justify-center gap-3 sm:flex-row">
                {canEnable && <Button onClick={() => onPick('builtin')}>{tr.enableBuiltin}</Button>}
                <Button variant="ghost" onClick={() => onPick('external')}>
                    {tr.addExternal}
                </Button>
            </div>
        </section>
    );
}

function BuiltinRow({ settings }: { settings: RegistrySettings }) {
    const t = useT();
    const tb = t.builtinRegistry;
    const { tokens, connections } = useRegistry();
    const s3 = connections.find((c) => c.id === settings.s3_connection_id);
    const facts = [
        settings.s3_connection_id ? `${tb.storageShortS3} · ${s3?.name ?? '…'}` : tb.storageShortVolume,
        tb.tokenCount(tokens.length),
        settings.build_cache ? tb.buildCacheOn : null,
        settings.tls_mode === 'http_only' ? t.common.httpOnly : null,
    ].filter(Boolean);
    return (
        <li>
            <Link
                href="/registry/builtin"
                className="group flex flex-wrap items-center justify-between gap-x-6 gap-y-2 px-4 py-4 hover:bg-raised"
            >
                <div className="min-w-0">
                    <p className="flex flex-wrap items-center gap-2 text-sm">
                        <span dir="ltr" className="truncate">
                            {settings.domain}
                        </span>
                        <Badge>{t.registries.builtinBadge}</Badge>
                    </p>
                    <p className="mt-1 text-xs text-muted">{facts.join(' · ')}</p>
                </div>
                <span className="flex items-center gap-3 text-xs text-muted">
                    <StateBadge state={settings.state} />
                    <span className="group-hover:text-fg">
                        {t.registries.manage}{' '}
                        <span className="inline-block transition-transform group-hover:translate-x-0.5 rtl:-scale-x-100">
                            →
                        </span>
                    </span>
                </span>
            </Link>
        </li>
    );
}

function ExternalRow({ registry }: { registry: Registry }) {
    const can = useCan();

    const t = useT();
    const remove = useForm({});
    return (
        <li className="flex flex-wrap items-center justify-between gap-x-6 gap-y-2 px-4 py-4">
            <div className="min-w-0">
                <p className="flex flex-wrap items-center gap-2 text-sm">
                    <span className="truncate">{registry.Name}</span>
                    <Badge tone="muted">{t.registries.externalBadge}</Badge>
                </p>
                <p className="mt-1 text-xs text-muted">
                    <span dir="ltr">
                        {registry.Username}@{registry.Server}
                    </span>{' '}
                    ·{' '}
                    <span title={dateTime(registry.CreatedAt)}>{t.registries.added(timeAgo(registry.CreatedAt))}</span>
                </p>
                {remove.hasErrors && (
                    <p className="text-xs text-danger">{(Object.values(remove.errors) as string[])[0]}</p>
                )}
            </div>
            {can.remove && (
                <ConfirmButton
                    label={t.common.remove}
                    confirm={t.common.yesRemove}
                    pending={remove.processing}
                    onConfirm={() => remove.delete('/registry/' + registry.ID)}
                />
            )}
        </li>
    );
}

export function AddExternal({ onDone }: { onDone: () => void }) {
    const t = useT();
    const tr = t.registries;
    const add = useForm({ server: '', username: '', password: '', name: '' });
    const form = add.data;
    const set = (key: keyof typeof form) => (e: { target: { value: string } }) => add.setData(key, e.target.value);
    return (
        <form
            onSubmit={(e: FormEvent) => {
                e.preventDefault();
                add.post('/registry', { onSuccess: onDone });
            }}
            className="space-y-5 p-5"
        >
            <Field
                label={tr.server}
                name="registry-server"
                required
                dir="ltr"
                placeholder="ghcr.io"
                hint={tr.serverHint}
                value={form.server}
                onChange={set('server')}
                autoComplete="off"
                spellCheck={false}
            />
            <Field
                label={tr.username}
                name="registry-username"
                required
                dir="ltr"
                value={form.username}
                onChange={set('username')}
                autoComplete="off"
                spellCheck={false}
            />
            <Field
                label={tr.password}
                name="registry-password"
                type="password"
                required
                dir="ltr"
                hint={tr.passwordHint}
                value={form.password}
                onChange={set('password')}
                autoComplete="new-password"
            />
            <Field
                label={tr.name}
                name="registry-name"
                maxLength={64}
                value={form.name}
                onChange={set('name')}
                autoComplete="off"
            />
            {add.hasErrors && <ErrorNote>{(Object.values(add.errors) as string[])[0]}</ErrorNote>}
            <SheetActions>
                <Button
                    type="submit"
                    disabled={add.processing || !form.server.trim() || !form.username.trim() || !form.password}
                >
                    {add.processing ? tr.checking : tr.save}
                </Button>
                <Button type="button" variant="ghost" onClick={onDone}>
                    {t.common.cancel}
                </Button>
            </SheetActions>
        </form>
    );
}

RegistryIndex.layout = (page: ReactNode) => <AppLayout>{page}</AppLayout>;

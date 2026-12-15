/**
 * The Domains tab of the Mail page.
 *
 * Props (what `DomainsProps` in handlers/mailview/domains.go returns, spread into the page):
 *
 *   type DomainsTabProps = {
 *       domains: MailDomain[];           // the organisation's mail domains, by name
 *       selected_domain: string;         // id of the open domain ('' with none), from ?domain=
 *       domain_view: DomainView | '';    // its open view, from ?view=
 *       mail_ready: boolean;             // the mail server is installed and ready
 *   };
 *
 * Render it as `<DomainsTab domains={...} selected_domain={...} domain_view={...} mail_ready={...} />`.
 * A domain's records, mailboxes and forwards are read lazily from JSON endpoints.
 */
import { router, useForm, usePage } from '@inertiajs/react';
import { useState, type FormEvent } from 'react';

import { Sheet, SheetActions } from '@/components/sheet';
import { Badge, Button, CheckOption, ConfirmButton, cx, Empty, ErrorNote, Field, Panel } from '@/components/ui';
import { useCan } from '@/lib/can';
import { useT } from '@/lib/i18n';

import { reloadDomains, sendJson, useAction, type MailDomain } from './api';
import DnsRecords from './DnsRecords';
import Forwards from './Forwards';
import Mailboxes from './Mailboxes';

export const domainViews = ['mailboxes', 'forwards', 'dns', 'settings'] as const;
export type DomainView = (typeof domainViews)[number];

export type DomainsTabProps = {
    domains: MailDomain[];
    selected_domain: string;
    domain_view: DomainView | '';
    mail_ready: boolean;
};

/** Opens a domain (and a view of it) by the address, so it can be linked to and survives a reload. */
function open(domain?: string, view?: DomainView) {
    router.get(
        '/mail',
        { tab: 'domains', ...(domain ? { domain } : {}), ...(view ? { view } : {}) },
        {
            preserveScroll: true,
            preserveState: true,
            replace: true,
            only: ['domains', 'selected_domain', 'domain_view'],
        },
    );
}

export default function DomainsTab({ domains, selected_domain, domain_view }: DomainsTabProps) {
    const tm = useT().mail;
    const can = useCan();
    const initial = new URLSearchParams(usePage().url.split('?')[1]).get('add') ?? '';
    const [adding, setAdding] = useState(can.admin && !!initial);
    const selected = domains.find((d) => d.id === selected_domain);

    return (
        <div className="grid gap-6 lg:grid-cols-[16rem_1fr]">
            <Panel
                title={tm.domains}
                actions={
                    can.admin && (
                        <Button type="button" className="h-8 px-3 text-xs" onClick={() => setAdding(true)}>
                            {tm.addDomain}
                        </Button>
                    )
                }
            >
                {domains.length === 0 ? (
                    <Empty title={tm.noDomains} />
                ) : (
                    <ul className="divide-y divide-line">
                        {domains.map((d) => (
                            <li key={d.id}>
                                <button
                                    type="button"
                                    onClick={() => open(d.id)}
                                    aria-current={d.id === selected?.id ? 'page' : undefined}
                                    className={cx(
                                        'block w-full px-4 py-2.5 text-start text-sm',
                                        d.id === selected?.id ? 'bg-accent/10 text-fg' : 'text-muted hover:text-fg',
                                    )}
                                >
                                    <span dir="ltr" className="block truncate">
                                        {d.name}
                                    </span>
                                    <span className="text-xs text-muted">
                                        {d.pending
                                            ? tm.pending
                                            : d.forward_only
                                              ? tm.forwardOnly
                                              : tm.domainCounts(d.accounts, d.forwards)}
                                    </span>
                                </button>
                            </li>
                        ))}
                    </ul>
                )}
            </Panel>
            <div className="min-w-0 space-y-6">
                {selected ? (
                    <Domain key={selected.id} domain={selected} view={domain_view || 'mailboxes'} />
                ) : (
                    domains.length > 0 && <p className="text-sm text-muted">{tm.pickDomain}</p>
                )}
            </div>
            <Sheet
                open={adding}
                onOpenChange={setAdding}
                title={tm.addDomainTitle}
                description={tm.addDomainDescription}
            >
                {adding && <AddDomain initial={initial} onDone={() => setAdding(false)} />}
            </Sheet>
        </div>
    );
}

function AddDomain({ onDone, initial }: { onDone: () => void; initial: string }) {
    const t = useT();
    const tm = t.mail;
    const form = useForm({ name: initial, forward_only: false });

    function submit(e: FormEvent) {
        e.preventDefault();
        form.transform((data) => ({ ...data, name: data.name.trim() }));
        form.post('/mail/domains', {
            preserveScroll: true,
            onSuccess: (page) => {
                const added = (page.props.domains as MailDomain[]).find(
                    (d) => d.name === form.data.name.trim().replace(/\.$/, ''),
                );
                onDone();
                if (added) open(added.id);
            },
        });
    }

    return (
        <form onSubmit={submit} className="space-y-5 p-5">
            <Field
                name="mail-domain"
                dir="ltr"
                label={tm.domainName}
                hint={tm.domainHint}
                placeholder="example.com"
                required
                autoFocus
                value={form.data.name}
                onChange={(e) => form.setData('name', e.target.value.toLowerCase())}
                autoComplete="off"
                spellCheck={false}
            />
            <CheckOption
                checked={form.data.forward_only}
                onChange={(v) => form.setData('forward_only', v)}
                label={tm.forwardOnly}
                hint={tm.forwardOnlyHint}
            />
            {form.errors.name && <ErrorNote>{form.errors.name}</ErrorNote>}
            <SheetActions>
                <Button type="submit" disabled={!form.data.name.trim() || form.processing}>
                    {form.processing ? t.common.working : tm.add}
                </Button>
                <Button type="button" variant="ghost" onClick={onDone}>
                    {t.common.cancel}
                </Button>
            </SheetActions>
        </form>
    );
}

function Domain({ domain, view: wanted }: { domain: MailDomain; view: DomainView }) {
    const tm = useT().mail;
    const can = useCan();
    // A domain waiting for its MX record has only that record to show.
    const views: DomainView[] = domain.pending
        ? ['dns']
        : domainViews.filter((v) => !(domain.forward_only && v === 'mailboxes'));
    const fallback: DomainView = domain.pending ? 'dns' : domain.forward_only ? 'forwards' : 'mailboxes';
    const view = views.includes(wanted) ? wanted : fallback;
    const [removing, setRemoving] = useState(false);
    const label: Record<DomainView, string> = {
        mailboxes: tm.viewMailboxes,
        forwards: tm.viewForwards,
        dns: tm.viewDns,
        settings: tm.viewSettings,
    };

    function remove() {
        setRemoving(true);
        router.delete(`/mail/domains/${domain.id}`, {
            preserveScroll: true,
            onFinish: () => setRemoving(false),
        });
    }

    return (
        <>
            <div className="flex flex-wrap items-center justify-between gap-3">
                <h2 className="flex flex-wrap items-center gap-2 text-base">
                    <span dir="ltr">{domain.name}</span>
                    {domain.pending && <Badge tone="muted">{tm.pending}</Badge>}
                    {domain.forward_only && <Badge tone="muted">{tm.forwardOnly}</Badge>}
                </h2>
                {can.remove && domain.accounts === 0 && (
                    <ConfirmButton
                        label={tm.deleteDomain}
                        confirm={tm.yesDelete}
                        pending={removing}
                        onConfirm={remove}
                    />
                )}
            </div>
            {views.length > 1 && (
                <nav
                    className="flex gap-1 overflow-x-auto overflow-y-hidden border-b border-line"
                    aria-label={domain.name}
                >
                    {views.map((name) => (
                        <button
                            key={name}
                            type="button"
                            onClick={() => open(domain.id, name === fallback ? undefined : name)}
                            aria-current={name === view ? 'page' : undefined}
                            className={cx(
                                'border-b-2 px-3 py-1.5 text-sm whitespace-nowrap',
                                name === view ? 'border-accent text-fg' : 'border-transparent text-muted hover:text-fg',
                            )}
                        >
                            {label[name]}
                        </button>
                    ))}
                </nav>
            )}
            {view === 'mailboxes' && <Mailboxes domain={domain} />}
            {view === 'forwards' && <Forwards domain={domain} />}
            {view === 'dns' && <DnsRecords domain={domain} />}
            {view === 'settings' && <DomainSettings domain={domain} />}
        </>
    );
}

function DomainSettings({ domain }: { domain: MailDomain }) {
    const t = useT();
    const tm = t.mail;
    const can = useCan();
    const [forwardOnly, setForwardOnly] = useState(domain.forward_only);
    const [catchAll, setCatchAll] = useState(domain.catch_all);
    const [saved, setSaved] = useState(false);
    const save = useAction(
        () => sendJson('PUT', `/mail/domains/${domain.id}`, { forward_only: forwardOnly, catch_all: catchAll.trim() }),
        () => {
            setSaved(true);
            reloadDomains();
        },
    );
    const changed = forwardOnly !== domain.forward_only || catchAll.trim() !== domain.catch_all;

    function submit(e: FormEvent) {
        e.preventDefault();
        void save.run();
    }

    return (
        <Panel title={tm.viewSettings}>
            <form onSubmit={submit} className="space-y-5 p-4">
                <CheckOption
                    checked={forwardOnly}
                    onChange={setForwardOnly}
                    disabled={!can.admin}
                    label={tm.forwardOnly}
                    hint={tm.forwardOnlyHint}
                />
                <Field
                    name="mail-catch-all"
                    dir="ltr"
                    type="email"
                    label={tm.catchAll}
                    hint={tm.catchAllHint}
                    placeholder="you@gmail.com"
                    value={catchAll}
                    onChange={(e) => setCatchAll(e.target.value)}
                    disabled={!can.admin}
                    spellCheck={false}
                />
                {save.error && <ErrorNote>{save.error.message}</ErrorNote>}
                {can.admin && (
                    <div className="flex items-center gap-3">
                        <Button type="submit" disabled={!changed || save.pending}>
                            {save.pending ? t.common.working : tm.save}
                        </Button>
                        {saved && !changed && <span className="text-xs text-muted">{tm.settingsSaved}</span>}
                    </div>
                )}
            </form>
        </Panel>
    );
}

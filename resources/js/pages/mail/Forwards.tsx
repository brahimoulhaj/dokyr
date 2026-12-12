import { useState, type FormEvent } from 'react';

import { Sheet, SheetActions } from '@/components/sheet';
import { Button, ConfirmButton, Empty, ErrorNote, Field, Panel, QueryState } from '@/components/ui';
import { useCan } from '@/lib/can';
import { useT } from '@/lib/i18n';

import { reloadDomains, sendJson, useAction, useJson, type MailDomain, type MailForward } from './api';

export default function Forwards({ domain }: { domain: MailDomain }) {
    const tm = useT().mail;
    const can = useCan();
    const forwards = useJson<MailForward[]>(`/mail/domains/${domain.id}/forwards`);
    const [sheet, setSheet] = useState<'new' | MailForward | null>(null);

    function changed() {
        forwards.reload();
        reloadDomains();
    }

    return (
        <Panel
            title={tm.forwards}
            actions={
                can.admin && (
                    <Button type="button" className="h-8 px-3 text-xs" onClick={() => setSheet('new')}>
                        {tm.addForward}
                    </Button>
                )
            }
        >
            <p className="border-b border-line px-4 py-3 text-xs text-muted">{tm.forwardsHint}</p>
            {domain.catch_all && (
                <p className="border-b border-line px-4 py-2 text-sm">
                    <span dir="ltr">{tm.catchAllNow(domain.catch_all)}</span>
                </p>
            )}
            {!forwards.data ? (
                <div className="p-4">
                    <QueryState loading={forwards.pending} error={forwards.error} what={tm.what} />
                </div>
            ) : forwards.data.length === 0 ? (
                <Empty title={tm.noForwards} />
            ) : (
                <ul className="divide-y divide-line">
                    {forwards.data.map((f) => (
                        <ForwardRow key={f.id} forward={f} onEdit={() => setSheet(f)} onChanged={changed} />
                    ))}
                </ul>
            )}
            <Sheet
                open={sheet !== null}
                onOpenChange={(o) => !o && setSheet(null)}
                title={sheet === 'new' ? tm.addForwardTitle : tm.editForward}
            >
                {sheet !== null && (
                    <ForwardForm
                        domain={domain}
                        forward={sheet === 'new' ? undefined : sheet}
                        onDone={(saved) => {
                            setSheet(null);
                            if (saved) changed();
                        }}
                    />
                )}
            </Sheet>
        </Panel>
    );
}

function ForwardRow({
    forward: f,
    onEdit,
    onChanged,
}: {
    forward: MailForward;
    onEdit: () => void;
    onChanged: () => void;
}) {
    const tm = useT().mail;
    const can = useCan();
    const remove = useAction(() => sendJson('DELETE', `/mail/forwards/${f.id}`), onChanged);

    return (
        <li className="flex flex-wrap items-center justify-between gap-x-6 gap-y-2 px-4 py-3">
            <div className="min-w-0 text-sm" dir="ltr">
                <p className="truncate">{f.address}</p>
                <p className="truncate text-xs text-muted">→ {f.to.join(', ')}</p>
                {remove.error && <p className="text-xs text-danger">{remove.error.message}</p>}
            </div>
            {can.admin && (
                <div className="flex items-center gap-2">
                    <Button type="button" variant="ghost" onClick={onEdit}>
                        {tm.edit}
                    </Button>
                    <ConfirmButton
                        label={tm.deleteForward}
                        confirm={tm.yesDeleteForward}
                        pending={remove.pending}
                        onConfirm={() => void remove.run()}
                    />
                </div>
            )}
        </li>
    );
}

function ForwardForm({
    domain,
    forward,
    onDone,
}: {
    domain: MailDomain;
    forward?: MailForward;
    onDone: (saved?: boolean) => void;
}) {
    const t = useT();
    const tm = t.mail;
    const [localPart, setLocalPart] = useState(forward?.local_part ?? '');
    const [to, setTo] = useState(forward?.to.join(', ') ?? '');
    const save = useAction(
        () => {
            const list = to
                .split(/[,\s]+/)
                .map((s) => s.trim())
                .filter(Boolean);
            return forward
                ? sendJson('PUT', `/mail/forwards/${forward.id}`, { to: list })
                : sendJson('POST', `/mail/domains/${domain.id}/forwards`, { local_part: localPart.trim(), to: list });
        },
        () => onDone(true),
    );

    function submit(e: FormEvent) {
        e.preventDefault();
        void save.run();
    }

    return (
        <form onSubmit={submit} className="space-y-5 p-5">
            {forward ? (
                <p className="text-sm">
                    <span className="text-muted">{tm.address}: </span>
                    <span dir="ltr">{forward.address}</span>
                </p>
            ) : (
                <div>
                    <label htmlFor="forward-local" className="mb-1 block text-xs text-muted">
                        {tm.address}
                    </label>
                    <div dir="ltr" className="flex items-center gap-2">
                        <input
                            id="forward-local"
                            required
                            autoFocus
                            value={localPart}
                            onChange={(e) => setLocalPart(e.target.value.toLowerCase())}
                            autoComplete="off"
                            spellCheck={false}
                            placeholder="contact"
                            className="h-9 min-w-0 flex-1 border border-line bg-bg px-3 text-sm outline-none focus:border-accent"
                        />
                        <span className="text-sm text-muted">@{domain.name}</span>
                    </div>
                </div>
            )}
            <Field
                name="forward-to"
                dir="ltr"
                label={tm.forwardTo}
                hint={tm.forwardToHint}
                required
                placeholder="you@gmail.com"
                value={to}
                onChange={(e) => setTo(e.target.value)}
                spellCheck={false}
                autoFocus={!!forward}
            />
            {save.error && <ErrorNote>{save.error.message}</ErrorNote>}
            <SheetActions>
                <Button type="submit" disabled={(!forward && !localPart.trim()) || !to.trim() || save.pending}>
                    {save.pending ? t.common.working : forward ? tm.save : tm.create}
                </Button>
                <Button type="button" variant="ghost" onClick={() => onDone()}>
                    {t.common.cancel}
                </Button>
            </SheetActions>
        </form>
    );
}

import { useState } from 'react';

import { Badge, Button, ErrorNote, Panel, QueryState } from '@/components/ui';
import { useCan } from '@/lib/can';
import { useT } from '@/lib/i18n';

import { reloadDomains, sendJson, useAction, useJson, type MailDomain, type MailRecord } from './api';

type Detail = MailDomain & { records: MailRecord[] };

const purposeOrder = ['mx', 'spf', 'dkim', 'dmarc'];

/** Needed records first, MX, SPF, DKIM then DMARC; the optional ones after, as listed. */
function recordRank(r: MailRecord) {
    const i = purposeOrder.indexOf(r.purpose);
    return i >= 0 ? i : purposeOrder.length;
}

export default function DnsRecords({ domain }: { domain: MailDomain }) {
    const t = useT();
    const tm = t.mail;
    const can = useCan();
    const [checked, setChecked] = useState(false);
    const [showOptional, setShowOptional] = useState(false);
    const verify = useAction(
        () => sendJson('POST', `/mail/domains/${domain.id}/verify`),
        () => reloadDomains(),
    );
    // The server makes the domain's second DKIM key a moment after the domain: read again.
    const fresh = !domain.pending && Date.now() - new Date(domain.verified_at || domain.created_at).getTime() < 30_000;
    const detail = useJson<Detail>(`/mail/domains/${domain.id}${checked ? '?check=1' : ''}`, fresh ? 3000 : undefined);

    const records = [...(detail.data?.records ?? [])].sort((a, b) => recordRank(a) - recordRank(b));
    const optional = records.filter((r) => !r.required).length;
    const shown = showOptional ? records : records.filter((r) => r.required);

    async function verifyNow() {
        setChecked(true);
        await verify.run();
        detail.reload();
    }

    return (
        <Panel
            title={tm.records}
            actions={
                domain.pending ? (
                    can.admin && (
                        <Button
                            type="button"
                            className="h-8 px-3 text-xs"
                            disabled={verify.pending}
                            onClick={() => void verifyNow()}
                        >
                            {verify.pending ? t.common.working : tm.verify}
                        </Button>
                    )
                ) : (
                    <Button
                        type="button"
                        variant="ghost"
                        className="h-8 px-3 text-xs"
                        onClick={() => (checked ? detail.reload() : setChecked(true))}
                    >
                        {checked && detail.pending ? tm.checking : tm.check}
                    </Button>
                )
            }
        >
            <p className="border-b border-line px-4 py-3 text-xs text-muted">
                {domain.pending ? tm.pendingHint : tm.recordsHint}
            </p>
            {verify.error && (
                <div className="border-b border-line px-4 py-3">
                    <ErrorNote>{verify.error.message}</ErrorNote>
                </div>
            )}
            {!detail.data ? (
                <div className="p-4">
                    <QueryState loading={detail.pending} error={detail.error} what={tm.what} />
                </div>
            ) : (
                <div className="overflow-x-auto">
                    <table className="w-full text-sm">
                        <thead className="text-xs text-muted">
                            <tr className="border-b border-line">
                                <th className="px-4 py-2 text-start font-normal">{tm.type}</th>
                                <th className="px-4 py-2 text-start font-normal">{tm.name}</th>
                                <th className="px-4 py-2 text-start font-normal">{tm.value}</th>
                                <th className="px-4 py-2 text-start font-normal" />
                            </tr>
                        </thead>
                        <tbody className="divide-y divide-line">
                            {shown.map((r) => (
                                <RecordRow key={`${r.type} ${r.name} ${r.value}`} record={r} />
                            ))}
                        </tbody>
                    </table>
                    {optional > 0 && (
                        <div className="border-t border-line px-4 py-2">
                            <button
                                type="button"
                                className="text-xs text-accent hover:underline"
                                onClick={() => setShowOptional((v) => !v)}
                            >
                                {showOptional ? tm.hideOptional : tm.showOptional(optional)}
                            </button>
                        </div>
                    )}
                </div>
            )}
        </Panel>
    );
}

function RecordRow({ record: r }: { record: MailRecord }) {
    const t = useT();
    const tm = t.mail;
    const [copied, setCopied] = useState(false);
    const value = r.type === 'MX' ? `${r.priority ?? 10} ${r.value}` : r.value;

    async function copy() {
        try {
            await navigator.clipboard.writeText(r.value);
            setCopied(true);
            setTimeout(() => setCopied(false), 1500);
        } catch {
            /* no clipboard */
        }
    }

    return (
        <tr className="align-top">
            <td className="px-4 py-2 whitespace-nowrap">
                <code>{r.type}</code>
                <span className="block text-[11px] text-muted">{r.required ? tm.required : tm.optional}</span>
            </td>
            <td className="px-4 py-2">
                <code dir="ltr" className="break-all">
                    {r.name}
                </code>
            </td>
            <td className="max-w-md px-4 py-2">
                <code dir="ltr" className="line-clamp-3 break-all" title={value}>
                    {value}
                </code>
                {r.found && r.found.length > 0 && (
                    <p className="mt-1 text-xs text-muted">
                        {tm.found}:{' '}
                        <code dir="ltr" className="break-all">
                            {r.found.join(' · ')}
                        </code>
                    </p>
                )}
            </td>
            <td className="px-4 py-2 text-end whitespace-nowrap">
                {r.status && (
                    <Badge tone={r.status === 'ok' ? 'accent' : r.required ? 'warn' : 'muted'}>
                        {tm.status[r.status] ?? r.status}
                    </Badge>
                )}
                <button type="button" className="ms-2 text-xs text-accent hover:underline" onClick={() => void copy()}>
                    {copied ? t.common.copied : t.common.copy}
                </button>
            </td>
        </tr>
    );
}

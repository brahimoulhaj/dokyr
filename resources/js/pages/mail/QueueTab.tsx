import { router } from '@inertiajs/react';
import { useState } from 'react';

import { Badge, Button, ConfirmButton, Empty, ErrorNote, Panel } from '@/components/ui';
import { dateTime } from '@/lib/format';
import { useT } from '@/lib/i18n';

type QueuedRecipient = {
    address: string;
    state: 'waiting' | 'retrying' | 'failed' | 'delivered';
    error?: string;
    host?: string;
    retries: number;
    expires_at?: string;
};

export type QueuedMessage = {
    id: string;
    from: string;
    created_at: string;
    next_retry?: string;
    size: number;
    recipients: QueuedRecipient[];
};

/** Messages the server has yet to deliver; the page polls the list every 10 seconds. */
export default function QueueTab({ queue, error }: { queue: QueuedMessage[]; error: string }) {
    const tm = useT().mail;
    const [pending, setPending] = useState<string | null>(null);

    function act(kind: 'retry' | 'drop', id: string) {
        const options = {
            preserveScroll: true,
            onStart: () => setPending(`${kind}:${id}`),
            onFinish: () => setPending(null),
        };
        if (kind === 'retry') router.post(`/mail/queue/${id}/retry`, {}, options);
        else router.delete(`/mail/queue/${id}`, options);
    }

    return (
        <Panel title={tm.queue}>
            <p className="border-b border-line px-4 py-3 text-xs text-muted">{tm.queueHint}</p>
            {error && (
                <div className="border-b border-line px-4 py-3">
                    <ErrorNote>{error}</ErrorNote>
                </div>
            )}
            {queue.length === 0 ? (
                !error && <Empty title={tm.queueEmpty} />
            ) : (
                <ul className="divide-y divide-line">
                    {queue.map((m) => (
                        <li key={m.id} className="space-y-2 px-4 py-3 text-sm">
                            <div className="flex flex-wrap items-start justify-between gap-3">
                                <div className="min-w-0">
                                    <p dir="ltr" className="truncate">
                                        {m.from || tm.queueNoSender}
                                    </p>
                                    <p className="text-xs text-muted">
                                        {tm.queueQueued(dateTime(m.created_at))}
                                        {m.next_retry && ` · ${tm.queueNextTry(dateTime(m.next_retry))}`}
                                    </p>
                                </div>
                                <div className="flex shrink-0 gap-2">
                                    <Button
                                        type="button"
                                        variant="ghost"
                                        className="h-7 px-2 text-xs"
                                        disabled={pending === `retry:${m.id}`}
                                        onClick={() => act('retry', m.id)}
                                    >
                                        {tm.queueRetry}
                                    </Button>
                                    <ConfirmButton
                                        label={tm.queueDelete}
                                        confirm={tm.queueYesDelete}
                                        pending={pending === `drop:${m.id}`}
                                        onConfirm={() => act('drop', m.id)}
                                    />
                                </div>
                            </div>
                            <ul className="space-y-1.5 border-s-2 border-line ps-3">
                                {m.recipients.map((r) => (
                                    <li key={r.address} className="text-xs">
                                        <span className="flex flex-wrap items-center gap-2">
                                            <span dir="ltr" className="text-fg">
                                                {r.address}
                                            </span>
                                            <Badge
                                                tone={
                                                    r.state === 'failed'
                                                        ? 'danger'
                                                        : r.state === 'delivered'
                                                          ? 'accent'
                                                          : 'muted'
                                                }
                                            >
                                                {tm.queueState[r.state] ?? r.state}
                                            </Badge>
                                            {r.retries > 0 && (
                                                <span className="text-muted">{tm.queueTries(r.retries)}</span>
                                            )}
                                        </span>
                                        {r.error && (
                                            <span
                                                dir="ltr"
                                                className="mt-0.5 block text-muted [overflow-wrap:anywhere]"
                                            >
                                                {r.host && <span className="text-fg">{r.host}: </span>}
                                                {r.error}
                                            </span>
                                        )}
                                        {r.expires_at && r.state !== 'delivered' && (
                                            <span className="block text-muted">
                                                {tm.queueGivesUp(dateTime(r.expires_at))}
                                            </span>
                                        )}
                                    </li>
                                ))}
                            </ul>
                        </li>
                    ))}
                </ul>
            )}
        </Panel>
    );
}

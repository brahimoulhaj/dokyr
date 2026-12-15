import { listen } from '@/lib/live';
import { useEffect, useRef, useState } from 'react';

import { Button, Panel } from '@/components/ui';
import { duration } from '@/lib/format';
import { useT } from '@/lib/i18n';
import { requestJson } from '@/lib/json';

import type { MailOperation } from './ServerTypes';

type LogLine = { at: string; text: string };

const time = new Intl.DateTimeFormat(undefined, {
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
    hour12: false,
});

/** The last operation's log on the Mail page; open from the start while it runs. */
export default function InstallLog({
    operation,
    open: openFirst = false,
}: {
    operation: MailOperation | null;
    open?: boolean;
}) {
    const tm = useT().mail;
    const [open, setOpen] = useState(openFirst);
    const [lines, setLines] = useState<LogLine[] | null>(null);
    const [error, setError] = useState('');
    const box = useRef<HTMLPreElement>(null);
    const running = !!operation?.running;
    const id = operation?.id;

    useEffect(() => {
        if (!open || !id) return;
        let alive = true;
        let seq = 0;
        const load = async () => {
            const current = ++seq;
            try {
                const next = await requestJson<LogLine[]>('/mail/server/operation/log?id=' + encodeURIComponent(id));
                if (alive && seq === current) {
                    setLines(next);
                    setError('');
                }
            } catch (err) {
                if (alive && seq === current) setError((err as Error).message);
            }
        };
        void load();
        const stop = running ? listen('mail', load) : () => {};
        return () => {
            alive = false;
            stop();
        };
    }, [open, id, running]);

    useEffect(() => {
        if (box.current) box.current.scrollTop = box.current.scrollHeight;
    }, [lines]);

    if (!operation) return null;
    const state = operation.running
        ? tm.operationRunning[operation.action]
        : operation.error
          ? tm.operationFailed[operation.action]
          : tm.operationDone[operation.action];

    return (
        <Panel
            title={tm.setupLog}
            actions={
                <Button
                    type="button"
                    variant="ghost"
                    className="h-7! px-2! text-xs!"
                    onClick={() => setOpen((o) => !o)}
                >
                    {open ? tm.hideLog : tm.showLog}
                </Button>
            }
        >
            <p className="flex flex-wrap items-center gap-x-2 px-4 py-2 text-xs text-muted">
                {operation.running && (
                    <span
                        aria-hidden
                        className="size-3 animate-spin rounded-full border-2 border-line border-t-accent motion-reduce:animate-none"
                    />
                )}
                <span className={operation.error ? 'text-danger' : undefined}>{state}</span>
                <span>
                    · {time.format(new Date(operation.started_at))} ·{' '}
                    {duration(operation.started_at, operation.finished_at ?? null)}
                </span>
            </p>
            {open && error && (
                <p role="alert" className="p-3 text-danger">
                    {error}
                </p>
            )}
            {open && (
                <pre
                    ref={box}
                    dir="ltr"
                    aria-live="polite"
                    className="max-h-80 overflow-auto border-t border-line bg-bg px-4 py-3 font-mono text-xs leading-5 wrap-break-word whitespace-pre-wrap"
                >
                    {lines?.length ? (
                        lines.map((l, i) => (
                            <div key={i}>
                                <span className="text-muted select-none">{time.format(new Date(l.at))} </span>
                                {l.text}
                            </div>
                        ))
                    ) : (
                        <span className="text-muted">{lines === null ? '…' : tm.logEmpty}</span>
                    )}
                </pre>
            )}
        </Panel>
    );
}

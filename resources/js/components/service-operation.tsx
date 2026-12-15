import { useEffect, useRef, useState } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import { chime } from '@yusufceng1z/ding';
import { duration } from '../lib/format';
import { useT } from '../lib/i18n';

type ServiceOperation = {
    id: string;
    running: boolean;
    error?: string;
    step?: string;
    started_at: string;
    finished_at?: string;
};

// A finished operation seen only after the fact still shows if it ended this recently:
// a page reloaded as it ended keeps its toast.
const recentMs = 15_000;

export function useServiceOperation<T extends ServiceOperation>(op: T | null, service: 'mail' | 'powerdns') {
    const qc = useQueryClient();
    const seen = useRef(new Set<string>()); // seen running on this page
    const ended = useRef(new Set<string>()); // their end is handled
    const timer = useRef<ReturnType<typeof setTimeout>>(undefined);
    const [endShown, setEndShown] = useState<string | null>(null);
    const dismiss = (id: string) => setEndShown((cur) => (cur === id ? null : cur));

    useEffect(() => {
        if (!op) return;
        if (op.running) {
            seen.current.add(op.id);
            return;
        }
        if (ended.current.has(op.id)) return;
        ended.current.add(op.id);
        void qc.invalidateQueries({ queryKey: [service] });
        const wasSeen = seen.current.has(op.id);
        if (!wasSeen && Date.now() - new Date(op.finished_at ?? 0).getTime() > recentMs) return;
        if (wasSeen) {
            chime(op.error ? 'error' : 'success', 0.5);
        }
        setEndShown(op.id);
        if (!op.error) {
            clearTimeout(timer.current);
            timer.current = setTimeout(() => dismiss(op.id), 8000);
        }
    }, [op, qc, service]);
    useEffect(() => () => clearTimeout(timer.current), []);

    return { operation: op && (op.running || endShown === op.id) ? op : null, dismiss };
}

export function ServiceOperationCard({
    op,
    title,
    onView,
    onDismiss,
}: {
    op: ServiceOperation;
    title: string;
    onView: () => void;
    onDismiss: (id: string) => void;
}) {
    const t = useT();
    const sub = op.running ? op.step : op.error || duration(op.started_at, op.finished_at ?? null);
    return (
        <li className="pointer-events-auto flex animate-[stack-in_220ms_cubic-bezier(.2,.8,.3,1)] items-center gap-3 bg-fg py-2.5 ps-4 pe-2.5 text-bg shadow-lg shadow-black/40 motion-reduce:animate-none">
            <span aria-hidden className="flex size-5 shrink-0 items-center justify-center">
                {op.running ? (
                    <span className="size-4 animate-spin rounded-full border-2 border-bg/25 border-t-bg motion-reduce:animate-none" />
                ) : (
                    <svg
                        viewBox="0 0 16 16"
                        className={op.error ? 'size-4 text-[#e5484d]' : 'size-4 text-[#12a36b]'}
                        fill="none"
                        stroke="currentColor"
                        strokeWidth="2"
                        strokeLinecap="round"
                        strokeLinejoin="round"
                    >
                        {op.error ? <path d="M4 4l8 8M12 4l-8 8" /> : <path d="M3 8.5l3.2 3.2L13 4.8" />}
                    </svg>
                )}
            </span>
            <span className="min-w-0 flex-1">
                <span className="block truncate text-sm font-medium">{title}</span>
                {sub && (
                    <span className="line-clamp-2 text-xs break-words text-bg/60" dir="auto">
                        {sub}
                    </span>
                )}
            </span>
            <button
                type="button"
                onClick={onView}
                className="shrink-0 bg-bg px-3 py-1 text-xs font-medium text-fg hover:opacity-85"
            >
                {t.mail.viewLog}
            </button>
            {!op.running && (
                <button
                    type="button"
                    onClick={() => onDismiss(op.id)}
                    aria-label={t.overview.dismiss}
                    title={t.overview.dismiss}
                    className="flex size-6 shrink-0 items-center justify-center text-bg/60 hover:bg-bg/10 hover:text-bg"
                >
                    ×
                </button>
            )}
        </li>
    );
}

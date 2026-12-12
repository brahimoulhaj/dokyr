import { router } from '@inertiajs/react';
import { useCallback, useEffect, useState } from 'react';

import { requestJson } from '@/lib/json';

export type MailDomain = {
    id: string;
    name: string;
    accounts: number;
    forwards: number;
    forward_only: boolean;
    pending: boolean;
    catch_all: string;
    created_at: string;
    verified_at?: string;
};

export type MailRecord = {
    name: string;
    type: string;
    value: string;
    priority?: number;
    purpose: string;
    required: boolean;
    status?: 'ok' | 'missing' | 'different';
    found?: string[];
};

export type MailAccount = {
    id: string;
    domain_id: string;
    local_part: string;
    address: string;
    display_name: string;
    quota_mb: number;
    aliases: string[];
    used_mb?: number;
    password?: string;
};

export type MailForward = { id: string; domain_id: string; local_part: string; address: string; to: string[] };

export type AppPassword = { id: string; description: string; created_at: string; secret?: string };

function xsrf(): string {
    const match = document.cookie.match(/(?:^|;\s*)XSRF-TOKEN=([^;]+)/);
    return match ? decodeURIComponent(match[1]) : '';
}

/** A JSON write to the panel; a refusal comes back as an Error carrying the server's message. */
export async function sendJson<T = unknown>(
    method: 'POST' | 'PUT' | 'DELETE',
    url: string,
    body?: unknown,
): Promise<T> {
    const response = await fetch(url, {
        method,
        headers: {
            Accept: 'application/json',
            'X-XSRF-TOKEN': xsrf(),
            ...(body === undefined ? {} : { 'Content-Type': 'application/json' }),
        },
        body: body === undefined ? undefined : JSON.stringify(body),
    });
    const data = await response.json().catch(() => ({}));
    if (!response.ok) throw new Error(data?.message || response.statusText);
    return data as T;
}

/** Reads the domains again, for the counts in the list. */
export const reloadDomains = () => router.reload({ only: ['domains'] });

/** A JSON read that can be read again; `poll` re-reads every so many milliseconds. */
export function useJson<T>(url: string, poll?: number) {
    const [state, setState] = useState<{ url: string; data?: T; error?: Error }>({ url });
    const [attempt, setAttempt] = useState(0);

    useEffect(() => {
        const controller = new AbortController();
        requestJson<T>(url, undefined, controller.signal)
            .then((data) => !controller.signal.aborted && setState({ url, data }))
            .catch((error: Error) => {
                if (!controller.signal.aborted)
                    setState((s) => ({ url, data: s.url === url ? s.data : undefined, error }));
            });
        return () => controller.abort();
    }, [url, attempt]);

    useEffect(() => {
        if (!poll) return;
        const timer = window.setInterval(() => setAttempt((n) => n + 1), poll);
        return () => window.clearInterval(timer);
    }, [poll]);

    const current = state.url === url ? state : { url };
    return {
        data: current.data,
        error: current.error ?? null,
        pending: !current.data && !current.error,
        reload: useCallback(() => setAttempt((n) => n + 1), []),
    };
}

/** A write with its pending and error state. */
export function useAction<A extends unknown[], T>(
    action: (...args: A) => Promise<T>,
    onSuccess?: (result: T, ...args: A) => void,
) {
    const [pending, setPending] = useState(false);
    const [error, setError] = useState<Error | null>(null);
    const run = async (...args: A) => {
        setPending(true);
        setError(null);
        try {
            const result = await action(...args);
            onSuccess?.(result, ...args);
        } catch (e) {
            setError(e instanceof Error ? e : new Error(String(e)));
        } finally {
            setPending(false);
        }
    };
    return { run, pending, error, reset: () => setError(null) };
}

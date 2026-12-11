import { router } from '@inertiajs/react';
import { useEffect } from 'react';

import { postJSON } from '@/lib/passkeys';

export type ResourceChange = {
    resource: string;
    id?: string;
};

type ReverbConfig = {
    key: string;
    host: string;
    port: string;
    scheme: string;
};

function reverbConfig(): ReverbConfig | null {
    const env = import.meta.env as Record<string, string | undefined>;
    const key = env.VITE_REVERB_APP_KEY?.trim();
    if (!key) return null;

    return {
        key,
        host: env.VITE_REVERB_HOST?.trim() || window.location.hostname,
        port: env.VITE_REVERB_PORT?.trim() || (window.location.protocol === 'https:' ? '443' : '8080'),
        scheme: env.VITE_REVERB_SCHEME?.trim() || (window.location.protocol === 'https:' ? 'https' : 'http'),
    };
}

/**
 * Subscribes to the active team's private Reverb channel (`private-teams.{teamId}`) over
 * Reverb's Pusher-compatible WebSocket protocol. When Reverb is not configured or
 * unreachable, it stays quiet and leaves existing polling intact.
 */
export function useTeamLiveUpdates(teamId: string | null | undefined, onEvent?: (change: ResourceChange) => void) {
    useEffect(() => {
        if (!teamId) return;
        const cfg = reverbConfig();
        if (!cfg) return;

        let closed = false;
        let ws: WebSocket | null = null;
        let retryTimer: number | null = null;
        const channel = `private-teams.${teamId}`;

        const connect = () => {
            if (closed) return;
            const proto = cfg.scheme === 'https' ? 'wss' : 'ws';
            const url = `${proto}://${cfg.host}:${cfg.port}/app/${encodeURIComponent(cfg.key)}?protocol=7&client=dokyr&version=1.0`;
            try {
                ws = new WebSocket(url);
            } catch {
                return;
            }

            ws.onmessage = async (msg) => {
                if (closed || typeof msg.data !== 'string') return;
                let frame: { event?: string; data?: string };
                try {
                    frame = JSON.parse(msg.data) as { event?: string; data?: string };
                } catch {
                    return;
                }

                if (frame.event === 'pusher:connection_established' && frame.data) {
                    try {
                        const info = JSON.parse(frame.data) as { socket_id?: string };
                        if (!info.socket_id) return;
                        const auth = await postJSON<{ auth: string }>('/broadcasting/auth', {
                            socket_id: info.socket_id,
                            channel_name: channel,
                        });
                        if (!closed && ws?.readyState === WebSocket.OPEN) {
                            ws.send(
                                JSON.stringify({
                                    event: 'pusher:subscribe',
                                    data: { channel, auth: auth.auth },
                                }),
                            );
                        }
                    } catch {
                        // Reverb or auth rejected; polling remains active.
                    }
                    return;
                }

                if (frame.event === 'pusher:ping' && ws?.readyState === WebSocket.OPEN) {
                    ws.send(JSON.stringify({ event: 'pusher:pong', data: {} }));
                    return;
                }

                if (frame.event === 'resource.changed' && frame.data) {
                    try {
                        const change = JSON.parse(frame.data) as ResourceChange;
                        router.reload({ only: ['sidebar'] });
                        onEvent?.(change);
                    } catch {
                        // Ignore malformed payloads.
                    }
                }
            };

            ws.onclose = () => {
                if (!closed) {
                    retryTimer = window.setTimeout(connect, 5000);
                }
            };
        };

        connect();

        return () => {
            closed = true;
            if (retryTimer !== null) window.clearTimeout(retryTimer);
            ws?.close();
        };
    }, [teamId, onEvent]);
}

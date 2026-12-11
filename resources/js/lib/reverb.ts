import type { LiveChannel, LiveEventHandler, LiveTransport } from '@inertiajs/core';

import { postJSON } from '@/lib/passkeys';

type ReverbConfig = {
    key: string;
    host: string;
    port: string;
    scheme: string;
};

type PusherFrame = {
    event?: string;
    channel?: string;
    data?: string;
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

function wireChannelName(channel: LiveChannel): string {
    if (channel.type === 'private') return `private-${channel.name}`;
    if (channel.type === 'presence') return `presence-${channel.name}`;
    return channel.name;
}

/**
 * Inertia LiveTransport backed by Reverb's Pusher-compatible WebSocket protocol.
 * Opens the socket lazily on the first live-prop subscription, authorizes private/presence
 * channels through `/broadcasting/auth`, and reconnects automatically when dropped.
 */
export function reverbLiveTransport(): LiveTransport {
    let ws: WebSocket | null = null;
    let currentSocketId: string | undefined;
    let retryTimer: number | null = null;
    const channels = new Map<string, Map<string, Set<LiveEventHandler>>>();
    const statusListeners = new Set<(connected: boolean) => void>();

    function notifyStatus(connected: boolean) {
        for (const cb of statusListeners) {
            try {
                cb(connected);
            } catch {
                // Keep other listeners running.
            }
        }
    }

    async function subscribeWireChannel(wireName: string) {
        if (!ws || ws.readyState !== WebSocket.OPEN || !currentSocketId) return;

        const needsAuth = wireName.startsWith('private-') || wireName.startsWith('presence-');
        if (!needsAuth) {
            ws.send(JSON.stringify({ event: 'pusher:subscribe', data: { channel: wireName } }));
            return;
        }

        try {
            const auth = await postJSON<{ auth: string; channel_data?: string }>('/broadcasting/auth', {
                socket_id: currentSocketId,
                channel_name: wireName,
            });
            if (ws?.readyState === WebSocket.OPEN && channels.has(wireName)) {
                ws.send(
                    JSON.stringify({
                        event: 'pusher:subscribe',
                        data: { channel: wireName, auth: auth.auth, channel_data: auth.channel_data },
                    }),
                );
            }
        } catch {
            // Reverb or auth rejected; stay quiet without aborting Inertia swaps.
        }
    }

    function connect() {
        if (ws || channels.size === 0) return;
        const cfg = reverbConfig();
        if (!cfg) return;

        const proto = cfg.scheme === 'https' ? 'wss' : 'ws';
        const url = `${proto}://${cfg.host}:${cfg.port}/app/${encodeURIComponent(cfg.key)}?protocol=7&client=dokyr&version=1.0`;

        let socket: WebSocket;
        try {
            socket = new WebSocket(url);
        } catch {
            return;
        }
        ws = socket;

        socket.onmessage = (msg) => {
            if (ws !== socket || typeof msg.data !== 'string') return;
            let frame: PusherFrame;
            try {
                frame = JSON.parse(msg.data) as PusherFrame;
            } catch {
                return;
            }

            if (frame.event === 'pusher:connection_established' && frame.data) {
                try {
                    const info = JSON.parse(frame.data) as { socket_id?: string };
                    currentSocketId = info.socket_id;
                    notifyStatus(true);
                    for (const wireName of channels.keys()) {
                        void subscribeWireChannel(wireName);
                    }
                } catch {
                    // Ignore malformed handshake.
                }
                return;
            }

            if (frame.event === 'pusher:ping' && socket.readyState === WebSocket.OPEN) {
                socket.send(JSON.stringify({ event: 'pusher:pong', data: {} }));
                return;
            }

            if (!frame.channel || !frame.event) return;
            const handlers = channels.get(frame.channel)?.get(frame.event);
            if (!handlers || handlers.size === 0) return;

            let payload: unknown = frame.data;
            if (typeof frame.data === 'string') {
                try {
                    payload = JSON.parse(frame.data);
                } catch {
                    payload = frame.data;
                }
            }
            for (const handler of handlers) {
                handler(payload);
            }
        };

        socket.onclose = () => {
            if (ws !== socket) return;
            ws = null;
            currentSocketId = undefined;
            notifyStatus(false);
            if (channels.size > 0 && retryTimer === null) {
                retryTimer = window.setTimeout(() => {
                    retryTimer = null;
                    connect();
                }, 5000);
            }
        };
    }

    function maybeDisconnect() {
        if (channels.size > 0) return;
        if (retryTimer !== null) {
            window.clearTimeout(retryTimer);
            retryTimer = null;
        }
        const socket = ws;
        ws = null;
        currentSocketId = undefined;
        socket?.close();
    }

    return {
        subscribe(channel, event, handler) {
            const wireName = wireChannelName(channel);
            let byEvent = channels.get(wireName);
            const firstForChannel = !byEvent;
            if (!byEvent) {
                byEvent = new Map();
                channels.set(wireName, byEvent);
            }
            let handlers = byEvent.get(event);
            if (!handlers) {
                handlers = new Set();
                byEvent.set(event, handlers);
            }
            handlers.add(handler);

            if (!ws) {
                connect();
            } else if (firstForChannel && currentSocketId) {
                void subscribeWireChannel(wireName);
            }

            return () => {
                const currentEvents = channels.get(wireName);
                const currentHandlers = currentEvents?.get(event);
                currentHandlers?.delete(handler);
                if (currentHandlers?.size === 0) {
                    currentEvents?.delete(event);
                }
                if (currentEvents?.size === 0) {
                    channels.delete(wireName);
                    if (ws?.readyState === WebSocket.OPEN) {
                        ws.send(JSON.stringify({ event: 'pusher:unsubscribe', data: { channel: wireName } }));
                    }
                    maybeDisconnect();
                }
            };
        },

        socketId: () => currentSocketId,

        onStatusChange(callback) {
            statusListeners.add(callback);
            return () => {
                statusListeners.delete(callback);
            };
        },
    };
}

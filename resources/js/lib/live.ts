import { router } from '@inertiajs/react';
import { useEffect } from 'react';

type Changes = Record<string, boolean>;

export function listen(topics: string, update: () => void) {
    const names = topics.split(' ');
    function changed(event: Event) {
        const changes = (event as CustomEvent<Changes>).detail;
        if (changes.reconnect || names.some((name) => changes[name])) update();
    }
    window.addEventListener('panel-change', changed);
    return () => window.removeEventListener('panel-change', changed);
}

export function useLiveReload(topics: string, props: string, enabled = true) {
    useEffect(() => {
        if (!enabled) return;
        return listen(topics, () => router.reload({ only: props.split(' '), showProgress: false }));
    }, [topics, props, enabled]);
}

export function usePanelStream(team: string | undefined, overview: boolean) {
    useEffect(() => {
        if (!team) return;
        const stream = new EventSource(overview ? '/live?overview=1' : '/live');
        let connected = false;
        stream.addEventListener('change', (event) => {
            const detail: Changes = JSON.parse(event.data);
            if (detail.connected) {
                detail.reconnect = connected;
                connected = true;
            }
            window.dispatchEvent(new CustomEvent('panel-change', { detail }));
        });
        for (const name of ['host', 'docker']) {
            stream.addEventListener(name, (event) => {
                window.dispatchEvent(new CustomEvent('metric-' + name, { detail: JSON.parse(event.data) }));
            });
        }
        return () => stream.close();
    }, [team, overview]);
}

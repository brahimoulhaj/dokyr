import { listen } from '@/lib/live';
import { useEffect, useState } from 'react';

export type HostMemory = { total: number; used: number; available: number; percent: number };
export type HostInterface = {
    name: string;
    received: number;
    sent: number;
    receive_rate: number | null;
    send_rate: number | null;
    errors: number;
    drops: number;
};
export type HostMetrics = {
    collected_at: string;
    hostname: string;
    os: string;
    arch: string;
    uptime_seconds: number | null;
    cpu: { cores: number; model: string; percent: number | null; load: number[] | null };
    memory: HostMemory | null;
    swap: HostMemory | null;
    disk: (HostMemory & { path: string; inodes_percent: number | null }) | null;
    network: {
        received: number;
        sent: number;
        receive_rate: number | null;
        send_rate: number | null;
        interfaces: HostInterface[];
    } | null;
    history: {
        at: string;
        cpu: number | null;
        memory: number | null;
        receive_rate: number | null;
        send_rate: number | null;
    }[];
    unavailable: string[];
};

export type DockerUsage = { count: number; active: number; size: number | null; reclaimable: number | null };
export type DockerMetrics = {
    mode?: 'standalone' | 'hybrid' | 'swarm';
    checked_at: string;
    collected_at: string | null;
    online: boolean;
    engine: {
        name: string;
        version: string;
        api_version: string;
        os: string;
        architecture: string;
        kernel: string;
        storage_driver: string;
        logging_driver: string;
        cgroup_driver: string;
        cgroup_version: string;
        root_dir: string;
        runtime: string;
        cpus: number;
        memory: number;
        live_restore: boolean;
    } | null;
    containers: { total: number; running: number; paused: number; stopped: number } | null;
    images: number | null;
    networks: number | null;
    storage: { containers: DockerUsage; images: DockerUsage; volumes: DockerUsage; build_cache: DockerUsage } | null;
    storage_at: string | null;
    unavailable: string[];
};

export type AppProblem = {
    app_id: string;
    app_name: string;
    project_id: string;
    project_name: string;
    runtime_state: string;
};

export function useOverviewMetric<T>(kind: string) {
    const [data, setData] = useState<T>();
    useEffect(() => {
        const receive = (event: Event) => setData((event as CustomEvent<T>).detail);
        window.addEventListener('metric-' + kind, receive);
        return () => window.removeEventListener('metric-' + kind, receive);
    }, [kind]);
    return { data, error: null, isPending: data === undefined };
}

export function useLiveData<T>(kind: string, topics: string) {
    const [result, setResult] = useState<{ kind: string; data?: T; error: Error | null }>();

    useEffect(() => {
        const controller = new AbortController();
        let sequence = 0;
        const load = async () => {
            const current = ++sequence;
            try {
                const response = await fetch(kind, {
                    headers: { Accept: 'application/json' },
                    signal: controller.signal,
                });
                if (!response.ok) throw new Error(`HTTP ${response.status}`);
                const data = (await response.json()) as T;
                if (!controller.signal.aborted && sequence === current) setResult({ kind, data, error: null });
            } catch (error) {
                if (!controller.signal.aborted && sequence === current) {
                    setResult((previous) => ({
                        kind,
                        data: previous?.kind === kind ? previous.data : undefined,
                        error: error instanceof Error ? error : new Error(String(error)),
                    }));
                }
            }
        };
        void load();
        const stop = listen(topics, load);
        return () => {
            controller.abort();
            stop();
        };
    }, [kind, topics]);

    const current = result?.kind === kind ? result : undefined;
    return { data: current?.data, error: current?.error ?? null, isPending: current == null };
}

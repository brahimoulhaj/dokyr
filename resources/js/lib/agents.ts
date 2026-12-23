import { useQuery, useQueryClient } from '@tanstack/react-query';
import { useEffect, useRef, useState } from 'react';
import { chime } from '@yusufceng1z/ding';
import { api } from '@/pages/settings/api';
import { listen } from './live';

export type AgentEngine = {
    id: string;
    name: string;
    description: string;
    versions: string[];
    available: boolean;
    providers: string[];
    channels: string[];
    default_cpu: number;
    default_memory_mb: number;
};

export type AgentConfig = {
    provider: string;
    model?: string;
    base_url?: string;
    telegram_enabled?: boolean;
    telegram_users?: string[];
    require_mention?: boolean;
    telegram_reactions?: boolean;
    discord_enabled?: boolean;
    slack_enabled?: boolean;
    extra_yaml?: string;
    daily_budget_usd?: number;
    monthly_budget_usd?: number;
    stop_on_budget?: boolean;
};

export type AgentInstance = {
    id: string;
    org_id: string;
    name: string;
    engine: string;
    version: string;
    config: AgentConfig;
    cpu_limit: number;
    memory_mb: number;
    desired_state: string;
    status: string;
    runtime: string;
    error: string;
    host: string;
    volume: string;
    oauth_callback_url?: string;
    oauth_callback_port: number;
    configured_secrets: Record<string, boolean>;
    created_at: string;
    updated_at: string;
};

export const agentEnginesQuery = {
    queryKey: ['agent-engines'] as const,
    queryFn: () => api<AgentEngine[]>('/agent-engines'),
    staleTime: Infinity,
};

export const agentsQuery = {
    queryKey: ['agents'] as const,
    queryFn: () => api<AgentInstance[]>('/agents'),
    refetchInterval: 10_000,
};

export const agentQuery = (id: string) => ({
    queryKey: ['agents', id] as const,
    queryFn: () => api<AgentInstance>(`/agents/${id}`),
    refetchInterval: 10_000,
});

export type AgentUsageModel = {
    model: string;
    requests: number;
    input_tokens: number;
    cached_tokens: number;
    output_tokens: number;
    total_tokens: number;
    cost_usd: number;
};

export type AgentUsageDay = {
    day: string;
    requests: number;
    total_tokens: number;
    cost_usd: number;
};

export type AgentUsageSummary = {
    range: string;
    requests: number;
    input_tokens: number;
    cached_tokens: number;
    output_tokens: number;
    total_tokens: number;
    cost_usd: number;
    today_cost_usd: number;
    month_cost_usd: number;
    blocked_requests: number;
    by_model: AgentUsageModel[];
    by_day: AgentUsageDay[];
};

export const agentUsageQuery = (id: string, range: '24h' | '7d' | '30d') => ({
    queryKey: ['agent-usage', id, range] as const,
    queryFn: () => api<AgentUsageSummary>(`/agents/${id}/usage?range=${range}`),
    refetchInterval: 10_000,
});

export const agentProviders = [
    {
        id: 'openrouter',
        label: 'OpenRouter',
        placeholder: 'sk-or-v1-…',
        modelHint: 'e.g. anthropic/claude-sonnet-4, google/gemini-2.5-pro',
    },
    { id: 'anthropic', label: 'Anthropic', placeholder: 'sk-ant-…', modelHint: 'e.g. claude-sonnet-4-20250514' },
    { id: 'openai', label: 'OpenAI', placeholder: 'sk-…', modelHint: 'e.g. gpt-4o, o3-mini' },
    { id: 'gemini', label: 'Google Gemini', placeholder: 'AIza…', modelHint: 'e.g. gemini-2.5-pro, gemini-2.5-flash' },
    {
        id: 'custom',
        label: 'Custom (OpenAI-compatible)',
        placeholder: 'API key',
        modelHint: 'Model ID on your endpoint',
    },
] as const;

export function agentEngineLabel(id: string) {
    if (id === 'hermes') return 'Hermes Agent';
    if (id === 'openclaw') return 'OpenClaw';
    return id;
}

export function agentShownStatus(a: AgentInstance) {
    return a.status === 'running' && a.runtime !== 'running' ? a.runtime : a.status;
}

export const agentNeedsAttention = (status: string) => ['failed', 'unavailable', 'missing', 'exited'].includes(status);

export type AgentOperation = {
    id: string;
    agent_id: string;
    org_id: string;
    agent_name: string;
    engine: string;
    action: 'create' | 'update' | 'start' | 'stop' | 'restart' | 'delete';
    running: boolean;
    step: string;
    error?: string;
    started_at: string;
    finished_at?: string;
};

export const agentOperationsQuery = {
    queryKey: ['agent-operations'] as const,
    queryFn: () => api<AgentOperation[]>('/agent-operations'),
};

export function agentOperationTitle(op: AgentOperation): string {
    if (op.running) {
        switch (op.action) {
            case 'create':
                return `Provisioning ${op.agent_name}`;
            case 'update':
                return `Updating ${op.agent_name}`;
            case 'start':
                return `Starting ${op.agent_name}`;
            case 'stop':
                return `Stopping ${op.agent_name}`;
            case 'restart':
                return `Restarting ${op.agent_name}`;
            default:
                return `Updating ${op.agent_name}`;
        }
    }
    if (op.error) return `${op.agent_name} failed`;
    if (op.action === 'stop') return `${op.agent_name} stopped`;
    return `${op.agent_name} is ready`;
}

const recentMs = 15_000;

/** Refetches the agents on this screen when the panel reports a change. A container that dies
 * on its own is no change in the panel, so the queries also refetch on their own. */
export function useLiveAgents() {
    const qc = useQueryClient();
    useEffect(
        () =>
            listen('agents', () => {
                void qc.invalidateQueries({ queryKey: ['agents'] });
                void qc.invalidateQueries({ queryKey: ['agent-operations'] });
            }),
        [qc],
    );
}

/** For the toasts: the operations running now, and those that just ended until they are dismissed. */
export function useAgentOperations() {
    const qc = useQueryClient();
    const q = useQuery(agentOperationsQuery);
    useLiveAgents();
    const seen = useRef(new Set<string>());
    const ended = useRef(new Set<string>());
    const timers = useRef(new Map<string, ReturnType<typeof setTimeout>>());
    const [dismissed, setDismissed] = useState<Set<string>>(() => new Set());

    const dismiss = (id: string) => setDismissed((prev) => new Set(prev).add(id));

    useEffect(() => {
        const list = q.data ?? [];
        for (const op of list) {
            if (op.running) {
                seen.current.add(op.id);
                continue;
            }
            if (ended.current.has(op.id)) continue;
            ended.current.add(op.id);
            void qc.invalidateQueries({ queryKey: ['agents'] });
            const wasSeen = seen.current.has(op.id);
            if (!wasSeen && Date.now() - new Date(op.finished_at ?? 0).getTime() > recentMs) {
                setDismissed((prev) => new Set(prev).add(op.id));
                continue;
            }
            if (wasSeen) {
                chime(op.error ? 'error' : 'success', 0.5);
            }
            if (!op.error && !timers.current.has(op.id)) {
                timers.current.set(
                    op.id,
                    setTimeout(() => {
                        timers.current.delete(op.id);
                        dismiss(op.id);
                    }, 8000),
                );
            }
        }
    }, [q.data, qc]);

    useEffect(
        () => () => {
            for (const t of timers.current.values()) clearTimeout(t);
            timers.current.clear();
        },
        [],
    );

    const operations = (q.data ?? []).filter((op) => op.running || !dismissed.has(op.id));
    return { operations, dismiss };
}

import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Head, Link, router, usePage } from '@inertiajs/react';
import { lazy, Suspense, useState, type ReactNode } from 'react';
import { ResourceMetrics } from '@/components/resource-metrics';
import { Badge, Button, ConfirmButton, ErrorNote, Field, PageHeader, Panel, QueryState, cx } from '@/components/ui';
import {
    agentEngineLabel,
    agentOperationsQuery,
    agentProviders,
    agentQuery,
    agentShownStatus,
    agentUsageQuery,
    type AgentInstance,
} from '@/lib/agents';
import { api } from '../settings/api';
import AppLayout from '@/layouts/AppLayout';
import { useCan } from '@/lib/can';
import { withToast } from '@/lib/toasts';
import { AgentStatus, activeChannels } from './Index';

const ContainerTerminal = lazy(() => import('@/components/container-terminal'));

const agentTabs = ['overview', 'usage', 'config', 'logs', 'metrics', 'terminal', 'settings'] as const;
type AgentTab = (typeof agentTabs)[number];

const tabLabels: Record<AgentTab, string> = {
    overview: 'Overview',
    usage: 'Usage & Budget',
    config: 'Configuration',
    logs: 'Logs',
    metrics: 'Metrics',
    terminal: 'Terminal',
    settings: 'Settings',
};

export default function AgentShow({ id }: { id: string }) {
    return <AgentPage key={id} agentId={id} />;
}

AgentShow.layout = (page: ReactNode) => <AppLayout>{page}</AppLayout>;

function AgentPage({ agentId }: { agentId: string }) {
    const can = useCan();
    const requested = new URLSearchParams(usePage().url.split('?')[1]).get('tab');
    const tab = agentTabs.find((name) => name === requested) ?? 'overview';
    const agent = useQuery(agentQuery(agentId));
    const ops = useQuery(agentOperationsQuery);
    const qc = useQueryClient();
    const activeOp = ops.data?.find((o) => o.agent_id === agentId && o.running);

    const action = useMutation({
        mutationFn: (op: 'start' | 'stop' | 'restart') =>
            withToast(() => api<AgentInstance>(`/agents/${agentId}/${op}`, { method: 'POST' }), {
                loading: `${op[0].toUpperCase()}${op.slice(1)}ing ${agent.data?.name ?? 'agent'}…`,
                success: `Agent ${op} requested`,
                error: `Could not ${op} agent`,
            }),
        onSettled: () => {
            void qc.invalidateQueries({ queryKey: ['agents'] });
            void qc.invalidateQueries({ queryKey: ['agent-operations'] });
        },
    });

    const a = agent.data;
    const shown = a ? agentShownStatus(a) : '';
    const busy = action.isPending || a?.status === 'provisioning' || a?.status === 'stopping';
    const ready = a?.status === 'running' && a.runtime === 'running' && a.desired_state === 'running';
    const active = !!a && ['running', 'restarting', 'paused'].includes(a.runtime);

    return (
        <div className="space-y-6">
            <Head title={a?.name ?? 'AI Agent'} />
            <PageHeader
                title={
                    <>
                        {a?.name ?? 'AI Agent'}
                        {a && <AgentStatus value={shown} />}
                    </>
                }
                crumbs={
                    <Link href="/agents" className="hover:text-fg">
                        AI Agents
                    </Link>
                }
                subtitle={a && `${agentEngineLabel(a.engine)} ${a.version} · Isolated workspace`}
                actions={
                    a && (
                        <div className="flex items-center gap-2">
                            <Button variant="ghost" disabled={busy || ready} onClick={() => action.mutate('start')}>
                                Start
                            </Button>
                            <ConfirmButton
                                variant="ghost"
                                label="Stop"
                                confirm="Stop agent?"
                                disabled={busy || (!active && a.desired_state === 'stopped')}
                                pending={action.isPending}
                                onConfirm={() => action.mutate('stop')}
                            />
                            <ConfirmButton
                                variant="ghost"
                                label="Restart"
                                confirm="Restart agent?"
                                disabled={busy || !active}
                                pending={action.isPending}
                                onConfirm={() => action.mutate('restart')}
                            />
                        </div>
                    )
                }
            />

            <QueryState loading={agent.isPending} error={agent.error} what="AI Agent" />
            {action.error && <ErrorNote>{action.error.message}</ErrorNote>}
            {a?.error && <ErrorNote>{a.error}</ErrorNote>}
            {activeOp && (
                <div className="flex items-center gap-3 border border-warn/40 bg-raised px-4 py-3 text-sm">
                    <span
                        aria-hidden
                        className="size-4 shrink-0 animate-spin rounded-full border-2 border-line border-t-warn"
                    />
                    <span className="min-w-0 flex-1 truncate">{activeOp.step || 'Working…'}</span>
                </div>
            )}

            {a && (
                <>
                    <nav aria-label="Agent sections" className="flex gap-4 overflow-x-auto border-b border-line">
                        {agentTabs.map((key) => (
                            <Link
                                key={key}
                                href={`/agents/${agentId}?tab=${key}`}
                                aria-current={tab === key ? 'page' : undefined}
                                className={cx(
                                    'border-b-2 px-1 py-2 text-sm whitespace-nowrap',
                                    tab === key
                                        ? 'border-accent text-accent'
                                        : 'border-transparent text-muted hover:text-fg',
                                )}
                            >
                                {tabLabels[key]}
                            </Link>
                        ))}
                    </nav>

                    {tab === 'overview' && <AgentOverview a={a} />}
                    {tab === 'usage' && <AgentUsageView a={a} />}
                    {tab === 'config' && <AgentConfigForm key={a.updated_at} a={a} busy={busy} />}
                    {tab === 'logs' && <AgentLogs id={a.id} />}
                    {tab === 'metrics' && <ResourceMetrics endpoint={`/settings/data/agents/${a.id}/metrics`} />}
                    <div className={tab === 'terminal' ? undefined : 'hidden'}>
                        <Suspense fallback={<div className="p-4 text-xs text-muted">Loading terminal…</div>}>
                            <ContainerTerminal
                                targetId={a.id}
                                targetName={a.name}
                                endpoint={`/ws/agents/${a.id}/terminal`}
                                available={ready}
                                visible={tab === 'terminal'}
                            />
                        </Suspense>
                    </div>
                    {tab === 'settings' && (
                        <div className="space-y-5">
                            <Panel title="Persistent workspace">
                                <div className="space-y-2 p-4 text-xs text-muted">
                                    <p>
                                        This agent runs in its own isolated container with Docker volume{' '}
                                        <code className="text-fg">{a.volume}</code> mounted at{' '}
                                        <code className="text-fg">/opt/data</code>.
                                    </p>
                                    <p>
                                        Your agent's memory, skills, project files, and config live inside this volume
                                        and persist across restarts and upgrades.
                                    </p>
                                </div>
                            </Panel>
                            {can.remove && <RemoveAgent a={a} busy={busy} />}
                        </div>
                    )}
                </>
            )}
        </div>
    );
}

function Detail({ label, children }: { label: string; children: ReactNode }) {
    return (
        <div className="min-w-0">
            <dt className="mb-1 text-xs text-muted">{label}</dt>
            <dd className="break-all">{children}</dd>
        </div>
    );
}

function AgentOverview({ a }: { a: AgentInstance }) {
    const channels = activeChannels(a.config);
    return (
        <div className="space-y-5">
            <Panel title="Availability &amp; runtime">
                <dl className="grid gap-x-6 gap-y-4 p-4 text-sm sm:grid-cols-2 xl:grid-cols-3">
                    <Detail label="Engine">
                        {agentEngineLabel(a.engine)} ({a.version})
                    </Detail>
                    <Detail label="Runtime">
                        <AgentStatus value={a.runtime} />
                    </Detail>
                    <Detail label="Desired state">
                        <Badge tone="muted">{a.desired_state}</Badge>
                    </Detail>
                    <Detail label="LLM provider">
                        {a.config.provider}
                        {a.config.model ? ` · ${a.config.model}` : ' (default model)'}
                    </Detail>
                    <Detail label="Channels">
                        {channels.length > 0 ? (
                            <span className="flex flex-wrap gap-1.5">
                                {channels.map((c) => (
                                    <Badge key={c} tone="accent">
                                        {c}
                                    </Badge>
                                ))}
                            </span>
                        ) : (
                            <span className="text-muted">None configured</span>
                        )}
                    </Detail>
                    <Detail label="API key">
                        {a.configured_secrets.api_key ? (
                            <Badge tone="accent">Configured</Badge>
                        ) : (
                            <Badge tone="warn">Missing</Badge>
                        )}
                    </Detail>
                    <Detail label="CPU limit">{a.cpu_limit ? `${a.cpu_limit} cores` : 'Unlimited'}</Detail>
                    <Detail label="Memory limit">{a.memory_mb ? `${a.memory_mb} MiB` : 'Unlimited'}</Detail>
                    <Detail label="Container / Volume">
                        <span className="block font-mono text-xs">{a.host}</span>
                        <span className="block font-mono text-xs text-muted">{a.volume}</span>
                    </Detail>
                </dl>
            </Panel>
            {a.config.telegram_enabled && (
                <Panel title="Telegram connection">
                    <div className="space-y-2 p-4 text-xs text-muted">
                        <p>
                            Telegram uses outbound long-polling — no inbound ports or webhooks are required. Open your
                            bot on Telegram and send a message to start working with{' '}
                            <strong className="text-fg">{a.name}</strong>.
                        </p>
                        {a.config.telegram_users && a.config.telegram_users.length > 0 && (
                            <p>
                                Allowed Telegram user IDs:{' '}
                                <code className="text-fg">{a.config.telegram_users.join(', ')}</code>
                            </p>
                        )}
                    </div>
                </Panel>
            )}
            {a.oauth_callback_url && <OAuthCallbackInfo url={a.oauth_callback_url} port={a.oauth_callback_port} />}
        </div>
    );
}

function OAuthCallbackInfo({ url, port }: { url: string; port: number }) {
    const [copied, setCopied] = useState(false);
    return (
        <Panel title="Public OAuth callback URL">
            <div className="space-y-3 p-4 text-xs text-muted">
                <p>
                    Fixed, unguessable HTTPS callback for remote OAuth sign-ins (Composio, Notion, Linear, Slack, Teams,
                    MCP OAuth 2.1). Works from your phone or teammates without signing into Dokyr. Forwards to port{' '}
                    <code className="text-fg">{port}</code> inside this agent and is injected as{' '}
                    <code className="text-fg">DOKYR_OAUTH_CALLBACK_URL</code>.
                </p>
                <div className="flex items-start gap-2">
                    <code
                        dir="ltr"
                        className="min-w-0 flex-1 break-all border border-line bg-bg p-2.5 text-xs text-fg select-all"
                    >
                        {url}
                    </code>
                    <Button
                        variant="ghost"
                        onClick={async () => {
                            try {
                                await navigator.clipboard.writeText(url);
                                setCopied(true);
                                setTimeout(() => setCopied(false), 2000);
                            } catch {
                                /* ignore */
                            }
                        }}
                    >
                        {copied ? 'Copied' : 'Copy'}
                    </Button>
                </div>
            </div>
        </Panel>
    );
}

function AgentConfigForm({ a, busy }: { a: AgentInstance; busy: boolean }) {
    const qc = useQueryClient();
    const [provider, setProvider] = useState(a.config.provider || 'openrouter');
    const [model, setModel] = useState(a.config.model ?? '');
    const [baseUrl, setBaseUrl] = useState(a.config.base_url ?? '');
    const [apiKey, setApiKey] = useState('');

    const [cpu, setCpu] = useState(String(a.cpu_limit ?? 2));
    const [memory, setMemory] = useState(String(a.memory_mb ?? 2048));

    const [telegramEnabled, setTelegramEnabled] = useState(!!a.config.telegram_enabled);
    const [telegramToken, setTelegramToken] = useState('');
    const [telegramUsers, setTelegramUsers] = useState((a.config.telegram_users ?? []).join(', '));
    const [requireMention, setRequireMention] = useState(!!a.config.require_mention);
    const [telegramReactions, setTelegramReactions] = useState(!!a.config.telegram_reactions);

    const [discordEnabled, setDiscordEnabled] = useState(!!a.config.discord_enabled);
    const [discordToken, setDiscordToken] = useState('');

    const [slackEnabled, setSlackEnabled] = useState(!!a.config.slack_enabled);
    const [slackBotToken, setSlackBotToken] = useState('');
    const [slackAppToken, setSlackAppToken] = useState('');

    const [extraYaml, setExtraYaml] = useState(a.config.extra_yaml ?? '');
    const [dailyBudget, setDailyBudget] = useState(a.config.daily_budget_usd ? String(a.config.daily_budget_usd) : '');
    const [monthlyBudget, setMonthlyBudget] = useState(
        a.config.monthly_budget_usd ? String(a.config.monthly_budget_usd) : '',
    );
    const [stopOnBudget, setStopOnBudget] = useState(!!a.config.stop_on_budget);

    const providerMeta = agentProviders.find((p) => p.id === provider) ?? agentProviders[0];

    const save = useMutation({
        mutationFn: () => {
            const secrets: Record<string, string> = {};
            if (apiKey.trim()) secrets.api_key = apiKey.trim();
            if (telegramToken.trim()) secrets.telegram_bot_token = telegramToken.trim();
            if (discordToken.trim()) secrets.discord_bot_token = discordToken.trim();
            if (slackBotToken.trim()) secrets.slack_bot_token = slackBotToken.trim();
            if (slackAppToken.trim()) secrets.slack_app_token = slackAppToken.trim();

            return withToast(
                () =>
                    api<AgentInstance>(`/agents/${a.id}`, {
                        method: 'PATCH',
                        body: {
                            cpu_limit: Number(cpu) || 0,
                            memory_mb: Number(memory) || 0,
                            config: {
                                provider,
                                model: model.trim(),
                                base_url: provider === 'custom' ? baseUrl.trim() : '',
                                telegram_enabled: telegramEnabled,
                                telegram_users: telegramUsers
                                    .split(/[\s,]+/)
                                    .map((s) => s.trim())
                                    .filter(Boolean),
                                require_mention: requireMention,
                                telegram_reactions: telegramReactions,
                                discord_enabled: discordEnabled,
                                slack_enabled: slackEnabled,
                                extra_yaml: extraYaml,
                                daily_budget_usd: Number(dailyBudget) || 0,
                                monthly_budget_usd: Number(monthlyBudget) || 0,
                                stop_on_budget: stopOnBudget,
                            },
                            secrets,
                        },
                    }),
                {
                    loading: 'Applying configuration…',
                    success: 'Configuration saved and applied',
                    error: 'Could not save configuration',
                },
            );
        },
        onSuccess: (next) => {
            qc.setQueryData(agentQuery(a.id).queryKey, next);
            void qc.invalidateQueries({ queryKey: ['agents'] });
            void qc.invalidateQueries({ queryKey: ['agent-operations'] });
        },
    });

    return (
        <form
            className="space-y-5"
            onSubmit={(e) => {
                e.preventDefault();
                save.mutate();
            }}
        >
            <Panel title="LLM Provider">
                <div className="max-w-xl space-y-4 p-4">
                    <label className="block space-y-1.5 text-xs text-muted">
                        <span>Provider</span>
                        <select
                            className="h-9 w-full border border-line bg-bg px-3 text-sm text-fg"
                            value={provider}
                            onChange={(e) => setProvider(e.target.value)}
                        >
                            {agentProviders.map((p) => (
                                <option key={p.id} value={p.id}>
                                    {p.label}
                                </option>
                            ))}
                        </select>
                    </label>
                    {provider === 'custom' && (
                        <Field label="Base URL" required value={baseUrl} onChange={(e) => setBaseUrl(e.target.value)} />
                    )}
                    <Field
                        label="API key"
                        hint={
                            a.configured_secrets.api_key
                                ? 'Already configured — leave blank to keep the existing key.'
                                : 'Enter your provider API key.'
                        }
                        type="password"
                        autoComplete="off"
                        placeholder={a.configured_secrets.api_key ? '•••••••• (unchanged)' : providerMeta.placeholder}
                        value={apiKey}
                        onChange={(e) => setApiKey(e.target.value)}
                    />
                    <Field
                        label="Default model"
                        hint={providerMeta.modelHint}
                        placeholder="Engine default"
                        value={model}
                        onChange={(e) => setModel(e.target.value)}
                    />
                    <div className="grid gap-3 sm:grid-cols-2">
                        <Field
                            label="Daily budget (USD)"
                            hint="0 or blank = unlimited"
                            type="number"
                            min="0"
                            step="0.5"
                            placeholder="Unlimited"
                            value={dailyBudget}
                            onChange={(e) => setDailyBudget(e.target.value)}
                        />
                        <Field
                            label="Monthly budget (USD)"
                            hint="0 or blank = unlimited"
                            type="number"
                            min="0"
                            step="1"
                            placeholder="Unlimited"
                            value={monthlyBudget}
                            onChange={(e) => setMonthlyBudget(e.target.value)}
                        />
                    </div>
                    <label className="flex items-center gap-2 text-xs text-muted">
                        <input
                            type="checkbox"
                            checked={stopOnBudget}
                            onChange={(e) => setStopOnBudget(e.target.checked)}
                        />
                        <span>Auto-stop agent container if daily or monthly budget is reached</span>
                    </label>
                </div>
            </Panel>

            <Panel title="Channels">
                <div className="max-w-xl space-y-4 p-4">
                    <div className="space-y-3 border border-line p-3">
                        <label className="flex items-center justify-between gap-2 text-sm">
                            <span>Telegram</span>
                            <input
                                type="checkbox"
                                checked={telegramEnabled}
                                onChange={(e) => setTelegramEnabled(e.target.checked)}
                            />
                        </label>
                        {telegramEnabled && (
                            <div className="space-y-3 border-t border-line pt-3">
                                <Field
                                    label="Telegram bot token"
                                    hint={
                                        a.configured_secrets.telegram_bot_token
                                            ? 'Configured — leave blank to keep.'
                                            : 'Paste token from @BotFather.'
                                    }
                                    type="password"
                                    autoComplete="off"
                                    placeholder={
                                        a.configured_secrets.telegram_bot_token
                                            ? '•••••••• (unchanged)'
                                            : '123456789:ABC…'
                                    }
                                    value={telegramToken}
                                    onChange={(e) => setTelegramToken(e.target.value)}
                                />
                                <Field
                                    label="Allowed Telegram user IDs"
                                    hint="Comma-separated numeric IDs."
                                    value={telegramUsers}
                                    onChange={(e) => setTelegramUsers(e.target.value)}
                                />
                                <div className="flex flex-wrap gap-4 text-xs text-muted">
                                    <label className="flex items-center gap-2">
                                        <input
                                            type="checkbox"
                                            checked={requireMention}
                                            onChange={(e) => setRequireMention(e.target.checked)}
                                        />
                                        <span>Require @mention in groups</span>
                                    </label>
                                    <label className="flex items-center gap-2">
                                        <input
                                            type="checkbox"
                                            checked={telegramReactions}
                                            onChange={(e) => setTelegramReactions(e.target.checked)}
                                        />
                                        <span>Emoji reactions</span>
                                    </label>
                                </div>
                            </div>
                        )}
                    </div>

                    <div className="space-y-3 border border-line p-3">
                        <label className="flex items-center justify-between gap-2 text-sm">
                            <span>Discord</span>
                            <input
                                type="checkbox"
                                checked={discordEnabled}
                                onChange={(e) => setDiscordEnabled(e.target.checked)}
                            />
                        </label>
                        {discordEnabled && (
                            <div className="border-t border-line pt-3">
                                <Field
                                    label="Discord bot token"
                                    type="password"
                                    autoComplete="off"
                                    placeholder={
                                        a.configured_secrets.discord_bot_token ? '•••••••• (unchanged)' : 'Bot token'
                                    }
                                    value={discordToken}
                                    onChange={(e) => setDiscordToken(e.target.value)}
                                />
                            </div>
                        )}
                    </div>

                    <div className="space-y-3 border border-line p-3">
                        <label className="flex items-center justify-between gap-2 text-sm">
                            <span>Slack</span>
                            <input
                                type="checkbox"
                                checked={slackEnabled}
                                onChange={(e) => setSlackEnabled(e.target.checked)}
                            />
                        </label>
                        {slackEnabled && (
                            <div className="space-y-3 border-t border-line pt-3">
                                <Field
                                    label="Slack bot token"
                                    type="password"
                                    autoComplete="off"
                                    placeholder={
                                        a.configured_secrets.slack_bot_token ? '•••••••• (unchanged)' : 'xoxb-…'
                                    }
                                    value={slackBotToken}
                                    onChange={(e) => setSlackBotToken(e.target.value)}
                                />
                                <Field
                                    label="Slack app token"
                                    type="password"
                                    autoComplete="off"
                                    placeholder={
                                        a.configured_secrets.slack_app_token ? '•••••••• (unchanged)' : 'xapp-…'
                                    }
                                    value={slackAppToken}
                                    onChange={(e) => setSlackAppToken(e.target.value)}
                                />
                            </div>
                        )}
                    </div>
                </div>
            </Panel>

            <Panel title="Resources &amp; advanced config.yaml">
                <div className="max-w-xl space-y-4 p-4">
                    <div className="grid gap-3 sm:grid-cols-2">
                        <Field
                            label="CPU limit (cores)"
                            type="number"
                            min="0"
                            max="1024"
                            step="0.5"
                            value={cpu}
                            onChange={(e) => setCpu(e.target.value)}
                        />
                        <Field
                            label="Memory limit (MiB)"
                            type="number"
                            min="256"
                            max="1048576"
                            step="256"
                            value={memory}
                            onChange={(e) => setMemory(e.target.value)}
                        />
                    </div>
                    <label className="block space-y-1.5">
                        <span className="text-xs text-muted">Extra config.yaml (optional)</span>
                        <textarea
                            rows={5}
                            spellCheck={false}
                            className="w-full border border-line bg-bg p-3 font-mono text-xs text-fg focus:border-accent focus:outline-none"
                            value={extraYaml}
                            onChange={(e) => setExtraYaml(e.target.value)}
                        />
                        <p className="text-xs text-muted">Appended to /opt/data/config.yaml inside the container.</p>
                    </label>
                </div>
            </Panel>

            {save.error && <ErrorNote>{save.error.message}</ErrorNote>}
            <div className="flex items-center gap-3">
                <Button type="submit" disabled={busy || save.isPending}>
                    {save.isPending ? 'Saving…' : 'Save & apply'}
                </Button>
                <span className="text-xs text-muted">
                    If the agent is running, it restarts cleanly with the new settings.
                </span>
            </div>
        </form>
    );
}

function AgentUsageView({ a }: { a: AgentInstance }) {
    const [range, setRange] = useState<'24h' | '7d' | '30d'>('7d');
    const q = useQuery(agentUsageQuery(a.id, range));
    const fmtUSD = (v: number) => `$${v < 0.01 && v > 0 ? v.toFixed(4) : v.toFixed(2)}`;
    const fmtNum = (n: number) => new Intl.NumberFormat().format(n);
    const dailyCap = a.config.daily_budget_usd ?? 0;
    const monthlyCap = a.config.monthly_budget_usd ?? 0;
    const data = q.data;

    return (
        <div className="space-y-5">
            <Panel
                title="LLM Usage &amp; Spend Guardrail"
                actions={
                    <div role="radiogroup" aria-label="Usage range" className="flex border border-line">
                        {(['24h', '7d', '30d'] as const).map((r) => (
                            <button
                                key={r}
                                type="button"
                                role="radio"
                                aria-checked={range === r}
                                onClick={() => setRange(r)}
                                className={cx(
                                    'px-2.5 py-1 text-xs',
                                    range === r ? 'bg-raised text-fg' : 'text-muted hover:text-fg',
                                )}
                            >
                                {r}
                            </button>
                        ))}
                    </div>
                }
            >
                <div className="space-y-5 p-4">
                    <QueryState loading={q.isPending} error={q.error} what="Usage" />
                    {data && (
                        <>
                            <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
                                <StatCard
                                    label={`Spend (${range})`}
                                    value={fmtUSD(data.cost_usd)}
                                    sub={`${fmtNum(data.requests)} requests`}
                                />
                                <StatCard
                                    label="Total tokens"
                                    value={fmtNum(data.total_tokens)}
                                    sub={`${fmtNum(data.input_tokens)} in${data.cached_tokens > 0 ? ` (${fmtNum(data.cached_tokens)} cached)` : ''} · ${fmtNum(data.output_tokens)} out`}
                                />
                                <StatCard
                                    label="Today vs daily cap"
                                    value={fmtUSD(data.today_cost_usd)}
                                    sub={dailyCap > 0 ? `of ${fmtUSD(dailyCap)} cap` : 'No daily cap'}
                                    tone={dailyCap > 0 && data.today_cost_usd >= dailyCap ? 'danger' : undefined}
                                />
                                <StatCard
                                    label="Month vs monthly cap"
                                    value={fmtUSD(data.month_cost_usd)}
                                    sub={monthlyCap > 0 ? `of ${fmtUSD(monthlyCap)} cap` : 'No monthly cap'}
                                    tone={monthlyCap > 0 && data.month_cost_usd >= monthlyCap ? 'danger' : undefined}
                                />
                            </div>

                            {(dailyCap > 0 || monthlyCap > 0) && (
                                <div className="grid gap-4 border-t border-line pt-4 sm:grid-cols-2">
                                    {dailyCap > 0 && (
                                        <BudgetBar label="Daily budget" used={data.today_cost_usd} limit={dailyCap} />
                                    )}
                                    {monthlyCap > 0 && (
                                        <BudgetBar
                                            label="Monthly budget"
                                            used={data.month_cost_usd}
                                            limit={monthlyCap}
                                        />
                                    )}
                                </div>
                            )}

                            {data.blocked_requests > 0 && (
                                <p className="text-xs text-warn">
                                    {data.blocked_requests} request(s) blocked by budget guardrail in the last {range}
                                    {a.config.stop_on_budget ? ' (auto-stop enabled).' : '.'}
                                </p>
                            )}
                        </>
                    )}
                </div>
            </Panel>

            {data && data.by_model.length > 0 && (
                <Panel title="Breakdown by model">
                    <div className="overflow-x-auto">
                        <table className="w-full text-start text-xs">
                            <thead className="border-b border-line text-muted">
                                <tr>
                                    <th className="px-4 py-2 text-start font-medium">Model</th>
                                    <th className="px-4 py-2 text-end font-medium">Requests</th>
                                    <th className="px-4 py-2 text-end font-medium">Input</th>
                                    <th className="px-4 py-2 text-end font-medium">Cached</th>
                                    <th className="px-4 py-2 text-end font-medium">Output</th>
                                    <th className="px-4 py-2 text-end font-medium">Est. Cost</th>
                                </tr>
                            </thead>
                            <tbody className="divide-y divide-line">
                                {data.by_model.map((m) => (
                                    <tr key={m.model}>
                                        <td className="px-4 py-2 font-mono">{m.model}</td>
                                        <td className="px-4 py-2 text-end">{fmtNum(m.requests)}</td>
                                        <td className="px-4 py-2 text-end text-muted">{fmtNum(m.input_tokens)}</td>
                                        <td className="px-4 py-2 text-end text-muted">{fmtNum(m.cached_tokens)}</td>
                                        <td className="px-4 py-2 text-end text-muted">{fmtNum(m.output_tokens)}</td>
                                        <td className="px-4 py-2 text-end font-medium">{fmtUSD(m.cost_usd)}</td>
                                    </tr>
                                ))}
                            </tbody>
                        </table>
                    </div>
                </Panel>
            )}

            {data && data.by_day.length > 0 && (
                <Panel title="Daily spend">
                    <ul className="divide-y divide-line text-xs">
                        {data.by_day.map((d) => (
                            <li key={d.day} className="flex items-center justify-between gap-4 px-4 py-2">
                                <span className="font-mono text-muted">{d.day}</span>
                                <span className="text-muted">
                                    {fmtNum(d.requests)} req · {fmtNum(d.total_tokens)} tok
                                </span>
                                <span className="font-medium">{fmtUSD(d.cost_usd)}</span>
                            </li>
                        ))}
                    </ul>
                </Panel>
            )}
        </div>
    );
}

function StatCard({ label, value, sub, tone }: { label: string; value: string; sub: string; tone?: 'danger' }) {
    return (
        <div className="border border-line bg-bg p-3">
            <p className="text-xs text-muted">{label}</p>
            <p className={cx('mt-1 text-lg font-medium', tone === 'danger' && 'text-danger')}>{value}</p>
            <p className="mt-0.5 text-xs text-muted">{sub}</p>
        </div>
    );
}

function BudgetBar({ label, used, limit }: { label: string; used: number; limit: number }) {
    const pct = Math.min(100, Math.round((used / limit) * 100));
    return (
        <div className="space-y-1.5 text-xs">
            <div className="flex justify-between">
                <span className="text-muted">{label}</span>
                <span>
                    ${used.toFixed(2)} / ${limit.toFixed(2)} ({pct}%)
                </span>
            </div>
            <div className="h-2 w-full bg-raised">
                <div
                    className={cx(
                        'h-full transition-all',
                        pct >= 100 ? 'bg-danger' : pct >= 80 ? 'bg-warn' : 'bg-accent',
                    )}
                    style={{ width: `${pct}%` }}
                />
            </div>
        </div>
    );
}

function AgentLogs({ id }: { id: string }) {
    const logs = useQuery({
        queryKey: ['agent-logs', id],
        queryFn: () => api<{ text: string; stream: string; time: string }[]>(`/agents/${id}/logs`),
        refetchInterval: 3000,
    });
    return (
        <Panel title="Logs">
            <div className="p-4">
                <QueryState loading={logs.isPending} error={logs.error} what="Logs" />
                {logs.data && (
                    <pre
                        dir="ltr"
                        tabIndex={0}
                        aria-label="Agent logs"
                        className="max-h-[32rem] overflow-auto whitespace-pre-wrap break-all text-xs leading-relaxed"
                    >
                        {logs.data.length ? logs.data.map((l) => `${l.time} ${l.text}`).join('\n') : 'No logs yet.'}
                    </pre>
                )}
            </div>
        </Panel>
    );
}

function RemoveAgent({ a, busy }: { a: AgentInstance; busy: boolean }) {
    const qc = useQueryClient();
    const [confirm, setConfirm] = useState('');
    const remove = useMutation({
        mutationFn: () =>
            withToast(() => api(`/agents/${a.id}`, { method: 'DELETE', body: { name: confirm } }), {
                loading: `Removing ${a.name}…`,
                success: `${a.name} removed`,
                error: 'Could not remove agent',
            }),
        onSuccess: () => {
            void qc.invalidateQueries({ queryKey: ['agents'] });
            router.visit('/agents');
        },
    });

    return (
        <Panel title="Remove agent">
            <form
                className="max-w-xl space-y-4 p-4"
                onSubmit={(e) => {
                    e.preventDefault();
                    remove.mutate();
                }}
            >
                <p className="text-xs text-muted">
                    Stops and removes the container. The persistent data volume{' '}
                    <code className="text-fg">{a.volume}</code> is kept on disk so nothing is lost accidentally.
                </p>
                <Field
                    label={`Type "${a.name}" to confirm`}
                    required
                    value={confirm}
                    onChange={(e) => setConfirm(e.target.value)}
                />
                {remove.error && <ErrorNote>{remove.error.message}</ErrorNote>}
                <Button variant="danger" type="submit" disabled={busy || remove.isPending || confirm !== a.name}>
                    Remove agent
                </Button>
            </form>
        </Panel>
    );
}

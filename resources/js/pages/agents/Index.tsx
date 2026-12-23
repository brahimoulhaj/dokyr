import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Head, Link, router } from '@inertiajs/react';
import { useMemo, useState, type ReactNode } from 'react';
import { ListToolbar, Pager, SearchBox, ToolbarSelect, fold, usePages } from '@/components/list-controls';
import { Sheet, SheetActions } from '@/components/sheet';
import { Badge, Button, Empty, ErrorNote, Field, PageHeader, Panel, QueryState, cx } from '@/components/ui';
import {
    agentEngineLabel,
    agentEnginesQuery,
    agentProviders,
    agentNeedsAttention,
    agentShownStatus,
    agentsQuery,
    type AgentConfig,
    type AgentInstance,
} from '@/lib/agents';
import { api } from '../settings/api';
import AppLayout from '@/layouts/AppLayout';
import { timeAgo } from '@/lib/format';
import { withToast } from '@/lib/toasts';

export function AgentStatus({ value }: { value: string }) {
    const tone =
        value === 'running'
            ? 'accent'
            : agentNeedsAttention(value)
              ? 'danger'
              : ['provisioning', 'stopping', 'restarting'].includes(value)
                ? 'warn'
                : 'muted';
    return <Badge tone={tone}>{value}</Badge>;
}

export default function AgentsIndex() {
    const agents = useQuery(agentsQuery);
    const [creating, setCreating] = useState(false);

    return (
        <div className="space-y-6">
            <Head title="AI Agents" />
            <PageHeader
                title="AI Agents"
                subtitle="Isolated, always-on AI agents with their own persistent workspace, channels, logs, metrics and shell."
                actions={<Button onClick={() => setCreating(true)}>New agent</Button>}
            />
            <Sheet open={creating} onOpenChange={setCreating} title="New AI agent">
                {creating && <NewAgent onDone={() => setCreating(false)} />}
            </Sheet>
            <QueryState loading={agents.isPending} error={agents.error} what="AI Agents" />
            {agents.data &&
                (agents.data.length === 0 ? (
                    <Panel>
                        <Empty title="No AI agents yet">
                            Launch a managed Hermes agent with your API key and Telegram/Discord channel in one step —
                            no terminal setup needed.
                        </Empty>
                    </Panel>
                ) : (
                    <AgentList list={agents.data} />
                ))}
        </div>
    );
}

AgentsIndex.layout = (page: ReactNode) => <AppLayout>{page}</AppLayout>;

function AgentList({ list }: { list: AgentInstance[] }) {
    const [q, setQ] = useState('');
    const [status, setStatus] = useState('all');
    const [engine, setEngine] = useState('all');

    const rows = useMemo(() => {
        const needle = fold(q.trim());
        return list
            .filter((a) => {
                const shown = agentShownStatus(a);
                const channels = activeChannels(a.config).join(' ');
                if (
                    needle &&
                    !fold(
                        `${a.name} ${agentEngineLabel(a.engine)} ${a.config.provider} ${a.config.model ?? ''} ${channels}`,
                    ).includes(needle)
                ) {
                    return false;
                }
                if (engine !== 'all' && a.engine !== engine) return false;
                if (status === 'running' && shown !== 'running') return false;
                if (status === 'stopped' && a.desired_state !== 'stopped') return false;
                if (status === 'attention' && !agentNeedsAttention(shown)) return false;
                return true;
            })
            .sort((a, b) => a.name.localeCompare(b.name));
    }, [list, q, status, engine]);

    const pages = usePages(rows, [q, status, engine]);

    return (
        <Panel>
            <ListToolbar>
                <SearchBox label="Search agents" value={q} onChange={setQ} />
                <ToolbarSelect
                    label="Engine"
                    value={engine}
                    onChange={setEngine}
                    options={[
                        { value: 'all', label: 'All engines' },
                        { value: 'hermes', label: 'Hermes Agent' },
                        { value: 'openclaw', label: 'OpenClaw' },
                    ]}
                />
                <ToolbarSelect
                    label="Status"
                    value={status}
                    onChange={setStatus}
                    options={[
                        { value: 'all', label: 'All statuses' },
                        { value: 'running', label: 'Running' },
                        { value: 'stopped', label: 'Stopped' },
                        { value: 'attention', label: 'Needs attention' },
                    ]}
                />
            </ListToolbar>
            {rows.length === 0 ? (
                <Empty title="No agents match">
                    <button
                        type="button"
                        className="text-accent hover:underline"
                        onClick={() => {
                            setQ('');
                            setStatus('all');
                            setEngine('all');
                        }}
                    >
                        Clear filters
                    </button>
                </Empty>
            ) : (
                <ul className="divide-y divide-line">
                    {pages.shown.map((a) => (
                        <AgentRow key={a.id} a={a} />
                    ))}
                </ul>
            )}
            <Pager {...pages} />
        </Panel>
    );
}

function AgentRow({ a }: { a: AgentInstance }) {
    const qc = useQueryClient();
    const shown = agentShownStatus(a);
    const channels = activeChannels(a.config);
    const busy = a.status === 'provisioning' || a.status === 'stopping';
    const running = shown === 'running';
    const toggle = useMutation({
        mutationFn: (action: 'start' | 'stop') =>
            withToast(() => api<AgentInstance>(`/agents/${a.id}/${action}`, { method: 'POST' }), {
                loading: action === 'start' ? `Starting ${a.name}…` : `Stopping ${a.name}…`,
                success: action === 'start' ? `${a.name} starting` : `${a.name} stopping`,
                error: `Could not ${action} ${a.name}`,
            }),
        onSettled: () => {
            void qc.invalidateQueries({ queryKey: ['agents'] });
            void qc.invalidateQueries({ queryKey: ['agent-operations'] });
        },
    });
    const cpu = a.cpu_limit ? `${a.cpu_limit} CPU` : 'Unlimited CPU';
    const mem = a.memory_mb ? `${a.memory_mb} MiB` : 'Unlimited RAM';

    return (
        <li className="flex flex-col gap-3 px-4 py-3 hover:bg-raised md:flex-row md:items-center md:justify-between">
            <Link
                href={`/agents/${a.id}`}
                className="grid min-w-0 flex-1 gap-x-6 gap-y-2 md:grid-cols-[minmax(0,1.2fr)_minmax(0,1fr)_minmax(0,1fr)_minmax(0,0.9fr)] md:items-center"
            >
                <span className="min-w-0">
                    <span className="block truncate text-sm font-medium">{a.name}</span>
                    <span className="block truncate text-xs text-muted">
                        {agentEngineLabel(a.engine)} · {a.config.provider}
                        {a.config.model ? ` / ${a.config.model}` : ''}
                    </span>
                </span>
                <span className="flex min-w-0 flex-wrap items-center gap-2 text-xs">
                    <AgentStatus value={shown} />
                    {a.error && <span className="truncate text-danger">{a.error}</span>}
                </span>
                <span className="flex min-w-0 flex-wrap items-center gap-1.5 text-xs">
                    {channels.length > 0 ? (
                        channels.map((c) => (
                            <Badge key={c} tone="muted">
                                {c}
                            </Badge>
                        ))
                    ) : (
                        <span className="text-muted">No channels</span>
                    )}
                </span>
                <span className="min-w-0 text-xs text-muted">
                    <span className="block text-fg">
                        {cpu} · {mem}
                    </span>
                    <span className="block">Updated {timeAgo(a.updated_at)}</span>
                </span>
            </Link>
            <div className="flex shrink-0 items-center gap-2">
                <Button
                    variant="ghost"
                    disabled={busy || toggle.isPending}
                    onClick={() => toggle.mutate(running ? 'stop' : 'start')}
                >
                    {running ? 'Stop' : 'Start'}
                </Button>
            </div>
        </li>
    );
}

export function activeChannels(cfg: AgentConfig): string[] {
    const out: string[] = [];
    if (cfg.telegram_enabled) out.push('Telegram');
    if (cfg.discord_enabled) out.push('Discord');
    if (cfg.slack_enabled) out.push('Slack');
    return out;
}

function NewAgent({ onDone }: { onDone: () => void }) {
    const qc = useQueryClient();
    const engines = useQuery(agentEnginesQuery);

    const [engine, setEngine] = useState('hermes');
    const [name, setName] = useState('');
    const [cpu, setCpu] = useState('2');
    const [memory, setMemory] = useState('2048');

    const [provider, setProvider] = useState('openrouter');
    const [apiKey, setApiKey] = useState('');
    const [model, setModel] = useState('');
    const [baseUrl, setBaseUrl] = useState('');
    const [dailyBudget, setDailyBudget] = useState('');
    const [monthlyBudget, setMonthlyBudget] = useState('');
    const [stopOnBudget, setStopOnBudget] = useState(true);

    const [telegramEnabled, setTelegramEnabled] = useState(true);
    const [telegramToken, setTelegramToken] = useState('');
    const [telegramUsers, setTelegramUsers] = useState('');
    const [requireMention, setRequireMention] = useState(true);
    const [telegramReactions, setTelegramReactions] = useState(true);

    const [discordEnabled, setDiscordEnabled] = useState(false);
    const [discordToken, setDiscordToken] = useState('');

    const [slackEnabled, setSlackEnabled] = useState(false);
    const [slackBotToken, setSlackBotToken] = useState('');
    const [slackAppToken, setSlackAppToken] = useState('');

    const providerMeta = agentProviders.find((p) => p.id === provider) ?? agentProviders[0];

    const create = useMutation({
        mutationFn: () => {
            const users = telegramUsers
                .split(/[\s,]+/)
                .map((s) => s.trim())
                .filter(Boolean);
            const secrets: Record<string, string> = { api_key: apiKey.trim() };
            if (telegramEnabled && telegramToken.trim()) secrets.telegram_bot_token = telegramToken.trim();
            if (discordEnabled && discordToken.trim()) secrets.discord_bot_token = discordToken.trim();
            if (slackEnabled && slackBotToken.trim()) secrets.slack_bot_token = slackBotToken.trim();
            if (slackEnabled && slackAppToken.trim()) secrets.slack_app_token = slackAppToken.trim();

            return api<AgentInstance>('/agents', {
                method: 'POST',
                body: {
                    name: name.trim().toLowerCase(),
                    engine,
                    version: 'latest',
                    cpu_limit: Number(cpu) || 0,
                    memory_mb: Number(memory) || 0,
                    config: {
                        provider,
                        model: model.trim(),
                        base_url: provider === 'custom' ? baseUrl.trim() : '',
                        telegram_enabled: telegramEnabled,
                        telegram_users: users,
                        require_mention: requireMention,
                        telegram_reactions: telegramReactions,
                        discord_enabled: discordEnabled,
                        slack_enabled: slackEnabled,
                        daily_budget_usd: Number(dailyBudget) || 0,
                        monthly_budget_usd: Number(monthlyBudget) || 0,
                        stop_on_budget: stopOnBudget,
                    },
                    secrets,
                },
            });
        },
        onSuccess: (created) => {
            void qc.invalidateQueries({ queryKey: ['agents'] });
            void qc.invalidateQueries({ queryKey: ['agent-operations'] });
            onDone();
            router.visit(`/agents/${created.id}`);
        },
    });

    return (
        <form
            className="space-y-5"
            onSubmit={(e) => {
                e.preventDefault();
                create.mutate();
            }}
        >
            <div className="space-y-2">
                <p className="text-xs font-medium text-muted">1. Choose agent engine</p>
                <div className="grid gap-2 sm:grid-cols-2">
                    {(engines.data ?? []).map((e) => (
                        <button
                            key={e.id}
                            type="button"
                            disabled={!e.available}
                            onClick={() => {
                                setEngine(e.id);
                                if (e.default_cpu) setCpu(String(e.default_cpu));
                                if (e.default_memory_mb) setMemory(String(e.default_memory_mb));
                            }}
                            className={cx(
                                'border p-3 text-start transition-colors',
                                !e.available && 'cursor-not-allowed opacity-55',
                                engine === e.id
                                    ? 'border-accent bg-raised'
                                    : 'border-line bg-bg hover:border-line-strong',
                            )}
                        >
                            <div className="flex items-center justify-between gap-2">
                                <span className="text-sm font-medium">{e.name}</span>
                                {e.available ? <Badge tone="accent">Ready</Badge> : <Badge tone="muted">Soon</Badge>}
                            </div>
                            <p className="mt-1 text-xs text-muted">{e.description}</p>
                        </button>
                    ))}
                </div>
            </div>

            <div className="space-y-3 border-t border-line pt-4">
                <p className="text-xs font-medium text-muted">2. Identity &amp; resources</p>
                <Field
                    label="Agent name"
                    hint="Lowercase letters, digits and hyphens (e.g. hermes-studio)."
                    required
                    pattern="[a-z][a-z0-9-]{0,47}"
                    placeholder="hermes-main"
                    value={name}
                    onChange={(e) => setName(e.target.value)}
                />
                <div className="grid gap-3 sm:grid-cols-2">
                    <Field
                        label="CPU limit (cores)"
                        hint="0 = unlimited"
                        type="number"
                        min="0"
                        max="1024"
                        step="0.5"
                        value={cpu}
                        onChange={(e) => setCpu(e.target.value)}
                    />
                    <Field
                        label="Memory limit (MiB)"
                        hint="2048 MiB standard · 4096 MiB for video/browser"
                        type="number"
                        min="256"
                        max="1048576"
                        step="256"
                        value={memory}
                        onChange={(e) => setMemory(e.target.value)}
                    />
                </div>
                <div className="flex flex-wrap gap-1.5 text-xs">
                    {[
                        { label: '1 GB', mem: '1024', cpu: '1' },
                        { label: '2 GB (Default)', mem: '2048', cpu: '2' },
                        { label: '4 GB (Video / Browser)', mem: '4096', cpu: '2' },
                    ].map((preset) => (
                        <button
                            key={preset.label}
                            type="button"
                            onClick={() => {
                                setMemory(preset.mem);
                                setCpu(preset.cpu);
                            }}
                            className={cx(
                                'border px-2 py-0.5',
                                memory === preset.mem
                                    ? 'border-accent text-accent'
                                    : 'border-line text-muted hover:text-fg',
                            )}
                        >
                            {preset.label}
                        </button>
                    ))}
                </div>
            </div>

            <div className="space-y-3 border-t border-line pt-4">
                <p className="text-xs font-medium text-muted">3. LLM provider &amp; API key</p>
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
                    <Field
                        label="Base URL"
                        hint="OpenAI-compatible API endpoint (e.g. http://ollama:11434/v1)"
                        required
                        placeholder="https://api.example.com/v1"
                        value={baseUrl}
                        onChange={(e) => setBaseUrl(e.target.value)}
                    />
                )}
                <Field
                    label="API key"
                    hint="Stored encrypted with the panel key. Never exposed inside the container."
                    required
                    type="password"
                    autoComplete="off"
                    placeholder={providerMeta.placeholder}
                    value={apiKey}
                    onChange={(e) => setApiKey(e.target.value)}
                />
                <Field
                    label="Default model (optional)"
                    hint={providerMeta.modelHint}
                    placeholder="Leave blank for engine default"
                    value={model}
                    onChange={(e) => setModel(e.target.value)}
                />
                <div className="grid gap-3 sm:grid-cols-2">
                    <Field
                        label="Daily budget (USD, optional)"
                        hint="0 or blank = unlimited"
                        type="number"
                        min="0"
                        step="0.5"
                        placeholder="e.g. 5"
                        value={dailyBudget}
                        onChange={(e) => setDailyBudget(e.target.value)}
                    />
                    <Field
                        label="Monthly budget (USD, optional)"
                        hint="0 or blank = unlimited"
                        type="number"
                        min="0"
                        step="1"
                        placeholder="e.g. 50"
                        value={monthlyBudget}
                        onChange={(e) => setMonthlyBudget(e.target.value)}
                    />
                </div>
                <label className="flex items-center gap-2 text-xs text-muted">
                    <input type="checkbox" checked={stopOnBudget} onChange={(e) => setStopOnBudget(e.target.checked)} />
                    <span>Auto-stop agent container if budget is exceeded (real API key never enters container)</span>
                </label>
            </div>

            <div className="space-y-3 border-t border-line pt-4">
                <p className="text-xs font-medium text-muted">4. Connect messaging channels</p>

                <div className="space-y-3 border border-line p-3">
                    <label className="flex items-center justify-between gap-2 text-sm">
                        <span>
                            Telegram <span className="text-xs text-muted">(recommended — no public port needed)</span>
                        </span>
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
                                hint="Create a bot with @BotFather on Telegram and paste the token here."
                                required
                                type="password"
                                autoComplete="off"
                                placeholder="123456789:ABC-DEF…"
                                value={telegramToken}
                                onChange={(e) => setTelegramToken(e.target.value)}
                            />
                            <Field
                                label="Allowed Telegram user IDs"
                                hint="Comma-separated numeric IDs (get yours from @userinfobot). Recommended so only you can message the agent."
                                placeholder="123456789, 987654321"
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
                                    <span>Emoji status reactions</span>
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
                                required
                                type="password"
                                autoComplete="off"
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
                                label="Slack bot token (xoxb-…)"
                                required
                                type="password"
                                autoComplete="off"
                                value={slackBotToken}
                                onChange={(e) => setSlackBotToken(e.target.value)}
                            />
                            <Field
                                label="Slack app token (xapp-…)"
                                required
                                type="password"
                                autoComplete="off"
                                value={slackAppToken}
                                onChange={(e) => setSlackAppToken(e.target.value)}
                            />
                        </div>
                    )}
                </div>
            </div>

            {create.error && <ErrorNote>{create.error.message}</ErrorNote>}
            <SheetActions>
                <Button type="button" variant="ghost" onClick={onDone}>
                    Cancel
                </Button>
                <Button type="submit" disabled={create.isPending}>
                    {create.isPending ? 'Launching…' : 'Launch agent'}
                </Button>
            </SheetActions>
        </form>
    );
}

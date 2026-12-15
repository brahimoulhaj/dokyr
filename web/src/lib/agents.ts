import { api } from './api'
import { poll } from './live'

export type AgentEngine = {
  id: string
  name: string
  description: string
  versions: string[]
  available: boolean
  providers: string[]
  channels: string[]
  default_cpu: number
  default_memory_mb: number
}

export type AgentConfig = {
  provider: string
  model?: string
  base_url?: string
  telegram_enabled?: boolean
  telegram_users?: string[]
  require_mention?: boolean
  telegram_reactions?: boolean
  discord_enabled?: boolean
  slack_enabled?: boolean
  extra_yaml?: string
  daily_budget_usd?: number
  monthly_budget_usd?: number
  stop_on_budget?: boolean
}

export type AgentInstance = {
  id: string
  org_id: string
  name: string
  engine: string
  version: string
  config: AgentConfig
  cpu_limit: number
  memory_mb: number
  desired_state: string
  status: string
  runtime: string
  error: string
  host: string
  volume: string
  configured_secrets: Record<string, boolean>
  created_at: string
  updated_at: string
}

export const agentEnginesQuery = {
  queryKey: ['agent-engines'] as const,
  queryFn: () => api<AgentEngine[]>('/agent-engines'),
  staleTime: Infinity,
}

export const agentsQuery = {
  queryKey: ['agents'] as const,
  queryFn: () => api<AgentInstance[]>('/agents'),
  refetchInterval: poll(3000),
}

export const agentQuery = (id: string) => ({
  queryKey: ['agents', id] as const,
  queryFn: () => api<AgentInstance>(`/agents/${id}`),
  refetchInterval: poll(3000),
})

export type AgentUsageModel = {
  model: string
  requests: number
  input_tokens: number
  output_tokens: number
  total_tokens: number
  cost_usd: number
}

export type AgentUsageDay = {
  day: string
  requests: number
  total_tokens: number
  cost_usd: number
}

export type AgentUsageSummary = {
  range: string
  requests: number
  input_tokens: number
  output_tokens: number
  total_tokens: number
  cost_usd: number
  today_cost_usd: number
  month_cost_usd: number
  blocked_requests: number
  by_model: AgentUsageModel[]
  by_day: AgentUsageDay[]
}

export const agentUsageQuery = (id: string, range: '24h' | '7d' | '30d') => ({
  queryKey: ['agent-usage', id, range] as const,
  queryFn: () => api<AgentUsageSummary>(`/agents/${id}/usage?range=${range}`),
  refetchInterval: poll(10000),
})

export const agentProviders = [
  { id: 'openrouter', label: 'OpenRouter', placeholder: 'sk-or-v1-…', modelHint: 'e.g. anthropic/claude-sonnet-4, google/gemini-2.5-pro' },
  { id: 'anthropic', label: 'Anthropic', placeholder: 'sk-ant-…', modelHint: 'e.g. claude-sonnet-4-20250514' },
  { id: 'openai', label: 'OpenAI', placeholder: 'sk-…', modelHint: 'e.g. gpt-4o, o3-mini' },
  { id: 'gemini', label: 'Google Gemini', placeholder: 'AIza…', modelHint: 'e.g. gemini-2.5-pro, gemini-2.5-flash' },
  { id: 'custom', label: 'Custom (OpenAI-compatible)', placeholder: 'API key', modelHint: 'Model ID on your endpoint' },
] as const

export function agentEngineLabel(id: string) {
  if (id === 'hermes') return 'Hermes Agent'
  if (id === 'openclaw') return 'OpenClaw'
  return id
}

export function agentShownStatus(a: AgentInstance) {
  return a.status === 'running' && a.runtime !== 'running' ? a.runtime : a.status
}

import { api } from './api'

export type Channel = { id: string; name: string; kind: string; config: Record<string, string | boolean>; last_sent_at: string | null; last_error: string; created_at: string }
export type Rule = { id: string; event: string; target_id: string; channel_id: string; enabled: boolean; threshold: number; duration_s: number }

export const channelsQuery = { queryKey: ['notifications', 'channels'], queryFn: () => api<Channel[]>('/notification-channels') }
export const rulesQuery = { queryKey: ['notifications', 'rules'], queryFn: () => api<Rule[]>('/alert-rules') }

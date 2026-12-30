import { api, type Cause } from './api'

export type MailServer = {
  enabled: boolean
  status: '' | 'installing' | 'ready' | 'failed'
  state: string
  hostname: string
  suggested_hostname?: string
  last_error?: string
  cause?: Cause
  ports: number[]
  internal_host: string
  webmail: boolean
  webmail_url?: string
  webmail_state?: string
  relay?: MailRelay
  hourly_limit: number
}
export type MailRelay = { host: string; port: number; tls: boolean; username?: string; has_password: boolean }

export const mailServerQuery = { queryKey: ['mail', 'server'] as const, queryFn: () => api<MailServer>('/mail/server') }

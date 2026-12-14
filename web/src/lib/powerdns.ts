import { useQuery } from '@tanstack/react-query'
import { api } from './api'
import { useCan } from './roles'

export type DNSStatus = { enabled: boolean; running: boolean; step?: string; error?: string }
export const dnsPath = '/platform/dns'
export const statusKey = ['powerdns', 'status'] as const
export const zoneKey = ['powerdns', 'zones'] as const

export function usePowerDNS() {
  const owner = useCan().serverOwner
  return useQuery({
    queryKey: statusKey, enabled: owner, retry: false,
    queryFn: () => api<DNSStatus>(dnsPath),
    refetchInterval: q => q.state.data?.step ? 1000 : 15000,
  })
}

export function useZones() {
  const status = usePowerDNS()
  const owner = useCan().serverOwner
  return useQuery({
    queryKey: zoneKey, enabled: owner && !!status.data?.enabled, retry: false,
    queryFn: () => api<string[]>(dnsPath + '/zones'),
  })
}

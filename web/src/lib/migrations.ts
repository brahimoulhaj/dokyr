import { api } from './api'
import type { DatabaseAccepted } from './databases'

/** Where Dokploy is and how to read it. Held by the page alone, never stored. */
export type DokployConnection = { url: string; api_key: string; insecure_tls: boolean }
export type DokployNote = { app: string; kind: 'linked' | 'check' | 'skipped'; text: string }
export type DokployService = {
  id?: string
  project_name: string
  kind: 'application' | 'postgres' | 'mysql' | 'mariadb' | 'mongo' | 'redis'
  name: string
  status: 'new' | 'created' | 'exists'
  image?: string
  git_repository?: string
  git_branch?: string
  /** Names this service in later requests. */
  source: string
  /** The service's name in Dokploy's Docker Swarm. */
  service: string
  volumes: string[]
  domains: string[]
  redirects: { status: string }[]
  routes: { status: 'created' | 'exists' | 'skipped' }[]
  /** How it can become a managed database; null when it cannot. */
  copy: { name: string; version: string; versions: string[]; database_name: string; username: string; copies: { id: string; name: string; status: 'queued' | 'running' | 'succeeded' | 'failed' }[] } | null
}
export type DokployResult = { projects: { id: string; name: string }[]; apps: DokployService[]; notes: DokployNote[] }
export type DokployCopy = { source: string; name: string; version: string; database_name: string; username: string; cpu_limit: number; memory_mb: number }

const path = (projectId: string) => `/projects/${projectId}/import/dokploy`

export const listDokploy = (projectId: string, from: DokployConnection) =>
  api<DokployResult>(path(projectId), { method: 'POST', body: { ...from, dry_run: true } })

/** Imports one service, stopped. With routes, its domains are added as well. */
export const importDokploy = (projectId: string, from: DokployConnection, source: string, routes = false) =>
  api<DokployResult>(path(projectId), { method: 'POST', body: { ...from, sources: [source], routes } })

export const copyDokployDatabase = (projectId: string, from: DokployConnection, copy: DokployCopy) =>
  api<DatabaseAccepted & { notes: string[] }>(`${path(projectId)}/database`, { method: 'POST', body: { ...from, ...copy } })

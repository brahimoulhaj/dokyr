import { api } from './api'
import type { DatabaseCopied, DatabaseCopyInput, DatabaseCopyOffer } from './databases'

/** Where Dokploy is and how to read it. */
export type DokployConnection = { url: string; api_key: string; insecure_tls: boolean }
/** The connection, and the project its services go into unless another is chosen. */
export type DokployTarget = { projectId: string; from: DokployConnection }

// Kept in this tab's memory alone, so the API key is asked once and never stored: a reload
// or signing out forgets it, and another account signed in here does not get it.
let kept: { userId: string; target: DokployTarget } | null = null
export const keptDokploy = (userId: string) => (kept?.userId === userId ? kept.target : null)
export const keepDokploy = (userId: string, target: DokployTarget) => { kept = { userId, target } }
export const forgetDokploy = () => { kept = null }

export type DokployNote = { app: string; kind: 'linked' | 'check' | 'skipped'; text: string }
export type DokployService = {
  id?: string
  /** The panel's project of an imported service. */
  project_id?: string
  project_name: string
  /** `compose`: one service of a Compose stack. */
  kind: 'application' | 'compose' | 'postgres' | 'mysql' | 'mariadb' | 'mongo' | 'redis'
  name: string
  status: 'new' | 'created' | 'exists'
  image?: string
  git_repository?: string
  git_branch?: string
  /** Names this service in later requests. */
  source: string
  /** What to stop in Dokploy: its Docker Swarm service, or the Compose project. */
  service: string
  volumes: string[]
  domains: string[]
  redirects: { status: string }[]
  routes: { status: 'created' | 'exists' | 'skipped' }[]
  /** How it can become a managed database; null when it cannot. */
  copy: DatabaseCopyOffer | null
}
export type DokployResult = { projects: { id: string; name: string }[]; apps: DokployService[]; notes: DokployNote[] }

const path = (projectId: string) => `/projects/${projectId}/import/dokploy`

export const listDokploy = (projectId: string, from: DokployConnection) =>
  api<DokployResult>(path(projectId), { method: 'POST', body: { ...from, dry_run: true } })

/** Imports the services with these sources, stopped. With routes, their domains are added as well. */
export const importDokploy = (projectId: string, from: DokployConnection, sources: string[], routes = false) =>
  api<DokployResult>(path(projectId), { method: 'POST', body: { ...from, sources, routes } })

export const copyDokployDatabase = (projectId: string, from: DokployConnection, copy: DatabaseCopyInput & { source: string }) =>
  api<DatabaseCopied>(`${path(projectId)}/database`, { method: 'POST', body: { ...from, ...copy } })

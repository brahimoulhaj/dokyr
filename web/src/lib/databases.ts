import { api } from './api'
import { poll } from './live'

const engineNames: Record<string, string> = { postgres: 'PostgreSQL', mysql: 'MySQL', mariadb: 'MariaDB', redis: 'Redis' }
/** MySQL takes shorter user names than the others. */
export const userMaxLength = (engine: string) => (engine === 'mysql' ? 32 : 48)
export const engineLabel = (engine: string) => engineNames[engine] ?? engine
/** "18-pgvector" is PostgreSQL 18 with the pgvector extension. */
export const versionLabel = (version: string) => version.replace('-pgvector', ' + pgvector')

export type DatabaseEngine = { id: string; name: string; versions: string[]; port: number }
export type DatabaseInstance = {
  swarm_service: boolean
  vpc: string | null
  /** Accessible from the apps of every project of the team. */
  shared: boolean
  worker_id?: string
  id: string; project_id: string; name: string; engine: string; version: string
  database_name: string; username: string; cpu_limit: number; memory_mb: number
  desired_state: string; status: string; runtime: string; error: string
  host: string; volume: string; created_at: string; updated_at: string
  public_port: number; public_allow: string
  // Summary, on the list only.
  database_count?: number; user_count?: number; backup_policies?: number
  last_backup_at?: string | null; last_backup_status?: string
}
/** A database of the team as one app sees it, on the network its next deployment puts it on. */
export type AppDatabase = Pick<DatabaseInstance, 'id' | 'name' | 'project_id' | 'engine' | 'version' | 'database_name' | 'username' | 'status' | 'desired_state' | 'shared' | 'vpc'> & {
  /** Why the app's variables cannot name it; '' when they can. */
  problem: '' | 'network' | 'name' | 'shared_network'
  /** The network that would put the app within reach of it. */
  join: string | null
  /** Opening it to all projects would do. */
  can_share: boolean
}
export const appDatabasesQuery = (appId: string) => ({
  queryKey: ['databases', 'app', appId] as const,
  queryFn: () => api<AppDatabase[]>(`/apps/${appId}/databases`),
  refetchInterval: poll(3000),
})
/** Another database of the same name that some app could mean by the same reference: one shared
 *  like this one, or on its named network. New ones are refused; this finds those made before that. */
export function nameClash(d: DatabaseInstance, all: DatabaseInstance[]) {
  return all.some((o) => o.id !== d.id && o.name === d.name && ((o.shared && d.shared) || (!!d.vpc && o.vpc === d.vpc)))
}
export type DatabaseOperation = {
  id: string; instance_id: string; project_id: string; instance_name: string; engine: string; version: string
  action: 'create' | 'start' | 'stop' | 'restart' | 'delete' | 'database_create' | 'user_create' | 'grant_update' | 'backup' | 'restore' | 'database_delete' | 'user_delete' | 'password_rotate' | 'catalog_sync'
  detail: string
  status: 'queued' | 'running' | 'succeeded' | 'failed'; error: string
  started_at: string | null; finished_at: string | null; created_at: string; updated_at: string
}
export type DatabaseAccessLevel = 'none' | 'read_only' | 'read_write' | 'full'
export type ManagedDatabase = { id: string; name: string }
/** external: found on the server by a sync, not made by the panel, which has no password for it until one is rotated. */
export type DatabaseUser = { id: string; name: string; initial: boolean; external: boolean }
export type DatabaseGrant = { user_id: string; database_id: string; access: DatabaseAccessLevel }
export type DatabaseCatalog = { databases: ManagedDatabase[]; users: DatabaseUser[]; grants: DatabaseGrant[] }
export const databaseCatalogQuery = (id: string) => ({
  queryKey: ['database-catalog', id] as const,
  queryFn: () => api<DatabaseCatalog>(`/databases/${id}/catalog`),
  refetchInterval: poll(3000),
})
export type DatabaseAccepted = DatabaseInstance & { operation: DatabaseOperation }
/** How a database outside the managed ones can become one of them, and the copies made of it. */
export type DatabaseCopyOffer = {
  engine: string; name: string
  /** The source's version; '' when its image does not say. */
  version: string
  /** The version closest to the source; '' leaves it to the server, which asks the source. */
  suggested: string
  versions: string[]; database_name: string; username: string
  copies: { id: string; name: string; status: 'queued' | 'running' | 'succeeded' | 'failed' }[]
}
export type DatabaseCopyInput = { name: string; version: string; database_name: string; username: string; cpu_limit: number; memory_mb: number }
export type DatabaseCopied = DatabaseAccepted & { notes: string[] }
export const databaseOperationsQuery = {
  queryKey: ['database-operations', 'active'] as const,
  queryFn: () => api<DatabaseOperation[]>('/database-operations/active'),
  refetchInterval: poll(2000),
}
export const databasesQuery = {
  queryKey: ['databases'] as const,
  queryFn: () => api<DatabaseInstance[]>('/databases'),
  refetchInterval: poll(3000),
}
export type ProjectDatabaseInstance = DatabaseInstance & { database_names: string[] }
export const projectDatabasesQuery = (projectId: string) => ({
  queryKey: ['databases', 'project', projectId] as const,
  queryFn: () => api<ProjectDatabaseInstance[]>(`/projects/${projectId}/databases`),
  refetchInterval: poll(5000),
})
export const databaseQuery = (id: string) => ({
  queryKey: ['databases', id] as const,
  queryFn: () => api<DatabaseInstance>(`/databases/${id}`),
  refetchInterval: poll(3000),
})
export const enginesQuery = {
  queryKey: ['database-engines'] as const,
  queryFn: () => api<DatabaseEngine[]>('/database-engines'),
  staleTime: Infinity,
}

/** Select value for "every database" (a whole-instance backup): never a valid database name. */
export const WHOLE_INSTANCE = '*'

export type PublicAccess = { port: number; allow: string; suggested_port: number; host: string; available: boolean; gate: string }
export const databasePublicQuery = (id: string) => ({ queryKey: ['databases', id, 'public'], queryFn: () => api<PublicAccess>(`/databases/${id}/public`) })

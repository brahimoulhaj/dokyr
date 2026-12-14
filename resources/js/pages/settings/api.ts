export class ApiError extends Error {
    constructor(
        message: string,
        public code: string,
    ) {
        super(message);
    }
}
export async function api<T = void>(path: string, opts: { method?: string; body?: unknown } = {}): Promise<T> {
    const direct = ['/updates', '/updates/check', '/updates/apply'].includes(path);
    const url = direct ? path : path === '/auth/github/start' ? '/api' + path : '/settings/data' + path;
    const csrf = decodeURIComponent(document.cookie.match(/(?:^|; *)XSRF-TOKEN=([^;]+)/)?.[1] ?? '');
    const res = await fetch(url, {
        method: opts.method,
        headers: { Accept: 'application/json', 'Content-Type': 'application/json', 'X-XSRF-TOKEN': csrf },
        body: JSON.stringify(opts.body),
    });
    if (res.status === 204) return undefined as T;
    const data = await res.json();
    if (!res.ok)
        throw new ApiError(data.message ?? data.error?.message ?? res.statusText, data.error?.code ?? data.error ?? '');
    return data;
}
export const meQuery = { queryKey: ['me'], queryFn: () => api<Me>('/auth/me') };
type Target = { id: string; name: string };
export const projectsQuery = { queryKey: ['projects'], queryFn: () => api<Target[]>('/projects') };
export const appsQuery = (id: string) => ({
    queryKey: ['apps', id],
    queryFn: () => api<Target[]>('/projects/' + id + '/apps'),
});
export const databasesQuery = { queryKey: ['databases'], queryFn: () => api<Target[]>('/databases') };
export type Role = 'owner' | 'admin' | 'maintainer';
export type User = { id: string; email: string; role: Role; created_at: string };
export type Org = {
    id: string;
    name: string;
    slug: string;
    status: 'active' | 'suspended';
    role?: Role;
    created_at: string;
};
export type Me = User & { platform_admin: boolean; org: Org; orgs: Org[] };
export type Invite = {
    id: string;
    email: string;
    role: Role;
    expires_at: string;
    created_at: string;
    expired: boolean;
    token?: string;
    emailed?: boolean;
    email_error?: string;
};
export const inviteMailQuery = {
    queryKey: ['invites', 'mail'] as const,
    queryFn: () => api<{ available: boolean; channel: string }>('/invites/mail'),
};
export const usersQuery = { queryKey: ['users'] as const, queryFn: () => api<User[]>('/users') };
export const invitesQuery = { queryKey: ['invites'] as const, queryFn: () => api<Invite[]>('/invites') };
export type HostTerminalSettings = {
    enabled: boolean;
    user: string;
    idle_minutes: number;
    available: boolean;
    unlocked: boolean;
    passkey: boolean;
};
export const hostTerminalQuery = {
    queryKey: ['host-terminal'] as const,
    queryFn: () => api<HostTerminalSettings>('/host/terminal/settings'),
};
export type PanelSettings = {
    domain: string;
    acme_email: string;
    tls_mode?: 'auto' | 'http_only';
    ip_access?: boolean;
};
export const panelSettingsQuery = {
    queryKey: ['settings', 'panel'] as const,
    queryFn: () => api<PanelSettings>('/settings/panel'),
};
export const panelDnsQuery = (domain: string) => ({
    queryKey: ['settings', 'panel', 'dns', domain] as const,
    queryFn: () => api<DnsHint>('/settings/panel/dns'),
});
export type DnsHint = {
    hostname: string;
    resolves: boolean;
    addresses: string[];
    server_addresses: string[];
    /** null when the server cannot tell (no public address of its own, e.g. behind NAT). */
    points_here: boolean | null;
    /** The proxy all its addresses belong to; '' when none is recognised (and from an older panel, absent). */
    cdn?: 'cloudflare' | '';
};
export type S3Connection = {
    id: string;
    name: string;
    endpoint: string;
    region: string;
    bucket: string;
    prefix: string;
    access_key: string;
    use_ssl: boolean;
    path_style: boolean;
    created_at: string;
};
export const s3ConnectionsQuery = {
    queryKey: ['s3-connections'] as const,
    queryFn: () => api<S3Connection[]>('/s3-connections'),
};
export type Updates = {
    supported: boolean;
    reason?: string;
    version: string;
    image?: string;
    mode?: 'semver' | 'digest';
    available: boolean;
    latest?: string;
    latest_image?: string;
    checked_at?: string;
    error?: string;
    status: 'idle' | 'checking' | 'pulling' | 'applying';
    last_result?: UpdateResult;
    auto: boolean;
};
export const updatesQuery = {
    queryKey: ['updates'] as const,
    queryFn: () => api<Updates>('/updates'),
};
export type BuildLimits = { cpus: number; memory_mb: number; concurrent: number };
export type BuildSettings = BuildLimits & { defaults: BuildLimits; host_cpus: number };
export const buildSettingsQuery = {
    queryKey: ['settings', 'builds'] as const,
    queryFn: () => api<BuildSettings>('/settings/builds'),
};
export type UpdateResult = { from: string; to: string; ok: boolean; error?: string; finished_at: string };

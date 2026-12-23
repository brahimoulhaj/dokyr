export type Role = 'owner' | 'admin' | 'maintainer';

export type User = {
    id: string;
    email: string;
    role: Role;
    platform_admin: boolean;
};

export type Org = { id: string; name: string; status: 'active' | 'suspended' };

export type SidebarProject = {
    id: string;
    name: string;
    app_count: number;
    apps_running: number;
    apps_stopped: number;
};

export type SidebarData = {
    projects_count: number;
    recent_projects: SidebarProject[];
    databases_count: number;
    databases_failing: number;
    routes_count: number;
    registries_count: number;
    git_sources_count: number;
    storage: { enabled: boolean; state: string };
};

export type UpdatesInfo = {
    version: string;
    supported: boolean;
    reason?: string;
    available: boolean;
    latest?: string;
    latest_image?: string;
    status: string;
    error?: string;
    auto: boolean;
};

import type { QueueDeployment, DatabaseOperation } from '@/components/QueueMenu';

export type PanelJob = {
    result?: unknown;
    id: string;
    kind: string;
    label: string;
    href: string;
    step: string;
    status: 'queued' | 'running' | 'succeeded' | 'failed';
    created_at: string;
    started_at?: string;
};
export type QueueData = {
    jobs: PanelJob[];
    deployments: QueueDeployment[];
    database_operations: DatabaseOperation[];
    recent_database_operations: DatabaseOperation[];
    mail_operation: unknown;
};

export type SharedProps = {
    name: string;
    version: string;
    auth: {
        server_owner?: boolean;
        user: User | null;
        team: { id: string; name: string; suspended: boolean } | null;
        orgs: Org[];
    };
    sidebar?: SidebarData | null;
    queue?: QueueData | null;
    updates?: UpdatesInfo | null;
};

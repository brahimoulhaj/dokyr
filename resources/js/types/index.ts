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

export type SharedProps = {
    name: string;
    version: string;
    auth: {
        user: User | null;
        team: { id: string; name: string; suspended: boolean } | null;
        orgs: Org[];
    };
    sidebar?: SidebarData | null;
    updates?: UpdatesInfo | null;
};

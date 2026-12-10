export type Role = 'owner' | 'admin' | 'maintainer';

export type User = {
    id: string;
    email: string;
    role: Role;
    platform_admin: boolean;
};

export type Org = { id: string; name: string; status: 'active' | 'suspended' };

export type SharedProps = {
    name: string;
    version: string;
    auth: {
        user: User | null;
        team: { id: string; name: string; suspended: boolean } | null;
        orgs: Org[];
    };
};

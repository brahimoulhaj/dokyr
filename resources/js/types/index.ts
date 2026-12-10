export type User = {
    id: string;
    email: string;
    role: 'owner' | 'admin' | 'maintainer';
    platform_admin: boolean;
};

export type SharedProps = {
    name: string;
    auth: { user: User | null };
};

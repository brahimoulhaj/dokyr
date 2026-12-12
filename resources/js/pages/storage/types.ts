export type ObjectStore = {
    enabled: boolean;
    domain: string;
    tls_mode: string;
    state: string;
    endpoint: string;
    connection_id: string;
};

export type Bucket = { name: string; created_at: string; size: number; objects: number; truncated: boolean };

export type AccessKey = {
    id: string;
    name: string;
    bucket: string;
    access_key: string;
    permission: 'read' | 'write';
    created_at: string;
};

export type NewAccessKey = AccessKey & { secret_key: string };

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

/** The public URL of the built-in storage, or '' without a domain. */
export const publicUrl = (s: ObjectStore) =>
    s.domain ? `${s.tls_mode === 'http_only' ? 'http' : 'https'}://${s.domain}` : '';

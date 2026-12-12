export type MailRelay = { host: string; port: number; tls: boolean; username?: string; has_password: boolean };

export type MailServer = {
    enabled: boolean;
    status: '' | 'installing' | 'ready' | 'failed';
    state: string;
    hostname: string;
    suggested_hostname?: string;
    last_error?: string;
    ports: number[];
    internal_host: string;
    webmail: boolean;
    webmail_url?: string;
    webmail_state?: string;
    relay?: MailRelay;
    hourly_limit: number;
};

/** The last install or turn-off of the mail server; the panel keeps it in memory. */
export type MailOperation = {
    id: string;
    action: 'install' | 'enable' | 'disable';
    running: boolean;
    error?: string;
    step?: string;
    started_at: string;
    finished_at?: string;
};

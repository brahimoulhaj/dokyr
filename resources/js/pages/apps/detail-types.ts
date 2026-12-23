import type { ComboOption } from '@/components/combobox';

import type { DatabasePromptData } from './DatabasePrompt';
import type { AppMail } from './Mail';
import type { VolumeBackups } from './VolumeBackups';

export const appTabs = ['overview', 'deployments', 'routing', 'logs', 'metrics', 'terminal', 'settings'] as const;
export type AppTab = (typeof appTabs)[number];

export const deploymentPhases = [
    'pulling',
    'building',
    'stopping',
    'starting',
    'health_checking',
    'switching',
    'draining',
    'rolling_back',
] as const;
export type DeploymentPhase = (typeof deploymentPhases)[number];
export type Deployment = {
    id: string;
    status: 'queued' | 'running' | 'succeeded' | 'failed' | 'cancelled' | 'rolled_back';
    image: string;
    commit_sha: string;
    commit_message: string;
    error: string;
    port: number;
    rollback_of: string;
    phase: DeploymentPhase | '';
    phases: { phase: string; at: string }[];
    can_roll_back?: boolean;
    created_at: string;
    started_at: string | null;
    finished_at: string | null;
};

export function isActive(deployment: Deployment) {
    return deployment.status === 'queued' || deployment.status === 'running';
}

export type Mount = {
    type: 'volume' | 'bind' | 'file';
    source: string;
    target: string;
    read_only?: boolean;
    content?: string;
};
export type Process = { name: string; command: string };
export type EnvScope = 'runtime' | 'build' | 'both';
export type EnvMeta = { scope: EnvScope; secret: boolean };
export type HealthCheck = {
    type: 'running' | 'http' | 'tcp';
    path: string;
    expected_status: number;
    interval: number;
    timeout: number;
    retries: number;
    start_period: number;
    drain: number;
};

export type App = {
    /** null: the project's network, as before VPCs. '': isolated. */
    vpc: string | null;
    pending_vpc: string | null;
    id: string;
    name: string;
    source_type: 'image' | 'git';
    image: string;
    registry_id: string;
    git_repository: string;
    git_branch: string;
    git_source_id: string;
    builder: string;
    build_context: string;
    dockerfile_path: string;
    build_options: { spa?: boolean; image?: string; build_command?: string; output_dir?: string };
    port: number;
    start_command: string;
    cpu_limit: number;
    memory_mb: number;
    desired_state: string;
    runtime_state: string;
    needs_redeploy: boolean;
    current_deployment_id: string;
    push_deploy: boolean;
    watch_paths: string[];
    strategy: 'rolling' | 'recreate';
    processes: Process[];
    process_states?: { name: string; state: string }[];
    health?: { status: string; reason: string; checked_at: string; probe: string; restarts: number };
};

export type AppRoute = {
    id: string;
    hostname: string;
    path: string;
    strip_prefix: boolean;
    tls_mode: 'auto' | 'http_only';
    url: string;
};

export type AppDetails = {
    tab: AppTab;
    section: string;
    project: { id: string; name: string };
    project_options: ComboOption[];
    app_options: ComboOption[];
    app: App;
    deployments: Deployment[];
    latest_deployment: Deployment | null;
    current_deployment: Deployment | null;
    deployment_page: number;
    deployment_pages: number;
    routes: AppRoute[];
    health_check?: HealthCheck & { saved: boolean };
    environment?: Record<string, string>;
    environment_meta?: Record<string, EnvMeta>;
    environment_order?: string[];
    mounts?: Mount[];
    volume_backups?: VolumeBackups;
    app_mail?: AppMail;
    database_prompt?: DatabasePromptData | null;
    deploy_hook_token?: string;
    registry_options?: ComboOption[];
    git_options?: (ComboOption & { provider: string })[];
    push_deploy_available?: boolean;
};

import { Head, Link, router, useForm, usePage } from '@inertiajs/react';
import { type FormEvent, type ReactNode, useEffect, useRef, useState } from 'react';

import { Badge, Button, ConfirmButton, cx, Empty, ErrorNote, Field, PageHeader, Panel } from '@/components/ui';
import AppLayout from '@/layouts/AppLayout';
import { useCan } from '@/lib/can';
import { appStatus, timeAgo } from '@/lib/format';
import { useT } from '@/lib/i18n';
import type { SharedProps } from '@/types';

const appTabs = ['deployments', 'logs', 'environment', 'mounts', 'processes', 'health', 'routing', 'settings'] as const;
type AppTab = (typeof appTabs)[number];

type MountItem = {
    type: string;
    source: string;
    target: string;
    read_only?: boolean;
};

type ProcessItem = {
    name: string;
    command: string;
};

type EnvEntry = {
    key: string;
    value: string;
};

type AppData = {
    id: string;
    name: string;
    source_type: string;
    image: string;
    git_repository: string;
    git_branch: string;
    port: number;
    start_command: string;
    cpu_limit: number;
    memory_mb: number;
    desired_state: string;
    runtime_state: string;
    needs_redeploy: boolean;
    current_deployment_id: string;
    deploy_hook_token: string;
    mounts: MountItem[];
    processes: ProcessItem[];
    environment: EnvEntry[];
    updated_at: string;
};

type DeployItem = {
    id: string;
    status: string;
    trigger: string;
    image: string;
    commit_sha: string;
    error: string;
    created_at: string;
};

type RouteItem = {
    id: string;
    hostname: string;
    path: string;
    strip_prefix: boolean;
};

type HealthCheck = {
    type: string;
    path: string;
    expected_status: number;
    interval: number;
    timeout: number;
    retries: number;
    start_period: number;
    drain: number;
};

type Props = {
    tab: AppTab;
    project: { id: string; name: string };
    app: AppData;
    deployments: DeployItem[];
    rollback_targets: Record<string, boolean>;
    routes: RouteItem[];
    health_check: HealthCheck;
};

export default function AppShow({ tab, project, app, deployments, rollback_targets, routes, health_check }: Props) {
    const t = useT();
    const can = useCan();
    const { status } = usePage<SharedProps & { status?: string | null }>().props;
    const base = `/projects/${project.id}/apps/${app.id}`;

    const [busy, setBusy] = useState<string | null>(null);
    const [deleting, setDeleting] = useState(false);
    const [activeLogDep, setActiveLogDep] = useState<string | null>(null);
    const [depLogLines, setDepLogLines] = useState<string[]>([]);
    const [containerLogLines, setContainerLogLines] = useState<string[]>([]);
    const [logProcess, setLogProcess] = useState('');
    const logEndRef = useRef<HTMLDivElement>(null);

    const isDeploying = deployments.some((d) => d.status === 'queued' || d.status === 'running');
    const state = appStatus(
        {
            source_type: app.source_type,
            git_repository: app.git_repository,
            git_branch: app.git_branch,
            image: app.image,
            current_deployment_id: app.current_deployment_id,
            desired_state: app.desired_state,
            runtime_state: app.runtime_state || undefined,
        },
        isDeploying,
    );

    // Stream selected deployment log via SSE.
    useEffect(() => {
        if (!activeLogDep) {
            setDepLogLines([]);
            return;
        }
        setDepLogLines([]);
        const es = new EventSource(`/deployments/${activeLogDep}/log/stream`);
        es.addEventListener('log', (e) => {
            setDepLogLines((prev) => [...prev, (e as MessageEvent<string>).data]);
        });
        es.addEventListener('done', () => {
            es.close();
            router.reload({ only: ['app', 'deployments', 'rollback_targets'] });
        });
        es.onerror = () => es.close();
        return () => es.close();
    }, [activeLogDep]);

    // Stream live container logs when Logs tab is active.
    useEffect(() => {
        if (tab !== 'logs') return;
        setContainerLogLines([]);
        const qs = logProcess ? `?process=${encodeURIComponent(logProcess)}` : '';
        const es = new EventSource(`${base}/logs/stream${qs}`);
        es.addEventListener('log', (e) => {
            setContainerLogLines((prev) => [...prev.slice(-500), (e as MessageEvent<string>).data]);
        });
        es.onerror = () => es.close();
        return () => es.close();
    }, [tab, base, logProcess]);

    useEffect(() => {
        logEndRef.current?.scrollIntoView({ behavior: 'smooth' });
    }, [depLogLines, containerLogLines]);

    function runAction(name: string, path: string) {
        setBusy(name);
        router.post(
            path,
            {},
            {
                preserveScroll: true,
                onFinish: () => setBusy(null),
            },
        );
    }

    // Settings form
    const settingsForm = useForm({
        name: app.name,
        image: app.image,
        port: app.port,
        start_command: app.start_command,
        cpu_limit: app.cpu_limit,
        memory_mb: app.memory_mb,
    });

    function saveSettings(e: FormEvent) {
        e.preventDefault();
        settingsForm.patch(base);
    }

    // Environment form
    const [showEnvValues, setShowEnvValues] = useState(false);
    const [envRaw, setEnvRaw] = useState(() => app.environment.map((e) => `${e.key}=${e.value}`).join('\n'));
    function saveEnvironment(e: FormEvent) {
        e.preventDefault();
        setBusy('env');
        router.put(`${base}/environment`, { raw: envRaw }, { onFinish: () => setBusy(null) });
    }

    // Mounts form
    const [mountType, setMountType] = useState('volume');
    const [mountSource, setMountSource] = useState('');
    const [mountTarget, setMountTarget] = useState('');
    function addMount(e: FormEvent) {
        e.preventDefault();
        if (!mountSource.trim() || !mountTarget.trim()) return;
        const next = [
            ...(app.mounts ?? []),
            { type: mountType, source: mountSource.trim(), target: mountTarget.trim() },
        ];
        setBusy('mounts');
        router.put(
            `${base}/mounts`,
            { mounts: next },
            {
                onSuccess: () => {
                    setMountSource('');
                    setMountTarget('');
                },
                onFinish: () => setBusy(null),
            },
        );
    }
    function removeMount(idx: number) {
        const next = (app.mounts ?? []).filter((_, i) => i !== idx);
        setBusy('mounts');
        router.put(`${base}/mounts`, { mounts: next }, { onFinish: () => setBusy(null) });
    }

    // Processes form
    const [procName, setProcName] = useState('');
    const [procCmd, setProcCmd] = useState('');
    function addProcess(e: FormEvent) {
        e.preventDefault();
        if (!procName.trim() || !procCmd.trim()) return;
        const next = [...(app.processes ?? []), { name: procName.trim(), command: procCmd.trim() }];
        setBusy('processes');
        router.put(
            `${base}/processes`,
            { processes: next },
            {
                onSuccess: () => {
                    setProcName('');
                    setProcCmd('');
                },
                onFinish: () => setBusy(null),
            },
        );
    }
    function removeProcess(name: string) {
        const next = (app.processes ?? []).filter((p) => p.name !== name);
        setBusy('processes');
        router.put(`${base}/processes`, { processes: next }, { onFinish: () => setBusy(null) });
    }

    // Health check form
    const hcForm = useForm({
        type: health_check.type || 'tcp',
        path: health_check.path || '/',
        expected_status: health_check.expected_status || 0,
        interval: health_check.interval || 2,
        timeout: health_check.timeout || 5,
        retries: health_check.retries || 3,
        start_period: health_check.start_period || 30,
        drain: health_check.drain ?? 10,
    });
    function saveHealth(e: FormEvent) {
        e.preventDefault();
        hcForm.put(`${base}/health`);
    }

    // Routing form
    const routeForm = useForm({ hostname: '', path: '/', strip_prefix: false });
    function addRoute(e: FormEvent) {
        e.preventDefault();
        routeForm.post(`${base}/routes`, {
            onSuccess: () => routeForm.reset(),
        });
    }
    function removeRoute(id: string) {
        router.delete(`${base}/routes/${id}`);
    }

    function removeApp() {
        setDeleting(true);
        router.delete(base, {
            onFinish: () => setDeleting(false),
        });
    }

    const tabLabels: Record<AppTab, string> = {
        deployments: 'Deployments',
        logs: 'Logs',
        environment: 'Environment',
        mounts: 'Mounts',
        processes: 'Processes',
        health: 'Health check',
        routing: t.routing.title,
        settings: t.common.settings,
    };

    const settingsError = settingsForm.errors.name ?? settingsForm.errors.image ?? settingsForm.errors.port;

    return (
        <div className="space-y-6">
            <Head title={`${app.name} · ${project.name}`} />
            <PageHeader
                crumbs={
                    <nav className="flex items-center gap-1.5 text-xs text-muted">
                        <Link href="/projects" className="hover:text-fg">
                            {t.projects.title}
                        </Link>
                        <span aria-hidden>/</span>
                        <Link href={`/projects/${project.id}`} className="hover:text-fg">
                            {project.name}
                        </Link>
                        <span aria-hidden>/</span>
                        <span className="text-fg">{app.name}</span>
                    </nav>
                }
                title={app.name}
                subtitle={
                    <span className="flex flex-wrap items-center gap-2">
                        <Badge tone={state.tone}>{state.label}</Badge>
                        {app.needs_redeploy && <Badge tone="warn">Changes pending redeploy</Badge>}
                        <span dir="ltr" className="font-mono text-xs">
                            {app.source_type === 'git'
                                ? `${app.git_repository} (${app.git_branch})`
                                : app.image || app.source_type}
                        </span>
                    </span>
                }
                actions={
                    <div className="flex flex-wrap items-center gap-2">
                        <Button disabled={busy !== null} onClick={() => runAction('deploy', `${base}/deploy`)}>
                            {busy === 'deploy' ? 'Deploying…' : app.current_deployment_id ? 'Redeploy' : 'Deploy'}
                        </Button>
                        {app.current_deployment_id &&
                            (app.desired_state === 'stopped' ? (
                                <Button
                                    variant="ghost"
                                    disabled={busy !== null}
                                    onClick={() => runAction('start', `${base}/start`)}
                                >
                                    Start
                                </Button>
                            ) : (
                                <>
                                    <Button
                                        variant="ghost"
                                        disabled={busy !== null}
                                        onClick={() => runAction('restart', `${base}/restart`)}
                                    >
                                        Restart
                                    </Button>
                                    <Button
                                        variant="ghost"
                                        disabled={busy !== null}
                                        onClick={() => runAction('stop', `${base}/stop`)}
                                    >
                                        Stop
                                    </Button>
                                </>
                            ))}
                    </div>
                }
            />

            {status && status.startsWith('deploy-error:') && (
                <ErrorNote>{status.replace('deploy-error: ', '')}</ErrorNote>
            )}

            <nav className="flex gap-1 overflow-x-auto overflow-y-hidden border-b border-line" aria-label={app.name}>
                {appTabs.map((name) => (
                    <Link
                        key={name}
                        href={`${base}?tab=${name}`}
                        className={cx(
                            'border-b-2 px-3 py-1.5 text-sm whitespace-nowrap',
                            name === tab ? 'border-accent text-fg' : 'border-transparent text-muted hover:text-fg',
                        )}
                        aria-current={name === tab ? 'page' : undefined}
                    >
                        {tabLabels[name]}
                    </Link>
                ))}
            </nav>

            {tab === 'deployments' && (
                <div className="space-y-4">
                    <Panel title="Deployments">
                        {deployments.length === 0 ? (
                            <Empty title={t.lists.neverDeployed}>Click Deploy above to build and start this app.</Empty>
                        ) : (
                            <ul className="divide-y divide-line">
                                {deployments.map((d) => {
                                    const active = d.status === 'queued' || d.status === 'running';
                                    return (
                                        <li
                                            key={d.id}
                                            className="flex flex-wrap items-center justify-between gap-3 px-4 py-3 text-sm"
                                        >
                                            <div className="min-w-0">
                                                <div className="flex items-center gap-2">
                                                    <span className="font-mono text-xs text-fg">
                                                        {d.commit_sha
                                                            ? d.commit_sha.slice(0, 7)
                                                            : d.image || d.id.slice(0, 8)}
                                                    </span>
                                                    <span className="text-xs text-muted">({d.trigger})</span>
                                                </div>
                                                {d.error && <p className="text-xs text-danger">{d.error}</p>}
                                            </div>
                                            <div className="flex flex-wrap items-center gap-2 text-xs text-muted">
                                                <Badge
                                                    tone={
                                                        d.status === 'succeeded'
                                                            ? 'accent'
                                                            : d.status === 'failed'
                                                              ? 'danger'
                                                              : active
                                                                ? 'warn'
                                                                : 'muted'
                                                    }
                                                >
                                                    {d.status}
                                                </Badge>
                                                <span>{timeAgo(d.created_at)}</span>
                                                <Button
                                                    variant="ghost"
                                                    onClick={() => setActiveLogDep(activeLogDep === d.id ? null : d.id)}
                                                >
                                                    {activeLogDep === d.id ? 'Hide log' : 'Log'}
                                                </Button>
                                                {active && (
                                                    <Button
                                                        variant="ghost"
                                                        onClick={() =>
                                                            runAction('cancel', `${base}/deployments/${d.id}/cancel`)
                                                        }
                                                    >
                                                        Cancel
                                                    </Button>
                                                )}
                                                {rollback_targets?.[d.id] && (
                                                    <Button
                                                        variant="ghost"
                                                        onClick={() =>
                                                            runAction(
                                                                'rollback',
                                                                `${base}/deployments/${d.id}/rollback`,
                                                            )
                                                        }
                                                    >
                                                        Rollback
                                                    </Button>
                                                )}
                                            </div>
                                        </li>
                                    );
                                })}
                            </ul>
                        )}
                    </Panel>

                    {activeLogDep && (
                        <Panel
                            title={`Deployment log (${activeLogDep.slice(0, 10)})`}
                            actions={
                                <Button variant="ghost" onClick={() => setActiveLogDep(null)}>
                                    Close
                                </Button>
                            }
                        >
                            <pre
                                dir="ltr"
                                className="max-h-96 overflow-auto bg-bg p-4 font-mono text-xs leading-relaxed text-fg"
                            >
                                {depLogLines.length === 0 ? 'Waiting for log output…' : depLogLines.join('\n')}
                                <div ref={logEndRef} />
                            </pre>
                        </Panel>
                    )}
                </div>
            )}

            {tab === 'logs' && (
                <Panel
                    title="Live container logs"
                    actions={
                        app.processes.length > 0 ? (
                            <select
                                value={logProcess}
                                onChange={(e) => setLogProcess(e.target.value)}
                                className="h-8 border border-line bg-bg px-2 text-xs text-fg"
                            >
                                <option value="">main</option>
                                {app.processes.map((p) => (
                                    <option key={p.name} value={p.name}>
                                        {p.name}
                                    </option>
                                ))}
                            </select>
                        ) : undefined
                    }
                >
                    <pre
                        dir="ltr"
                        className="max-h-[32rem] overflow-auto bg-bg p-4 font-mono text-xs leading-relaxed text-fg"
                    >
                        {containerLogLines.length === 0 ? 'No log output yet…' : containerLogLines.join('\n')}
                        <div ref={logEndRef} />
                    </pre>
                </Panel>
            )}

            {tab === 'environment' && (
                <Panel
                    title="Environment variables"
                    actions={
                        <Button variant="ghost" onClick={() => setShowEnvValues((v) => !v)}>
                            {showEnvValues ? 'Mask values' : 'Edit / reveal'}
                        </Button>
                    }
                >
                    {!showEnvValues ? (
                        app.environment.length === 0 ? (
                            <Empty title="No environment variables">
                                Click “Edit / reveal” to add KEY=VALUE pairs.
                            </Empty>
                        ) : (
                            <ul className="divide-y divide-line font-mono text-xs">
                                {app.environment.map((item) => (
                                    <li key={item.key} className="px-4 py-2.5 text-fg">
                                        {item.key}=••••••••
                                    </li>
                                ))}
                            </ul>
                        )
                    ) : (
                        <form onSubmit={saveEnvironment} className="space-y-4 p-5">
                            <textarea
                                dir="ltr"
                                rows={10}
                                value={envRaw}
                                onChange={(e) => setEnvRaw(e.target.value)}
                                placeholder="KEY=value"
                                className="w-full border border-line bg-bg p-3 font-mono text-xs text-fg"
                            />
                            {status === 'env-updated' && <p className="text-xs text-accent">{t.common.saved}</p>}
                            <Button type="submit" disabled={busy === 'env'}>
                                {busy === 'env' ? t.common.saving : t.common.save}
                            </Button>
                        </form>
                    )}
                </Panel>
            )}

            {tab === 'mounts' && (
                <div className="space-y-4">
                    <Panel title="Add mount">
                        <form onSubmit={addMount} className="flex max-w-2xl flex-wrap items-end gap-3 p-4">
                            <label className="block space-y-1 text-xs text-muted">
                                <span>Type</span>
                                <select
                                    value={mountType}
                                    onChange={(e) => setMountType(e.target.value)}
                                    className="block h-9 border border-line bg-bg px-3 text-sm text-fg"
                                >
                                    <option value="volume">Docker volume</option>
                                    {can.admin && <option value="bind">Host path (bind)</option>}
                                </select>
                            </label>
                            <div className="min-w-[10rem] flex-1">
                                <Field
                                    label={mountType === 'bind' ? 'Host path' : 'Volume name'}
                                    name="source"
                                    dir="ltr"
                                    placeholder={mountType === 'bind' ? '/srv/data' : 'wp-content'}
                                    value={mountSource}
                                    onChange={(e) => setMountSource(e.target.value)}
                                />
                            </div>
                            <div className="min-w-[10rem] flex-1">
                                <Field
                                    label="Container path"
                                    name="target"
                                    dir="ltr"
                                    placeholder="/var/www/html/wp-content"
                                    value={mountTarget}
                                    onChange={(e) => setMountTarget(e.target.value)}
                                />
                            </div>
                            <Button type="submit" disabled={busy === 'mounts'}>
                                Add
                            </Button>
                        </form>
                    </Panel>
                    <Panel title="Configured mounts">
                        {app.mounts.length === 0 ? (
                            <Empty title="No mounts configured" />
                        ) : (
                            <ul className="divide-y divide-line font-mono text-xs">
                                {app.mounts.map((m, i) => (
                                    <li key={i} className="flex items-center justify-between gap-3 px-4 py-2.5">
                                        <span>
                                            <Badge tone="muted">{m.type || 'volume'}</Badge> {m.source} → {m.target}
                                        </span>
                                        <Button variant="ghost" onClick={() => removeMount(i)}>
                                            {t.common.remove}
                                        </Button>
                                    </li>
                                ))}
                            </ul>
                        )}
                    </Panel>
                </div>
            )}

            {tab === 'processes' && (
                <div className="space-y-4">
                    <Panel title="Add extra process">
                        <form onSubmit={addProcess} className="flex max-w-2xl flex-wrap items-end gap-3 p-4">
                            <div className="min-w-[8rem] flex-1">
                                <Field
                                    label="Process name"
                                    name="proc_name"
                                    dir="ltr"
                                    placeholder="worker"
                                    value={procName}
                                    onChange={(e) => setProcName(e.target.value)}
                                />
                            </div>
                            <div className="min-w-[14rem] flex-[2]">
                                <Field
                                    label="Command"
                                    name="proc_cmd"
                                    dir="ltr"
                                    placeholder="php artisan queue:work"
                                    value={procCmd}
                                    onChange={(e) => setProcCmd(e.target.value)}
                                />
                            </div>
                            <Button type="submit" disabled={busy === 'processes'}>
                                Add
                            </Button>
                        </form>
                    </Panel>
                    <Panel title="Configured processes">
                        {app.processes.length === 0 ? (
                            <Empty title="No extra processes configured" />
                        ) : (
                            <ul className="divide-y divide-line font-mono text-xs">
                                {app.processes.map((proc) => (
                                    <li key={proc.name} className="flex items-center justify-between gap-3 px-4 py-2.5">
                                        <span>
                                            <span className="text-accent">{proc.name}</span>: {proc.command}
                                        </span>
                                        <Button variant="ghost" onClick={() => removeProcess(proc.name)}>
                                            {t.common.remove}
                                        </Button>
                                    </li>
                                ))}
                            </ul>
                        )}
                    </Panel>
                </div>
            )}

            {tab === 'health' && (
                <Panel title="Health check">
                    <form onSubmit={saveHealth} className="max-w-lg space-y-4 p-5">
                        <label className="block space-y-1 text-xs text-muted">
                            <span>Type</span>
                            <select
                                value={hcForm.data.type}
                                onChange={(e) => hcForm.setData('type', e.target.value)}
                                className="block h-9 w-full border border-line bg-bg px-3 text-sm text-fg"
                            >
                                <option value="tcp">TCP (port accepts connections)</option>
                                <option value="http">HTTP (GET path returns 2xx/3xx)</option>
                                <option value="running">Running (container stays up)</option>
                            </select>
                        </label>
                        {hcForm.data.type === 'http' && (
                            <Field
                                label="HTTP Path"
                                name="path"
                                dir="ltr"
                                value={hcForm.data.path}
                                onChange={(e) => hcForm.setData('path', e.target.value)}
                            />
                        )}
                        <div className="grid grid-cols-2 gap-3">
                            <Field
                                label="Interval (s)"
                                name="interval"
                                type="number"
                                min={1}
                                value={String(hcForm.data.interval)}
                                onChange={(e) => hcForm.setData('interval', Number(e.target.value) || 2)}
                            />
                            <Field
                                label="Timeout (s)"
                                name="timeout"
                                type="number"
                                min={1}
                                value={String(hcForm.data.timeout)}
                                onChange={(e) => hcForm.setData('timeout', Number(e.target.value) || 5)}
                            />
                            <Field
                                label="Retries"
                                name="retries"
                                type="number"
                                min={1}
                                value={String(hcForm.data.retries)}
                                onChange={(e) => hcForm.setData('retries', Number(e.target.value) || 3)}
                            />
                            <Field
                                label="Start period (s)"
                                name="start_period"
                                type="number"
                                min={0}
                                value={String(hcForm.data.start_period)}
                                onChange={(e) => hcForm.setData('start_period', Number(e.target.value) || 0)}
                            />
                        </div>
                        {status === 'health-updated' && <p className="text-xs text-accent">{t.common.saved}</p>}
                        <Button type="submit" disabled={hcForm.processing}>
                            {hcForm.processing ? t.common.saving : t.common.save}
                        </Button>
                    </form>
                </Panel>
            )}

            {tab === 'routing' && (
                <div className="space-y-4">
                    <Panel title="Add domain / route">
                        <form onSubmit={addRoute} className="flex max-w-2xl flex-wrap items-end gap-3 p-4">
                            <div className="min-w-[14rem] flex-1">
                                <Field
                                    label="Hostname"
                                    name="hostname"
                                    dir="ltr"
                                    required
                                    placeholder="app.example.com"
                                    value={routeForm.data.hostname}
                                    onChange={(e) => routeForm.setData('hostname', e.target.value)}
                                />
                            </div>
                            <div className="w-36">
                                <Field
                                    label="Path"
                                    name="path"
                                    dir="ltr"
                                    value={routeForm.data.path}
                                    onChange={(e) => routeForm.setData('path', e.target.value)}
                                />
                            </div>
                            <Button type="submit" disabled={routeForm.processing}>
                                Add route
                            </Button>
                            {routeForm.errors.hostname && (
                                <div className="w-full">
                                    <ErrorNote>{routeForm.errors.hostname}</ErrorNote>
                                </div>
                            )}
                        </form>
                    </Panel>
                    <Panel title={t.routing.title}>
                        {routes.length === 0 ? (
                            <Empty title={t.routing.appNone}>{t.routing.appNoneHint}</Empty>
                        ) : (
                            <ul className="divide-y divide-line text-sm">
                                {routes.map((rt) => (
                                    <li key={rt.id} className="flex items-center justify-between gap-3 px-4 py-3">
                                        <span className="text-accent" dir="ltr">
                                            {rt.hostname}
                                            {rt.path && rt.path !== '/' ? rt.path : ''}
                                        </span>
                                        {can.remove && (
                                            <ConfirmButton
                                                label={t.common.remove}
                                                confirm={t.common.yesRemove}
                                                onConfirm={() => removeRoute(rt.id)}
                                            />
                                        )}
                                    </li>
                                ))}
                            </ul>
                        )}
                    </Panel>
                </div>
            )}

            {tab === 'settings' && (
                <div className="space-y-6">
                    <Panel title={t.common.settings}>
                        <div className="divide-y divide-line">
                            <form onSubmit={saveSettings} className="max-w-lg space-y-4 p-5">
                                <Field
                                    label={t.common.name}
                                    name="name"
                                    required
                                    maxLength={64}
                                    value={settingsForm.data.name}
                                    onChange={(e) => settingsForm.setData('name', e.target.value)}
                                />
                                <Field
                                    label="Image"
                                    name="image"
                                    dir="ltr"
                                    value={settingsForm.data.image}
                                    onChange={(e) => settingsForm.setData('image', e.target.value)}
                                />
                                <Field
                                    label="Port"
                                    name="port"
                                    dir="ltr"
                                    type="number"
                                    min={0}
                                    max={65535}
                                    value={String(settingsForm.data.port)}
                                    onChange={(e) => settingsForm.setData('port', Number(e.target.value) || 0)}
                                />
                                <Field
                                    label="Start command"
                                    name="start_command"
                                    dir="ltr"
                                    value={settingsForm.data.start_command}
                                    onChange={(e) => settingsForm.setData('start_command', e.target.value)}
                                />
                                <div className="grid grid-cols-2 gap-3">
                                    <Field
                                        label="CPU limit (0 = unlimited)"
                                        name="cpu_limit"
                                        type="number"
                                        step="0.5"
                                        min={0}
                                        value={String(settingsForm.data.cpu_limit)}
                                        onChange={(e) => settingsForm.setData('cpu_limit', Number(e.target.value) || 0)}
                                    />
                                    <Field
                                        label="Memory limit MB (0 = unlimited)"
                                        name="memory_mb"
                                        type="number"
                                        min={0}
                                        value={String(settingsForm.data.memory_mb)}
                                        onChange={(e) => settingsForm.setData('memory_mb', Number(e.target.value) || 0)}
                                    />
                                </div>
                                {settingsError && <ErrorNote>{settingsError}</ErrorNote>}
                                {status === 'app-updated' && <p className="text-xs text-accent">{t.common.saved}</p>}
                                <Button type="submit" disabled={settingsForm.processing}>
                                    {settingsForm.processing ? t.common.saving : t.common.save}
                                </Button>
                            </form>

                            <div className="space-y-3 p-5">
                                <h3 className="text-sm font-medium">Deploy webhook</h3>
                                {app.deploy_hook_token ? (
                                    <div className="space-y-2">
                                        <code
                                            dir="ltr"
                                            className="block break-all border border-line bg-bg p-2.5 font-mono text-xs"
                                        >
                                            POST /api/hooks/deploy/{app.deploy_hook_token}
                                        </code>
                                        <Button variant="ghost" onClick={() => router.delete(`${base}/deploy-hook`)}>
                                            Disable webhook
                                        </Button>
                                    </div>
                                ) : (
                                    <Button variant="ghost" onClick={() => runAction('hook', `${base}/deploy-hook`)}>
                                        Enable deploy webhook
                                    </Button>
                                )}
                            </div>

                            {can.remove && (
                                <div className="p-5">
                                    <ConfirmButton
                                        label={t.common.delete}
                                        confirm={t.common.yesDelete}
                                        pending={deleting}
                                        onConfirm={removeApp}
                                    />
                                </div>
                            )}
                        </div>
                    </Panel>
                </div>
            )}
        </div>
    );
}

AppShow.layout = (page: ReactNode) => <AppLayout>{page}</AppLayout>;

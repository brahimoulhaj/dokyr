import { Link, router, usePage } from '@inertiajs/react';
import type { Icon } from '@phosphor-icons/react';
import { ClockCounterClockwise } from '@phosphor-icons/react/dist/csr/ClockCounterClockwise';
import { Database } from '@phosphor-icons/react/dist/csr/Database';
import { EnvelopeSimple } from '@phosphor-icons/react/dist/csr/EnvelopeSimple';
import { FolderSimple } from '@phosphor-icons/react/dist/csr/FolderSimple';
import { GearSix } from '@phosphor-icons/react/dist/csr/GearSix';
import { GitBranch } from '@phosphor-icons/react/dist/csr/GitBranch';
import { Globe } from '@phosphor-icons/react/dist/csr/Globe';
import { HardDrives } from '@phosphor-icons/react/dist/csr/HardDrives';
import { Key } from '@phosphor-icons/react/dist/csr/Key';
import { Package } from '@phosphor-icons/react/dist/csr/Package';
import { Plus } from '@phosphor-icons/react/dist/csr/Plus';
import { Robot } from '@phosphor-icons/react/dist/csr/Robot';
import { SquaresFour } from '@phosphor-icons/react/dist/csr/SquaresFour';
import { Timer } from '@phosphor-icons/react/dist/csr/Timer';
import { Vault } from '@phosphor-icons/react/dist/csr/Vault';
import { useQuery } from '@tanstack/react-query';
import { type ReactNode, useState } from 'react';

import { NewProjectSheet } from '@/components/NewProjectSheet';
import { cx } from '@/components/ui';
import { agentNeedsAttention, agentShownStatus, agentsQuery } from '@/lib/agents';
import { useT } from '@/lib/i18n';

import { useCan } from '@/lib/can';
import { type SettingsTab, useSettingsTabLabels, useSettingsTabs } from '@/lib/settings-tabs';
import type { SharedProps, SidebarProject } from '@/types';

const PROJECTS_SHOWN = 5;

/** The sidebar of web/src/components/sidebar.tsx: top-level pages, then Workloads,
 * Infrastructure and System groups. On a phone it is one row of the top-level items. */
export function Sidebar() {
    const page = usePage<SharedProps>();
    const { sidebar } = page.props;
    const t = useT();
    const ts = t.shell;
    const can = useCan();
    const settingsTabs = useSettingsTabs();
    const settingsLabels = useSettingsTabLabels();
    const recent = sidebar?.recent_projects ?? [];
    const agents = useQuery(agentsQuery).data;
    const failingAgents = agents?.filter((a) => agentNeedsAttention(agentShownStatus(a))).length ?? 0;
    const runningAgents = agents?.filter((a) => agentShownStatus(a) === 'running').length ?? 0;
    const [creatingProject, setCreatingProject] = useState(false);

    const [path, query = ''] = page.url.split('?');
    const onSettings = path.startsWith('/settings');
    const rawTab = new URLSearchParams(query).get('tab');
    const settingsTab: SettingsTab = settingsTabs.includes(rawTab as SettingsTab) ? (rawTab as SettingsTab) : 'general';

    return (
        <nav
            aria-label={ts.navigation}
            className="flex gap-1 overflow-x-auto p-2 md:flex-col md:gap-0.5 md:overflow-visible"
        >
            <NavItem href="/" exact icon={SquaresFour} label={ts.overview} />
            <NavItem href="/activity" icon={ClockCounterClockwise} label={ts.activity} />

            <Group label={ts.groupWorkloads}>
                <div className="group relative">
                    <NavItem
                        href="/projects"
                        exact
                        icon={FolderSimple}
                        label={ts.projects}
                        trailing={
                            <span className="group-focus-within:opacity-0 group-hover:opacity-0">
                                <Count n={sidebar?.projects_count} />
                            </span>
                        }
                    />
                    <AddButton
                        label={t.projects.newProject}
                        onClick={() => setCreatingProject(true)}
                        className="end-1.5"
                    />
                </div>
                {recent.length > 0 && (
                    <ul className="ms-5 hidden border-s border-line ps-1.5 md:block">
                        {recent.map((p) => (
                            <ProjectItem
                                key={p.id}
                                project={p}
                                onNewApp={() => router.visit(`/projects/${p.id}/new`)}
                            />
                        ))}
                        {(sidebar?.projects_count ?? 0) > PROJECTS_SHOWN && (
                            <li>
                                <Link href="/projects" className="block px-2 py-1 text-xs text-muted hover:text-fg">
                                    {ts.allProjects(sidebar!.projects_count)}
                                </Link>
                            </li>
                        )}
                    </ul>
                )}
                <NavItem
                    href="/databases"
                    icon={Database}
                    label={ts.databases}
                    trailing={
                        <span className="flex items-center gap-1.5">
                            {(sidebar?.databases_failing ?? 0) > 0 && (
                                <Dot tone="danger" title={ts.databasesFailing(sidebar!.databases_failing)} />
                            )}
                            <Count n={sidebar?.databases_count} />
                        </span>
                    }
                />
                <NavItem
                    href="/agents"
                    icon={Robot}
                    label="AI Agents"
                    trailing={
                        <span className="flex items-center gap-1.5">
                            {failingAgents > 0 ? (
                                <Dot tone="danger" title={`${failingAgents} agent(s) need attention`} />
                            ) : (
                                runningAgents > 0 && <Dot tone="ok" title={`${runningAgents} agent(s) running`} />
                            )}
                            <Count n={agents?.length} />
                        </span>
                    }
                />
            </Group>

            <Group label={ts.groupInfrastructure}>
                <NavItem href="/domains" icon={Globe} label={t.routing.domains} />
                <NavItem href="/mail" icon={EnvelopeSimple} label={t.mail.title} />
                <NavItem
                    href="/storage"
                    icon={HardDrives}
                    label={ts.storage}
                    trailing={
                        sidebar?.storage && (
                            <StorageState enabled={sidebar.storage.enabled} state={sidebar.storage.state} />
                        )
                    }
                />
                <NavItem
                    href="/registry"
                    icon={Package}
                    label={ts.registry}
                    trailing={<Count n={sidebar?.registries_count} />}
                />
                <NavItem
                    href="/git"
                    icon={GitBranch}
                    label={t.settingsGit.title}
                    trailing={<Count n={sidebar?.git_sources_count} />}
                />
            </Group>

            <Group label={ts.groupSystem}>
                {can.admin && <NavItem href="/backups" icon={Vault} label={t.settingsBackup.title} />}
                {can.admin && <NavItem href="/cron" icon={Timer} label={t.cronJobs.title} />}
                <NavItem href="/tokens" icon={Key} label={t.settingsTokens.title} />
                <NavItem href="/settings" icon={GearSix} label={t.common.settings} />
                {onSettings && (
                    <ul className="ms-5 hidden border-s border-line ps-1.5 md:block">
                        {settingsTabs.map((tab) => (
                            <li key={tab}>
                                <Link
                                    href={`/settings?tab=${tab}`}
                                    aria-current={tab === settingsTab ? 'page' : undefined}
                                    className={cx(
                                        'block truncate px-2 py-1 text-xs',
                                        tab === settingsTab ? 'text-accent' : 'text-muted hover:text-fg',
                                    )}
                                >
                                    {settingsLabels[tab]}
                                </Link>
                            </li>
                        ))}
                    </ul>
                )}
            </Group>
            <NewProjectSheet open={creatingProject} onOpenChange={setCreatingProject} />
        </nav>
    );
}

/** A titled group; on a phone only its items show, in the one row. */
function Group({ label, children }: { label: string; children: ReactNode }) {
    return (
        <div role="group" aria-label={label} className="contents md:block md:pt-4">
            <p
                aria-hidden
                className="hidden px-3 pb-1.5 font-pixel text-[10px] tracking-wider text-muted/70 uppercase md:block"
            >
                {label}
            </p>
            {children}
        </div>
    );
}

// Each item's icon is drawn outlined, and solid (fill weight) while its page is open.
function NavItem({
    href,
    icon: ItemIcon,
    label,
    exact,
    trailing,
}: {
    href: string;
    icon: Icon;
    label: string;
    exact?: boolean;
    trailing?: ReactNode;
}) {
    const path = usePage().url.split('?')[0];
    const active = exact ? path === href : path === href || path.startsWith(href + '/');

    return (
        <Link
            href={href}
            aria-current={active ? 'page' : undefined}
            className={cx(
                'flex items-center gap-2.5 border px-3 py-1.5 text-sm whitespace-nowrap',
                active ? 'border-line bg-raised text-fg' : 'border-transparent text-muted hover:text-fg',
            )}
        >
            <ItemIcon
                aria-hidden
                size={16}
                weight={active ? 'fill' : 'regular'}
                className={cx('shrink-0', active && 'text-accent')}
            />
            <span className="min-w-0 flex-1 truncate">{label}</span>
            {trailing && <span className="hidden shrink-0 md:inline-flex">{trailing}</span>}
        </Link>
    );
}

function ProjectItem({ project: p, onNewApp }: { project: SidebarProject; onNewApp: () => void }) {
    const path = usePage().url.split('?')[0];
    const href = `/projects/${p.id}`;
    const active = path === href || path.startsWith(href + '/');
    const ts = useT().shell;

    return (
        <li className="group relative">
            <Link
                href={href}
                title={ts.appsRunning(p.apps_running, p.app_count)}
                aria-current={active ? 'page' : undefined}
                className={cx(
                    'flex items-center gap-2 px-2 py-1 text-xs hover:text-fg',
                    active ? 'text-fg' : 'text-muted',
                )}
            >
                <Dot tone={p.apps_stopped > 0 ? 'warn' : p.apps_running > 0 ? 'ok' : 'idle'} />
                <span className={cx('min-w-0 flex-1 truncate', active && 'text-accent')}>{p.name}</span>
                <span className="shrink-0 tabular-nums text-muted/70 group-focus-within:opacity-0 group-hover:opacity-0">
                    {p.app_count}
                </span>
            </Link>
            <AddButton label={ts.newAppIn(p.name)} onClick={onNewApp} />
        </li>
    );
}

function Count({ n }: { n: number | undefined }) {
    if (n === undefined) return null;
    return (
        <span className="min-w-5 border border-line px-1 text-center text-[10px] leading-4 tabular-nums text-muted">
            {n}
        </span>
    );
}

function Dot({ tone, title }: { tone: 'ok' | 'warn' | 'danger' | 'idle'; title?: string }) {
    const color = {
        ok: 'bg-accent',
        warn: 'bg-warn',
        danger: 'bg-danger',
        idle: 'bg-line-strong',
    }[tone];
    return (
        <span
            role={title ? 'img' : undefined}
            aria-label={title}
            title={title}
            aria-hidden={!title}
            className={cx('size-1.5 shrink-0 rounded-full', color)}
        />
    );
}

function StorageState({ enabled, state }: { enabled: boolean; state: string }) {
    const ts = useT().shell;
    const running = enabled && state === 'running';
    return (
        <span className="flex items-center gap-1.5 text-[10px] text-muted">
            <Dot tone={running ? 'ok' : enabled ? 'warn' : 'idle'} />
            {running ? ts.on : enabled ? state || ts.starting : ts.off}
        </span>
    );
}

function AddButton({ label, onClick, className }: { label: string; onClick: () => void; className?: string }) {
    return (
        <button
            type="button"
            onClick={onClick}
            aria-label={label}
            title={label}
            className={cx(
                'absolute inset-y-0 end-0 hidden items-center px-2 text-muted opacity-0 group-hover:opacity-100 hover:text-accent focus-visible:opacity-100 focus-visible:outline-1 focus-visible:outline-accent md:flex',
                className,
            )}
        >
            <Plus aria-hidden size={12} weight="bold" />
        </button>
    );
}

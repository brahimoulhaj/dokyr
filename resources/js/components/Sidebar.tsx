import { Link, usePage } from '@inertiajs/react';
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
import { SquaresFour } from '@phosphor-icons/react/dist/csr/SquaresFour';
import { Timer } from '@phosphor-icons/react/dist/csr/Timer';
import { Vault } from '@phosphor-icons/react/dist/csr/Vault';
import type { ReactNode } from 'react';

import { cx } from '@legacy/components/ui';
import { useT } from '@legacy/lib/i18n';

import { useCan } from '@/lib/can';

/** The sidebar of web/src/components/sidebar.tsx: top-level pages, then Workloads,
 * Infrastructure and System groups. On a phone it is one row of the top-level items. */
export function Sidebar() {
    const t = useT();
    const ts = t.shell;
    const can = useCan();

    return (
        <nav
            aria-label={ts.navigation}
            className="flex gap-1 overflow-x-auto p-2 md:flex-col md:gap-0.5 md:overflow-visible"
        >
            <NavItem href="/" exact icon={SquaresFour} label={ts.overview} />
            <NavItem href="/activity" icon={ClockCounterClockwise} label={ts.activity} />

            <Group label={ts.groupWorkloads}>
                <NavItem href="/projects" icon={FolderSimple} label={ts.projects} />
                <NavItem href="/databases" icon={Database} label={ts.databases} />
            </Group>

            <Group label={ts.groupInfrastructure}>
                <NavItem href="/routing" icon={Globe} label={t.routing.title} />
                <NavItem href="/mail" icon={EnvelopeSimple} label={t.mail.title} />
                <NavItem href="/storage" icon={HardDrives} label={ts.storage} />
                <NavItem href="/registry" icon={Package} label={ts.registry} />
                <NavItem href="/git" icon={GitBranch} label={t.settingsGit.title} />
            </Group>

            <Group label={ts.groupSystem}>
                {can.admin && <NavItem href="/backups" icon={Vault} label={t.settingsBackup.title} />}
                {can.admin && <NavItem href="/cron" icon={Timer} label={t.cronJobs.title} />}
                <NavItem href="/tokens" icon={Key} label={t.settingsTokens.title} />
                <NavItem href="/settings" icon={GearSix} label={t.common.settings} />
            </Group>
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
function NavItem({ href, icon: ItemIcon, label, exact }: { href: string; icon: Icon; label: string; exact?: boolean }) {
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
        </Link>
    );
}

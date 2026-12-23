import { usePowerDNS } from '@/lib/powerdns';
import { useQuery } from '@tanstack/react-query';
import { requestJson } from '@/lib/json';
import { listen } from '@/lib/live';
import type { MailOperation } from '@/pages/mail/ServerTypes';
import InstallLog from '@/pages/mail/InstallLog';
import { Sheet } from '@/components/sheet';
import { useCan } from '@/lib/can';
import { PowerDNSLogs } from './powerdns';
import { ServiceOperationCard, useServiceOperation } from './service-operation';
import { Popover } from '@base-ui/react/popover';
import { Link, router } from '@inertiajs/react';
import { chime } from '@yusufceng1z/ding';
import { useCallback, useEffect, useRef, useState } from 'react';

import type { PanelJob } from '@/types';
import type { QueueDeployment } from '@/components/QueueMenu';
import { Button } from '@/components/ui';
import { deploymentVersion, duration } from '@/lib/format';
import { useT } from '@/lib/i18n';
import { postJSON } from '@/lib/passkeys';
import { agentOperationTitle, useAgentOperations } from '@/lib/agents';

type Ended = { d: QueueDeployment; done: QueueDeployment };
const endedMs: Partial<Record<QueueDeployment['status'], number>> = {
    succeeded: 8000,
    cancelled: 5000,
};

export function DeployToasts({
    deployments,
    canCancel,
    databaseJobs,
}: {
    databaseJobs?: PanelJob[];
    deployments?: QueueDeployment[];
    canCancel: boolean;
}) {
    const t = useT();
    const seen = useRef(new Map<string, QueueDeployment>());
    const [ended, setEnded] = useState<Ended[]>([]);
    const dismiss = useCallback((id: string) => setEnded((list) => list.filter((e) => e.d.id !== id)), []);

    useEffect(() => {
        // Partial navigation can leave the queue prop temporarily unavailable.
        if (!deployments) return;
        const now = new Set(deployments.map((d) => d.id));
        for (const d of deployments) seen.current.set(d.id, d);
        for (const [id, d] of seen.current) {
            if (now.has(id)) continue;
            seen.current.delete(id);
            fetch(`/queue/deployments/${id}`, { headers: { Accept: 'application/json' } })
                .then(async (res) => {
                    if (!res.ok) return;
                    const done = (await res.json()) as QueueDeployment;
                    if (done.status === 'queued' || done.status === 'running') return;
                    setEnded((list) => [...list.filter((e) => e.d.id !== id), { d, done }]);
                })
                .catch(() => undefined);
        }
    }, [deployments]);

    const owner = useCan().serverOwner;
    const { data: mailData, refetch } = useQuery({
        queryKey: ['mail', 'operation'],
        enabled: owner,
        retry: false,
        queryFn: () => requestJson<{ operation: MailOperation | null }>('/mail/server/operation'),
    });
    useEffect(
        () =>
            owner
                ? listen('mail', () => {
                      void refetch();
                  })
                : undefined,
        [owner, refetch],
    );
    const mail = useServiceOperation(owner ? (mailData?.operation ?? null) : null, 'mail');
    const [showMail, setShowMail] = useState(false);
    const currentMail = mail.operation;
    const status = usePowerDNS().data;
    const [showDNS, setShowDNS] = useState(false);
    const dns = useServiceOperation(
        owner && status?.operation
            ? { ...status.operation, running: !status.operation.finished_at, step: status.step }
            : null,
        'powerdns',
    );
    const op = dns.operation;
    const logs = owner && (
        <>
            {showDNS && <PowerDNSLogs initial="provisioning" onClose={() => setShowDNS(false)} />}
            {showMail && mailData?.operation && (
                <Sheet open onOpenChange={setShowMail} title={t.mail.setupLog}>
                    <InstallLog key={mailData.operation.id} operation={mailData.operation} open />
                </Sheet>
            )}
        </>
    );
    const databaseCards = useDatabaseCards(databaseJobs);
    const agents = useAgentOperations();
    const active = deployments ?? [];
    const cards = [
        ...active.map((d) => ({ d, done: null })),
        ...ended.filter(({ d }) => !active.some((item) => item.id === d.id)),
    ].sort((a, b) => a.d.created_at.localeCompare(b.d.created_at));
    if (cards.length === 0 && !databaseCards.length && !agents.operations.length && !op && !currentMail)
        return logs || null;

    let place = 0;
    return (
        <>
            {logs}
            <ol
                aria-label={t.overview.toasts}
                aria-live="polite"
                className="pointer-events-none fixed bottom-4 left-1/2 z-40 flex w-[26rem] max-w-[calc(100vw-2rem)] -translate-x-1/2 flex-col gap-2 transition-[bottom] duration-200 [body:has(.tst-slot)_&]:bottom-24 [body:has(.bulk-bar)_&]:bottom-24"
            >
                {cards.map(({ d, done }) => (
                    <DeployToast
                        key={d.id}
                        d={d}
                        done={done}
                        place={!done && d.status === 'queued' ? ++place : 0}
                        canCancel={canCancel}
                        onDismiss={dismiss}
                    />
                ))}
                {databaseCards}
                {agents.operations.map((o) => (
                    <ServiceOperationCard
                        key={o.id}
                        op={o}
                        title={agentOperationTitle(o)}
                        onView={() => router.visit(`/agents/${o.agent_id}`)}
                        onDismiss={agents.dismiss}
                    />
                ))}
                {currentMail && (
                    <ServiceOperationCard
                        op={currentMail}
                        title={
                            (currentMail.running
                                ? t.mail.operationRunning
                                : currentMail.error
                                  ? t.mail.operationFailed
                                  : t.mail.operationDone
                            )[currentMail.action]
                        }
                        onView={() => setShowMail(true)}
                        onDismiss={mail.dismiss}
                    />
                )}
                {op && (
                    <ServiceOperationCard
                        op={op}
                        title={
                            op.running
                                ? op.enable
                                    ? 'Starting PowerDNS'
                                    : 'Stopping PowerDNS'
                                : op.error
                                  ? 'PowerDNS failed'
                                  : op.enable
                                    ? 'PowerDNS is ready'
                                    : 'PowerDNS stopped'
                        }
                        onView={() => setShowDNS(true)}
                        onDismiss={dns.dismiss}
                    />
                )}
            </ol>
        </>
    );
}

function DeployToast({
    d,
    done,
    place,
    canCancel,
    onDismiss,
}: {
    d: QueueDeployment;
    done: QueueDeployment | null;
    place: number;
    canCancel: boolean;
    onDismiss: (id: string) => void;
}) {
    const t = useT();
    const running = d.status === 'running';
    const version = deploymentVersion(d).replace(/^—$/, '');
    const ok = done?.status === 'succeeded';
    const title = !done
        ? running
            ? t.overview.deployingApp(d.app_name)
            : t.overview.queuedApp(d.app_name)
        : ok
          ? t.overview.deployedApp(d.app_name)
          : done.status === 'failed'
            ? t.overview.failedApp(d.app_name)
            : done.status === 'rolled_back'
              ? t.overview.rolledBackApp(d.app_name)
              : t.overview.cancelledApp(d.app_name);
    const sub = !done
        ? version
        : ok
          ? duration(done.started_at ?? null, done.finished_at ?? null)
          : done.error || version;

    return (
        <OperationToast
            id={d.id}
            status={done?.status ?? d.status}
            title={title}
            sub={sub}
            place={place}
            href={`/projects/${d.project_id}/apps/${d.app_id}?tab=deployments`}
            cancel={canCancel ? <CancelConfirm d={d} /> : null}
            onDismiss={onDismiss}
        />
    );
}

function useDatabaseCards(jobs?: PanelJob[]) {
    const [dismissed, setDismissed] = useState<Set<string> | null>(null);
    const dismiss = useCallback((id: string) => setDismissed((prev) => new Set(prev).add(id)), []);
    // On first load, keep earlier results in the menu without replaying their sounds.
    useEffect(() => {
        if (!jobs || dismissed) return;
        setDismissed(new Set(jobs.filter((j) => j.status === 'succeeded' || j.status === 'failed').map((j) => j.id)));
    }, [jobs, dismissed]);
    let place = 0;
    return (jobs ?? [])
        .filter((j) => j.status === 'queued' || j.status === 'running' || (dismissed && !dismissed.has(j.id)))
        .map((j) => (
            <OperationToast
                key={j.id}
                id={j.id}
                status={j.status}
                title={j.label}
                sub={j.step}
                href={j.href}
                place={j.status === 'queued' ? ++place : 0}
                onDismiss={dismiss}
            />
        ));
}

function OperationToast({
    id,
    status,
    title,
    sub,
    href,
    place,
    onDismiss,
    cancel,
}: {
    id: string;
    status: QueueDeployment['status'];
    title: string;
    sub?: string;
    href: string;
    place: number;
    onDismiss: (id: string) => void;
    cancel?: React.ReactNode;
}) {
    const t = useT();
    const running = status === 'running';
    const finished = !running && status !== 'queued';
    useEffect(() => {
        if (!finished) return;
        chime(status === 'succeeded' ? 'success' : status === 'cancelled' ? 'info' : 'error', 0.5);
        const ms = endedMs[status];
        if (!ms) return;
        const timer = window.setTimeout(() => onDismiss(id), ms);
        return () => window.clearTimeout(timer);
    }, [id, status, finished, onDismiss]);

    return (
        <li className="pointer-events-auto flex animate-[stack-in_220ms_cubic-bezier(.2,.8,.3,1)] items-center gap-3 bg-fg py-2.5 ps-4 pe-2.5 text-bg shadow-lg shadow-black/40 motion-reduce:animate-none">
            <span aria-hidden className="flex size-5 shrink-0 items-center justify-center">
                {finished ? (
                    <EndIcon status={status} />
                ) : running ? (
                    <span className="size-4 animate-spin rounded-full border-2 border-bg/25 border-t-bg motion-reduce:animate-none" />
                ) : (
                    <span className="font-pixel text-xs text-bg/60">{place}</span>
                )}
            </span>
            <span className="min-w-0 flex-1">
                <span className="block truncate text-sm font-medium">{title}</span>
                {sub && <span className="line-clamp-2 text-xs break-words text-bg/60">{sub}</span>}
            </span>
            {!finished && cancel}
            <Link href={href} className="shrink-0 bg-bg px-3 py-1 text-xs font-medium text-fg hover:opacity-85">
                {t.overview.viewDeployment}
            </Link>
            {finished && (
                <button
                    type="button"
                    onClick={() => onDismiss(id)}
                    aria-label={t.overview.dismiss}
                    title={t.overview.dismiss}
                    className="flex size-6 shrink-0 items-center justify-center text-bg/60 hover:bg-bg/10 hover:text-bg"
                >
                    <svg
                        viewBox="0 0 16 16"
                        className="size-3"
                        fill="none"
                        stroke="currentColor"
                        strokeWidth="1.75"
                        strokeLinecap="round"
                        aria-hidden
                    >
                        <path d="M4 4l8 8M12 4l-8 8" />
                    </svg>
                </button>
            )}
        </li>
    );
}

function EndIcon({ status }: { status: QueueDeployment['status'] }) {
    const ok = status === 'succeeded';
    const cancelled = status === 'cancelled';
    return (
        <svg
            viewBox="0 0 16 16"
            className={ok ? 'size-4 text-[#12a36b]' : cancelled ? 'size-4 text-bg/60' : 'size-4 text-[#e5484d]'}
            fill="none"
            stroke="currentColor"
            strokeWidth="2"
            strokeLinecap="round"
            strokeLinejoin="round"
        >
            {ok ? (
                <path d="M3 8.5l3.2 3.2L13 4.8" />
            ) : cancelled ? (
                <path d="M4 8h8" />
            ) : (
                <path d="M4 4l8 8M12 4l-8 8" />
            )}
        </svg>
    );
}

function CancelConfirm({ d }: { d: QueueDeployment }) {
    const t = useT();
    const [open, setOpen] = useState(false);
    const [pending, setPending] = useState(false);
    const [error, setError] = useState('');

    async function cancel() {
        setPending(true);
        setError('');
        try {
            await postJSON(`/projects/${d.project_id}/apps/${d.app_id}/deployments/${d.id}/cancel`);
            setOpen(false);
        } catch (err) {
            setError(err instanceof Error ? err.message : String(err));
        } finally {
            setPending(false);
        }
    }

    return (
        <Popover.Root
            open={open}
            onOpenChange={(next) => {
                setOpen(next);
                if (next) setError('');
            }}
        >
            <Popover.Trigger className="shrink-0 px-2.5 py-1 text-xs text-bg/70 hover:bg-bg/10 hover:text-bg">
                {t.app.cancelDeployment}
            </Popover.Trigger>
            <Popover.Portal>
                <Popover.Positioner side="top" sideOffset={6} className="z-[2147483647]">
                    <Popover.Popup className="flex max-w-[calc(100vw-2rem)] flex-wrap items-center gap-1.5 border border-line bg-surface px-2 py-1.5 text-xs text-fg shadow-md">
                        <Popover.Title className="me-1">{t.overview.cancelConfirmTitle}</Popover.Title>
                        <Button
                            variant="danger"
                            type="button"
                            className="h-6! px-2! text-[11px]! leading-none"
                            disabled={pending}
                            onClick={cancel}
                        >
                            {pending ? t.common.working : t.overview.cancelYes}
                        </Button>
                        <Popover.Close
                            render={
                                <Button
                                    variant="ghost"
                                    type="button"
                                    className="h-6! px-2! text-[11px]! leading-none"
                                />
                            }
                        >
                            {t.overview.cancelNo}
                        </Popover.Close>
                        {error && (
                            <p role="alert" className="w-full text-danger">
                                {error}
                            </p>
                        )}
                    </Popover.Popup>
                </Popover.Positioner>
            </Popover.Portal>
        </Popover.Root>
    );
}

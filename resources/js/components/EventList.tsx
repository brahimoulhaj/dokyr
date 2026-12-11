import { cx, Empty } from '@legacy/components/ui';
import { actionLabel, dateTime, timeAgo } from '@legacy/lib/format';
import { useT } from '@legacy/lib/i18n';

export type PanelEvent = {
    id: string;
    actor: string;
    action: string;
    target_type: string;
    target_id: string;
    target_name: string;
    detail: string;
    created_at: string;
};

/** Shared by the activity page and the overview. */
export function EventList({ events }: { events: PanelEvent[] }) {
    const t = useT();
    if (events.length === 0) return <Empty title={t.activity.empty} />;

    return (
        <ul className="divide-y divide-line">
            {events.map((e) => (
                <li key={e.id} className="flex flex-wrap items-baseline justify-between gap-x-6 gap-y-0.5 px-4 py-2.5">
                    <p className="min-w-0 text-sm break-words">
                        <span
                            aria-hidden
                            className={cx(
                                'me-2 inline-block size-1.5 rounded-full align-middle',
                                tone(e.action) === 'bad'
                                    ? 'bg-danger'
                                    : tone(e.action) === 'good'
                                      ? 'bg-accent'
                                      : 'bg-line-strong',
                            )}
                        />
                        <span className="text-muted">{e.actor || t.activity.system}</span> {actionLabel(e.action)}{' '}
                        {e.target_name && (
                            <span className={tone(e.action) === 'bad' ? 'text-danger' : 'text-fg'}>
                                {e.action.startsWith('notification.rule_')
                                    ? (t.settingsNotifications.events[e.target_name] ?? e.target_name)
                                    : e.target_name}
                            </span>
                        )}
                        {detail(e) && (
                            <span className="text-muted">
                                {' '}
                                — <span dir="ltr">{detail(e)}</span>
                            </span>
                        )}
                    </p>
                    <time
                        className="shrink-0 text-xs text-muted"
                        dateTime={e.created_at}
                        title={dateTime(e.created_at)}
                    >
                        {timeAgo(e.created_at)}
                    </time>
                </li>
            ))}
        </ul>
    );
}

function tone(action: string): 'bad' | 'good' | 'neutral' {
    if (
        action.endsWith('failed') ||
        [
            'deployment.rolled_back',
            'app.crashed',
            'app.health_failing',
            'disk.high',
            'usage.cpu_high',
            'usage.memory_high',
        ].includes(action)
    ) {
        return 'bad';
    }
    if (['deployment.succeeded', 'app.health_recovered', 'usage.cpu_normal', 'usage.memory_normal'].includes(action)) {
        return 'good';
    }
    return 'neutral';
}

function detail(e: PanelEvent): string {
    switch (e.action) {
        case 'app.create':
        case 'domain.add':
        case 'domain.remove':
        case 'domain.primary':
        case 'deployment.failed':
        case 'deployment.rolled_back':
        case 'app.health_failing':
        case 'app.crashed':
        case 'backup.failed':
        case 'disk.high':
        case 'usage.cpu_high':
        case 'usage.memory_high':
            return e.detail;
        default:
            return '';
    }
}

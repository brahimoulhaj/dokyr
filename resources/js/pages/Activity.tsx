import { Head, router } from '@inertiajs/react';
import { type ReactNode, useEffect, useRef, useState } from 'react';

import { ListToolbar, Pager, SearchBox, ToolbarSelect, useDebounced } from '@legacy/components/list-controls';
import { Empty, PageHeader, Panel } from '@legacy/components/ui';
import { useT } from '@legacy/lib/i18n';

import { EventList, type PanelEvent } from '@/components/EventList';
import AppLayout from '@/layouts/AppLayout';

type Filters = {
    q: string;
    group: string;
    actor: string;
    period: string;
    outcome: string;
};

type Props = {
    events: PanelEvent[];
    total: number;
    page: number;
    size: number;
    filters: Filters;
};

export default function Activity({ events, total, page, size, filters }: Props) {
    const t = useT();
    const tl = t.lists;
    const [text, setText] = useState(filters.q);
    const debounced = useDebounced(text.trim(), 200);
    const mounted = useRef(false);

    function visit(next: Partial<Filters> & { page?: number }) {
        const merged: Filters = { ...filters, ...next };
        const params: Record<string, string | number> = {};
        if (merged.q) params.q = merged.q;
        if (merged.group !== 'all') params.group = merged.group;
        if (merged.actor !== 'all') params.actor = merged.actor;
        if (merged.period !== 'all') params.period = merged.period;
        if (merged.outcome !== 'all') params.outcome = merged.outcome;
        if (next.page && next.page > 1) params.page = next.page;

        router.get('/activity', params, {
            preserveState: true,
            preserveScroll: true,
            replace: true,
        });
    }

    useEffect(() => {
        if (!mounted.current) {
            mounted.current = true;
            return;
        }
        if (debounced !== filters.q) {
            visit({ q: debounced, page: 1 });
        }
    }, [debounced]);

    const filtered =
        filters.q !== '' ||
        filters.group !== 'all' ||
        filters.actor !== 'all' ||
        filters.period !== 'all' ||
        filters.outcome !== 'all';

    function clear() {
        setText('');
        router.get('/activity', {}, { preserveState: true, preserveScroll: true, replace: true });
    }

    return (
        <div className="space-y-6">
            <Head title={t.activity.title} />
            <PageHeader title={t.activity.title} subtitle={t.activity.subtitle} />
            <Panel>
                <ListToolbar>
                    <SearchBox label={tl.searchActivity} value={text} onChange={setText} />
                    <ToolbarSelect
                        label={tl.filter}
                        value={filters.group}
                        onChange={(group) => visit({ group, page: 1 })}
                        options={['all', 'deploys', 'apps', 'databases', 'projects', 'alerts', 'settings'].map((v) => ({
                            value: v,
                            label: tl.eventGroups[v],
                        }))}
                    />
                    <ToolbarSelect
                        label={tl.filter}
                        value={filters.outcome}
                        onChange={(outcome) => visit({ outcome, page: 1 })}
                        options={['all', 'failures'].map((v) => ({
                            value: v,
                            label: tl.outcome[v],
                        }))}
                    />
                    <ToolbarSelect
                        label={tl.filter}
                        value={filters.actor}
                        onChange={(actor) => visit({ actor, page: 1 })}
                        options={['all', 'people', 'system'].map((v) => ({
                            value: v,
                            label: tl.eventActors[v],
                        }))}
                    />
                    <ToolbarSelect
                        label={tl.filter}
                        value={filters.period}
                        onChange={(period) => visit({ period, page: 1 })}
                        options={['all', '24h', '7d', '30d'].map((v) => ({
                            value: v,
                            label: tl.periods[v],
                        }))}
                    />
                    <span className="ms-auto text-xs text-muted tabular-nums">{tl.matching(total)}</span>
                </ListToolbar>
                {events.length === 0 && filtered ? (
                    <Empty title={tl.noMatch}>
                        <button type="button" className="text-accent hover:underline" onClick={clear}>
                            {tl.clear}
                        </button>
                    </Empty>
                ) : (
                    <EventList events={events} />
                )}
                <Pager
                    page={page}
                    pages={Math.max(1, Math.ceil(total / size))}
                    setPage={(next) => visit({ page: next })}
                    total={total}
                    size={size}
                />
            </Panel>
        </div>
    );
}

Activity.layout = (page: ReactNode) => <AppLayout>{page}</AppLayout>;

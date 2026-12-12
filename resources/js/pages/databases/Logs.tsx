import { ErrorNote, Panel, QueryState } from '@/components/ui';
import { useT } from '@/lib/i18n';
import { usePolledData } from '@/lib/overview-metrics';

type Line = { Text: string; Time: string };
type Logs = { provision: Line[]; runtime: Line[] | null; runtime_unavailable: boolean };

export function DatabaseLogs({ id }: { id: string }) {
    const t = useT().databases;
    const { data, error, isPending } = usePolledData<Logs>(`/databases/${id}/logs`, 3000);
    const lines = data
        ? [...data.provision, ...(data.runtime ?? [])].sort((a, b) => Date.parse(a.Time) - Date.parse(b.Time))
        : [];

    return (
        <Panel title={t.logs}>
            <div className="p-4">
                <QueryState loading={isPending} error={error} what={t.logs} />
                {data?.runtime_unavailable && <ErrorNote>{t.unavailable}</ErrorNote>}
                {data && (
                    <pre
                        dir="ltr"
                        tabIndex={0}
                        aria-label={t.logs}
                        className="max-h-[32rem] overflow-auto whitespace-pre-wrap break-all text-xs leading-relaxed"
                    >
                        {lines.length ? lines.map((line) => `${line.Time} ${line.Text}`).join('\n') : t.noLogs}
                    </pre>
                )}
            </div>
        </Panel>
    );
}

import { router } from '@inertiajs/react';
import { useState, type FormEvent } from 'react';
import type { HealthCheck } from './detail-types';
import { useT } from '@/lib/i18n';
import { Button, ErrorNote, Field, HelpTip, Panel } from '@/components/ui';

type CheckType = HealthCheck['type'];
type Saved = HealthCheck & { saved: boolean };

export function HealthCheckPanel({ base, port, saved }: { base: string; port: number; saved: Saved }) {
    const t = useT().healthCheck;
    return (
        <Panel
            title={
                <span className="inline-flex items-center gap-2">
                    {t.title}
                    <HelpTip label={t.title}>{t.intro}</HelpTip>
                </span>
            }
        >
            <CheckForm base={base} port={port} saved={saved} />
        </Panel>
    );
}
/** Form values are strings while editing, so a field can be emptied. */
const toForm = (h: HealthCheck) => ({
    type: h.type,
    path: h.path || '/',
    expected: h.expected_status ? String(h.expected_status) : '',
    interval: String(h.interval),
    timeout: String(h.timeout),
    retries: String(h.retries),
    start: String(h.start_period),
    drain: String(h.drain),
});

function CheckForm({ base, port, saved }: { base: string; port: number; saved: Saved }) {
    const t = useT();
    const th = t.healthCheck;
    // An app with nothing saved runs the legacy 3-second wait: offer TCP as the starting point.
    const [form, setForm] = useState(() => toForm(saved.saved ? saved : { ...saved, type: 'tcp', start_period: 30 }));
    const set = (key: keyof typeof form) => (e: { target: { value: string } }) =>
        setForm({ ...form, [key]: e.target.value });
    const body: HealthCheck = {
        type: form.type,
        path: form.path.trim(),
        expected_status: Number(form.expected) || 0,
        interval: Number(form.interval),
        timeout: Number(form.timeout),
        retries: Number(form.retries),
        start_period: Number(form.start),
        drain: Number(form.drain),
    };
    const dirty = !saved.saved || JSON.stringify(toForm(body)) !== JSON.stringify(toForm(saved));
    const [pending, setPending] = useState(false);
    const [submitted, setSubmitted] = useState(false);
    const [error, setError] = useState('');
    function submit(e: FormEvent) {
        e.preventDefault();
        setPending(true);
        setError('');
        router.put(`${base}/health?section=health`, body, {
            preserveScroll: true,
            onSuccess: () => setSubmitted(true),
            onError: (errors) => setError(Object.values(errors)[0] ?? ''),
            onFinish: () => setPending(false),
        });
    }
    const target = form.type === 'http' ? `http://<container>:${port}${form.path.trim()}` : `<container>:${port}`;

    return (
        <form onSubmit={submit} className="space-y-4 p-4">
            {!saved.saved && <p className="border border-warn/60 px-3 py-2 text-xs text-warn">{th.legacy}</p>}
            <label className="block max-w-sm space-y-1.5 text-xs text-muted">
                {th.type}
                <select
                    aria-label={th.type}
                    value={form.type}
                    onChange={(e) =>
                        setForm({
                            ...form,
                            type: e.target.value as CheckType,
                            start: e.target.value === 'running' ? '10' : form.start,
                        })
                    }
                    className="block h-9 w-full border border-line bg-bg px-2 text-sm text-fg"
                >
                    <option value="tcp">{th.tcp}</option>
                    <option value="http">{th.http}</option>
                    <option value="running">{th.running}</option>
                </select>
            </label>

            {form.type === 'running' ? (
                <div className="max-w-48">
                    <Field
                        label={th.stayUp}
                        name="stay"
                        dir="ltr"
                        type="number"
                        required
                        min={1}
                        max={900}
                        hint={th.stayUpHint}
                        value={form.start}
                        onChange={set('start')}
                    />
                </div>
            ) : (
                <>
                    {form.type === 'http' && (
                        <div className="grid gap-4 sm:grid-cols-[1fr_12rem]">
                            <Field
                                label={th.path}
                                name="path"
                                dir="ltr"
                                className="font-mono"
                                required
                                pattern="/\S*"
                                maxLength={512}
                                value={form.path}
                                onChange={set('path')}
                            />
                            <Field
                                label={th.expectedStatus}
                                name="expected"
                                dir="ltr"
                                type="number"
                                min={100}
                                max={599}
                                placeholder={th.anyStatus}
                                value={form.expected}
                                onChange={set('expected')}
                            />
                        </div>
                    )}
                    <p className="font-mono text-xs text-muted" dir="ltr">
                        {th.target(target)}
                    </p>
                    <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
                        <Field
                            label={th.startPeriod}
                            name="start"
                            dir="ltr"
                            type="number"
                            required
                            min={0}
                            max={900}
                            hintTooltip
                            hint={th.startPeriodHint}
                            value={form.start}
                            onChange={set('start')}
                        />
                        <Field
                            label={th.interval}
                            name="interval"
                            dir="ltr"
                            type="number"
                            required
                            min={1}
                            max={300}
                            value={form.interval}
                            onChange={set('interval')}
                        />
                        <Field
                            label={th.timeout}
                            name="timeout"
                            dir="ltr"
                            type="number"
                            required
                            min={1}
                            max={60}
                            value={form.timeout}
                            onChange={set('timeout')}
                        />
                        <Field
                            label={th.retries}
                            name="retries"
                            dir="ltr"
                            type="number"
                            required
                            min={1}
                            max={20}
                            hintTooltip
                            hint={th.retriesHint}
                            value={form.retries}
                            onChange={set('retries')}
                        />
                    </div>
                </>
            )}

            <div className="max-w-48">
                <Field
                    label={th.drain}
                    name="drain"
                    dir="ltr"
                    type="number"
                    required
                    min={0}
                    max={300}
                    hintTooltip
                    hint={th.drainHint}
                    value={form.drain}
                    onChange={set('drain')}
                />
            </div>

            {error && <ErrorNote>{error}</ErrorNote>}
            {submitted && !dirty && <p className="text-xs text-accent">{t.common.saved}</p>}
            <div className="flex flex-wrap items-center gap-3">
                <Button type="submit" disabled={!dirty || pending}>
                    {pending ? t.common.saving : t.app.saveSettings}
                </Button>
                <span className="text-xs text-muted">{th.nextDeploy}</span>
            </div>
        </form>
    );
}

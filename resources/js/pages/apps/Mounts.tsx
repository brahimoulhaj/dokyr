import { useState, type FormEvent } from 'react';
import { router } from '@inertiajs/react';
import type { Mount } from './detail-types';
import { useT } from '@/lib/i18n';
import { useCan } from '@/lib/can';
import { Button, ErrorNote, Field, HelpTip, Panel } from '@/components/ui';

export function MountSettings({ base, initial }: { base: string; initial: Mount[] }) {
    const t = useT().app;
    const common = useT().common;
    const can = useCan();
    const [mounts, setMounts] = useState<Mount[]>(initial);
    const [dirty, setDirty] = useState(false);
    const [pending, setPending] = useState(false);
    const [saved, setSaved] = useState(false);
    const [error, setError] = useState('');
    function save() {
        setPending(true);
        setError('');
        router.put(
            `${base}/mounts?section=volumes`,
            { mounts },
            {
                preserveScroll: true,
                onSuccess: () => {
                    setDirty(false);
                    setSaved(true);
                },
                onError: (errors) => setError(Object.values(errors)[0] ?? ''),
                onFinish: () => setPending(false),
            },
        );
    }
    function update(index: number, patch: Partial<Mount>) {
        setMounts(mounts.map((m, i) => (i === index ? { ...m, ...patch } : m)));
        setDirty(true);
    }
    function submit(e: FormEvent) {
        e.preventDefault();
        save();
    }
    return (
        <Panel title={t.mountsTitle} actions={<HelpTip label={t.mountsTitle}>{t.mountsHint}</HelpTip>}>
            <form onSubmit={submit} className="space-y-4 p-4">
                <fieldset disabled={pending} className="min-w-0 space-y-3">
                    {mounts.length === 0 && <p className="text-xs text-muted">{t.mountsEmpty}</p>}
                    {mounts.some((m) => m.type === 'volume' || m.type === 'bind') && (
                        <p className="border-s-2 border-warn ps-3 text-xs text-muted">{t.recreateNote}</p>
                    )}
                    {mounts.map((m, i) => (
                        <div key={i} className="space-y-3 border border-line p-3">
                            <div className="grid items-end gap-3 sm:grid-cols-2">
                                <label className="space-y-1.5 text-xs text-muted">
                                    {t.mountType}
                                    <select
                                        aria-label={t.mountType}
                                        value={m.type}
                                        onChange={(e) =>
                                            update(i, {
                                                type: e.target.value as Mount['type'],
                                                source: '',
                                                content: '',
                                                read_only: e.target.value === 'file',
                                            })
                                        }
                                        className="block h-9 w-full border border-line bg-bg px-2 text-sm text-fg"
                                    >
                                        <option value="volume">{t.mountVolume}</option>
                                        <option value="bind" disabled={!can.admin && m.type !== 'bind'}>
                                            {t.mountBind}
                                        </option>
                                        <option value="file">{t.mountFile}</option>
                                    </select>
                                </label>
                                <Field
                                    label={t.mountTarget}
                                    name={`mount-target-${i}`}
                                    value={m.target}
                                    onChange={(e) => update(i, { target: e.target.value })}
                                    placeholder="/app/data"
                                    dir="ltr"
                                    required
                                />
                                {m.type !== 'file' && (
                                    <Field
                                        label={m.type === 'bind' ? t.mountHostPath : t.mountVolumeName}
                                        name={`mount-source-${i}`}
                                        value={m.source}
                                        onChange={(e) => update(i, { source: e.target.value })}
                                        placeholder={m.type === 'bind' ? '/srv/my-app/data' : 'my-app-data'}
                                        dir="ltr"
                                        required
                                        readOnly={m.type === 'bind' && !can.admin}
                                        hint={m.type === 'bind' && !can.admin ? common.adminOnly : undefined}
                                    />
                                )}
                            </div>
                            {m.type === 'file' && (
                                <label className="block space-y-1.5 text-xs text-muted">
                                    {t.mountContent}
                                    <textarea
                                        aria-label={t.mountContent}
                                        value={m.content}
                                        onChange={(e) => update(i, { content: e.target.value })}
                                        dir="ltr"
                                        spellCheck={false}
                                        className="min-h-40 w-full resize-y border border-line bg-bg p-3 font-mono text-xs text-fg focus:border-accent focus:outline-none"
                                    />
                                </label>
                            )}
                            <div className="flex items-center justify-between gap-3">
                                <label className="flex items-center gap-2 text-xs text-muted">
                                    <input
                                        type="checkbox"
                                        checked={m.read_only}
                                        onChange={(e) => update(i, { read_only: e.target.checked })}
                                    />
                                    {t.mountReadOnly}
                                </label>
                                <Button
                                    type="button"
                                    variant="ghost"
                                    onClick={() => {
                                        setMounts(mounts.filter((_, index) => index !== i));
                                        setDirty(true);
                                    }}
                                >
                                    {t.environmentRemove}
                                </Button>
                            </div>
                        </div>
                    ))}
                    <Button
                        type="button"
                        variant="ghost"
                        disabled={mounts.length >= 50}
                        onClick={() => {
                            setMounts([
                                ...mounts,
                                { type: 'volume', source: '', target: '', read_only: false, content: '' },
                            ]);
                            setDirty(true);
                        }}
                    >
                        {t.mountAdd}
                    </Button>
                </fieldset>
                {error && <ErrorNote>{error}</ErrorNote>}
                {saved && !dirty && <p className="text-xs text-accent">{common.saved}</p>}
                <Button type="submit" disabled={!dirty || pending}>
                    {pending ? common.saving : t.saveSettings}
                </Button>
            </form>
        </Panel>
    );
}

import { useForm } from '@inertiajs/react';
import type { FormEvent } from 'react';

import { Button, ErrorNote, Field, Panel } from '@/components/ui';
import { useT } from '@/lib/i18n';

/** How many messages each domain may send an hour (0: no cap). */
export default function ServerLimit({ hourlyLimit, canEdit }: { hourlyLimit: number; canEdit: boolean }) {
    const t = useT();
    const tm = t.mail;
    const form = useForm({ value: hourlyLimit ? String(hourlyLimit) : '' });
    const n = form.data.value.trim() === '' ? 0 : Number(form.data.value);
    const error = Object.values(form.errors)[0];
    const valid = Number.isInteger(n) && n >= 0;

    function submit(e: FormEvent) {
        e.preventDefault();
        if (!valid) return;
        form.transform(() => ({ enabled: true, hourly_limit: n }));
        form.put('/mail/server', { preserveScroll: true });
    }

    return (
        <Panel title={tm.limit}>
            <form onSubmit={submit} className="space-y-3 p-4 text-sm">
                <p className="text-xs text-muted">{tm.limitHint}</p>
                {canEdit ? (
                    <div className="flex flex-wrap items-end gap-3">
                        <div className="w-56">
                            <Field
                                name="hourly-limit"
                                label={tm.limitLabel}
                                dir="ltr"
                                inputMode="numeric"
                                placeholder={tm.limitNone}
                                value={form.data.value}
                                onChange={(e) => form.setData('value', e.target.value)}
                            />
                        </div>
                        <Button type="submit" disabled={!valid || n === hourlyLimit || form.processing}>
                            {form.processing ? t.common.saving : t.common.save}
                        </Button>
                    </div>
                ) : (
                    <p>{hourlyLimit ? tm.limitNow(hourlyLimit) : tm.limitNone}</p>
                )}
                {error && <ErrorNote>{error}</ErrorNote>}
            </form>
        </Panel>
    );
}

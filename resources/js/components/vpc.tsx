import { useQuery } from '@tanstack/react-query';
import { useId } from 'react';
import { api } from '@/pages/settings/api';
import { useT } from '@/lib/i18n';
import { CheckOption, Field, ErrorNote } from './ui';

// null means unchecked. An empty input while checked must pass native validation.
export function VpcChoice({
    value,
    onChange,
    required = false,
    editing = false,
}: {
    value: string | null;
    onChange: (value: string | null) => void;
    required?: boolean;
    editing?: boolean;
}) {
    const t = useT().project;
    const list = useId();
    const enabled = required || value !== null;
    const names = useQuery({ queryKey: ['vpcs'], queryFn: () => api<string[]>('/vpcs'), enabled, staleTime: 0 });
    return (
        <div className="space-y-2 border border-line p-4">
            {!editing && (
                <CheckOption
                    label={t.connectVpc}
                    checked={enabled}
                    disabled={required}
                    onChange={(checked) => onChange(checked ? '' : null)}
                />
            )}
            <p className="text-xs text-muted">
                {required && !editing ? t.stackVpc : enabled ? t.vpcHint : t.isolatedHint}
            </p>
            {enabled && (
                <>
                    <Field
                        label={t.vpcName}
                        name="vpc"
                        dir="ltr"
                        list={list}
                        required
                        maxLength={48}
                        pattern="[a-z][a-z0-9\-]*"
                        placeholder="production"
                        value={value ?? ''}
                        onChange={(e) => onChange(e.target.value)}
                    />
                    <datalist id={list}>
                        {names.data?.map((name) => (
                            <option key={name} value={name} />
                        ))}
                    </datalist>
                    {names.error && <ErrorNote>{names.error.message}</ErrorNote>}
                    {!!names.data?.length && (
                        <div className="flex flex-wrap gap-2">
                            {names.data.map((name) => (
                                <button
                                    key={name}
                                    type="button"
                                    aria-pressed={value === name}
                                    className="border border-line px-2 py-1 text-xs hover:border-accent aria-pressed:text-accent"
                                    onClick={() => onChange(name)}
                                >
                                    {name}
                                </button>
                            ))}
                        </div>
                    )}
                </>
            )}
        </div>
    );
}

export function VpcLabel({ value }: { value: string | null }) {
    const t = useT().project;
    return (
        <span className="text-xs text-muted">{value == null ? t.legacy : value ? `VPC · ${value}` : t.isolated}</span>
    );
}

/** Legacy membership is kept until the operator explicitly replaces it. */
export function EditVpc({
    value,
    onChange,
    legacy,
}: {
    value: string | null | undefined;
    onChange: (v: string | null | undefined) => void;
    legacy: boolean;
}) {
    const t = useT().project;
    return (
        <div className="space-y-3">
            <select
                aria-label="VPC"
                className="w-full border border-line bg-surface p-2 text-sm"
                value={value === null ? 'legacy' : value === '' ? 'isolated' : 'vpc'}
                onChange={(e) =>
                    onChange(e.target.value === 'legacy' ? null : e.target.value === 'isolated' ? '' : undefined)
                }
            >
                {legacy && <option value="legacy">{t.legacy}</option>}
                <option value="isolated">{t.isolated}</option>
                <option value="vpc">{t.connectVpc}</option>
            </select>
            {value !== null && value !== '' && (
                <VpcChoice value={value ?? ''} onChange={(v) => onChange(v || undefined)} required editing />
            )}
        </div>
    );
}

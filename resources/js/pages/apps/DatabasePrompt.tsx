import { Link, useForm } from '@inertiajs/react';
import { useState } from 'react';

import { Sheet, SheetActions } from '@/components/sheet';
import { Button, ErrorNote } from '@/components/ui';
import { useT } from '@/lib/i18n';

type Option = { id: string; name: string };
export type DatabasePromptData = {
    template: string;
    engine: string;
    instances: (Option & {
        status: string;
        version: string;
        default_database: string;
        databases: Option[];
        users: (Option & { initial: boolean })[];
    })[];
};

export function DatabasePrompt({ base, data }: { base: string; data: DatabasePromptData }) {
    const t = useT().connectDb;
    const [open, setOpen] = useState(false);
    const engine = { postgres: 'PostgreSQL', mariadb: 'MariaDB' }[data.engine] ?? data.engine;
    const form = useForm({ instance_id: '', database_id: '', user_id: '' });
    const instance = data.instances.find((item) => item.id === form.data.instance_id) ?? data.instances[0];
    const database =
        instance?.databases.find((item) => item.id === form.data.database_id) ??
        instance?.databases.find((item) => item.name === instance.default_database) ??
        instance?.databases[0];
    const user =
        instance?.users.find((item) => item.id === form.data.user_id) ??
        instance?.users.find((item) => item.initial) ??
        instance?.users[0];
    const select = 'block h-9 w-full border border-line bg-bg px-2 text-sm text-fg';
    return (
        <>
            <div
                role="status"
                className="flex flex-wrap items-center justify-between gap-3 border border-warn/60 bg-surface px-4 py-3"
            >
                <p className="text-sm">{t.needs(data.template, engine)}</p>
                <Button onClick={() => setOpen(true)}>{t.connect}</Button>
            </div>
            <Sheet open={open} onOpenChange={setOpen} title={t.title(engine)}>
                <form
                    className="gap-5 p-5"
                    onSubmit={(event) => {
                        event.preventDefault();
                        if (!instance) return;
                        form.transform(() => ({
                            instance_id: instance.id,
                            database_id: database?.id ?? '',
                            user_id: user?.id ?? '',
                        }));
                        form.post(`${base}/database`, { onSuccess: () => setOpen(false) });
                    }}
                >
                    {instance ? (
                        <>
                            <label className="space-y-1 text-xs text-muted">
                                {t.instance}
                                <select
                                    className={select}
                                    value={instance.id}
                                    onChange={(event) =>
                                        form.setData({ instance_id: event.target.value, database_id: '', user_id: '' })
                                    }
                                >
                                    {data.instances.map((item) => (
                                        <option key={item.id} value={item.id}>
                                            {item.name} · {engine} {item.version}
                                        </option>
                                    ))}
                                </select>
                            </label>
                            <div className="grid grid-cols-2 gap-4">
                                <label className="space-y-1 text-xs text-muted">
                                    {t.database}
                                    <select
                                        className={select}
                                        value={database?.id ?? ''}
                                        onChange={(event) => form.setData('database_id', event.target.value)}
                                    >
                                        {instance.databases.map((item) => (
                                            <option key={item.id} value={item.id}>
                                                {item.name}
                                            </option>
                                        ))}
                                    </select>
                                </label>
                                <label className="space-y-1 text-xs text-muted">
                                    {t.user}
                                    <select
                                        className={select}
                                        value={user?.id ?? ''}
                                        onChange={(event) => form.setData('user_id', event.target.value)}
                                    >
                                        {instance.users.map((item) => (
                                            <option key={item.id} value={item.id}>
                                                {item.name}
                                            </option>
                                        ))}
                                    </select>
                                </label>
                            </div>
                            <Link
                                href={`/databases/${instance.id}?tab=access`}
                                className="text-xs text-accent hover:underline"
                            >
                                {t.manage} →
                            </Link>
                        </>
                    ) : (
                        <p className="py-4 text-sm text-muted">{t.none(engine)}</p>
                    )}
                    {Object.values(form.errors)[0] && <ErrorNote>{Object.values(form.errors)[0]}</ErrorNote>}
                    <SheetActions>
                        {instance && (
                            <Button type="submit" disabled={form.processing}>
                                {t.connect}
                            </Button>
                        )}
                        <Link
                            href="/databases"
                            className="inline-flex items-center border border-line px-3 text-sm hover:bg-raised"
                        >
                            {t.newInstance}
                        </Link>
                    </SheetActions>
                </form>
            </Sheet>
        </>
    );
}

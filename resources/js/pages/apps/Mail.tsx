import { Link, router } from '@inertiajs/react';
import { type FormEvent, useState } from 'react';

import { Button, ConfirmButton, ErrorNote, Field, Panel } from '@/components/ui';
import { useCan } from '@/lib/can';
import { useT } from '@/lib/i18n';

export type AppMail = {
    ready: boolean;
    account?: { address: string; domain_id: string; local_part: string };
    domains?: { id: string; name: string }[];
    from_name?: string;
};

/** Settings → Environment: the address the app sends mail from, on the panel's mail server. */
export function AppMailPanel({ base, appName, mail }: { base: string; appName: string; mail: AppMail }) {
    const t = useT();
    const tm = t.mail;
    const can = useCan();
    const domains = mail.domains ?? [];
    const [domainID, setDomainID] = useState('');
    const [localPart, setLocalPart] = useState('noreply');
    const [fromName, setFromName] = useState(appName);
    const [pending, setPending] = useState(false);
    const [saved, setSaved] = useState(false);
    const [error, setError] = useState('');
    const selected = domainID || domains[0]?.id || '';
    function change(method: 'put' | 'delete', data: Record<string, string> = {}) {
        setPending(true);
        setError('');
        router.visit(`${base}/mail?section=environment`, {
            method,
            data,
            preserveScroll: true,
            onSuccess: () => setSaved(method === 'put'),
            onError: (errors) => setError(Object.values(errors)[0] ?? ''),
            onFinish: () => setPending(false),
        });
    }

    function submit(e: FormEvent) {
        e.preventDefault();
        change('put', { domain_id: selected, local_part: localPart.trim(), from_name: fromName.trim() });
    }
    return (
        <Panel title={tm.appTitle}>
            <div className="space-y-4 p-4">
                <p className="text-xs text-muted">{tm.appIntro}</p>
                {!mail.ready || !domains.length ? (
                    <p className="text-sm">
                        {!mail.ready ? tm.appNoServer : tm.appNoDomain}{' '}
                        <Link href="/mail" className="text-accent hover:underline">
                            {tm.openMail}
                        </Link>
                    </p>
                ) : mail.account ? (
                    <div className="space-y-3">
                        <p className="text-sm">{tm.connected(mail.account.address)}</p>
                        {saved && <p className="text-xs text-warn">{tm.redeploy}</p>}
                        {can.remove && (
                            <div className="flex flex-wrap gap-2">
                                <ConfirmButton
                                    variant="ghost"
                                    label={tm.reconnect}
                                    confirm={tm.yesReconnect}
                                    pending={pending}
                                    onConfirm={() =>
                                        change('put', {
                                            domain_id: mail.account!.domain_id,
                                            local_part: mail.account!.local_part,
                                            from_name: mail.from_name ?? '',
                                        })
                                    }
                                />
                                <ConfirmButton
                                    label={tm.disconnect}
                                    confirm={tm.yesDisconnect}
                                    pending={pending}
                                    onConfirm={() => change('delete')}
                                />
                            </div>
                        )}
                    </div>
                ) : (
                    <form onSubmit={submit} className="space-y-4">
                        <div>
                            <label htmlFor="app-mail-local" className="mb-1 block text-xs text-muted">
                                {tm.sendAs}
                            </label>
                            <div dir="ltr" className="flex flex-wrap items-center gap-2">
                                <input
                                    id="app-mail-local"
                                    value={localPart}
                                    onChange={(e) => setLocalPart(e.target.value.toLowerCase())}
                                    spellCheck={false}
                                    className="h-9 w-40 border border-line bg-bg px-3 text-sm outline-none focus:border-accent"
                                />
                                <span className="text-sm text-muted">@</span>
                                <select
                                    value={selected}
                                    onChange={(e) => setDomainID(e.target.value)}
                                    aria-label={tm.domainName}
                                    className="h-9 border border-line bg-bg px-2 text-sm outline-none focus:border-accent"
                                >
                                    {domains.map((d) => (
                                        <option key={d.id} value={d.id}>
                                            {d.name}
                                        </option>
                                    ))}
                                </select>
                            </div>
                        </div>
                        <Field
                            name="app-mail-from"
                            label={tm.fromName}
                            hint={tm.fromNameHint}
                            maxLength={100}
                            value={fromName}
                            onChange={(e) => setFromName(e.target.value)}
                        />
                        <Button type="submit" disabled={!selected || !localPart.trim() || pending}>
                            {pending ? t.common.working : tm.connectApp}
                        </Button>
                    </form>
                )}
                {error && <ErrorNote>{error}</ErrorNote>}
            </div>
        </Panel>
    );
}

import { router } from '@inertiajs/react';
import { useState, type ReactNode } from 'react';

import { ConfirmModal } from '@/components/confirm-dialog';
import { Badge, Button, CheckOption, Panel } from '@/components/ui';
import { useT } from '@/lib/i18n';

import InstallLog from './InstallLog';
import RelayPanel from './RelayPanel';
import ServerLimit from './ServerLimit';
import type { MailOperation, MailServer } from './ServerTypes';

export default function ServerTab({
    server,
    operation,
    admin,
    serverOwner,
}: {
    server: MailServer;
    operation: MailOperation | null;
    admin: boolean;
    serverOwner: boolean;
}) {
    const t = useT();
    const tm = t.mail;
    const [confirmOff, setConfirmOff] = useState(false);
    const [busy, setBusy] = useState(false);

    function put(body: { enabled: boolean; webmail?: boolean }) {
        router.put('/mail/server', body, {
            preserveScroll: true,
            onStart: () => setBusy(true),
            onFinish: () => setBusy(false),
        });
    }

    return (
        <>
            <Panel title={tm.server}>
                <dl className="grid gap-x-6 gap-y-3 p-4 text-sm sm:grid-cols-3">
                    <Info label={tm.hostname}>
                        <code dir="ltr">{server.hostname}</code> <Badge>{tm.ready}</Badge>
                    </Info>
                    <Info label={tm.internalHost}>
                        <code dir="ltr">{server.internal_host}:587</code>
                    </Info>
                    <Info label="Ports">
                        <code dir="ltr">{server.ports.join(', ')}</code>
                    </Info>
                </dl>
                <p className="border-t border-line px-4 py-3 text-xs text-muted">{tm.ptrHint(server.hostname)}</p>
            </Panel>

            <Panel title={tm.webmail}>
                <div className="space-y-3 p-4 text-sm">
                    <p className="text-xs text-muted">{tm.webmailHint}</p>
                    <CheckOption
                        checked={server.webmail}
                        disabled={!serverOwner || busy}
                        label={tm.webmailOn}
                        onChange={(on) => put({ enabled: true, webmail: on })}
                    />
                    {server.webmail && server.webmail_url && (
                        <p>
                            <span className="text-muted">{tm.webmailAt} </span>
                            <a
                                href={server.webmail_url}
                                target="_blank"
                                rel="noreferrer"
                                dir="ltr"
                                className="text-accent hover:underline"
                            >
                                {server.webmail_url}
                            </a>
                            {server.webmail_state && (
                                <span className="ms-2">
                                    <Badge tone={server.webmail_state === 'running' ? 'accent' : 'muted'}>
                                        {tm.webmailState(server.webmail_state)}
                                    </Badge>
                                </span>
                            )}
                        </p>
                    )}
                </div>
            </Panel>

            <RelayPanel relay={server.relay} canEdit={serverOwner} />

            <ServerLimit key={server.hourly_limit} hourlyLimit={server.hourly_limit} canEdit={serverOwner} />

            <Panel title={tm.connect}>
                <div className="space-y-2 p-4 text-sm">
                    <p className="text-xs text-muted">{tm.connectHint}</p>
                    <p>
                        <span className="text-muted">{tm.incoming}:</span>{' '}
                        <code dir="ltr">{server.hostname}:993 SSL/TLS</code>
                    </p>
                    <p>
                        <span className="text-muted">{tm.outgoing}:</span>{' '}
                        <code dir="ltr">{server.hostname}:465 SSL/TLS · 587 STARTTLS</code>
                    </p>
                    <p className="text-xs text-muted">{tm.username}</p>
                </div>
            </Panel>

            {admin && <InstallLog operation={operation} />}

            {serverOwner && (
                <Panel title={tm.dangerZone}>
                    <div className="flex flex-wrap items-center justify-between gap-3 p-4">
                        <p className="max-w-prose text-xs text-muted">{tm.turnOffHint}</p>
                        <Button type="button" variant="danger" disabled={busy} onClick={() => setConfirmOff(true)}>
                            {tm.turnOff}
                        </Button>
                    </div>
                </Panel>
            )}
            <ConfirmModal
                open={confirmOff}
                onOpenChange={setConfirmOff}
                title={tm.turnOffTitle}
                message={tm.turnOffMessage}
                confirm={tm.turnOff}
                onConfirm={() => {
                    setConfirmOff(false);
                    put({ enabled: false });
                }}
            />
        </>
    );
}

function Info({ label, children }: { label: string; children: ReactNode }) {
    return (
        <div className="min-w-0">
            <dt className="text-xs text-muted">{label}</dt>
            <dd className="mt-0.5 truncate">{children}</dd>
        </div>
    );
}

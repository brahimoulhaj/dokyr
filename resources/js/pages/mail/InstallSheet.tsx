import { useForm } from '@inertiajs/react';
import type { FormEvent } from 'react';

import { Button, CheckOption, ErrorNote, Field } from '@/components/ui';
import { Sheet, SheetActions } from '@/components/sheet';
import { useT } from '@/lib/i18n';

import type { MailServer } from './ServerTypes';

/** The install flow: the hostname and the webmail, then the setup runs as an operation. */
export default function InstallSheet({
    open,
    onOpenChange,
    server,
}: {
    open: boolean;
    onOpenChange: (open: boolean) => void;
    server: MailServer;
}) {
    const t = useT();
    const tm = t.mail;
    return (
        <Sheet open={open} onOpenChange={onOpenChange} title={tm.installTitle} description={tm.installDescription}>
            {open && <InstallForm server={server} onDone={() => onOpenChange(false)} />}
        </Sheet>
    );
}

function InstallForm({ server, onDone }: { server: MailServer; onDone: () => void }) {
    const t = useT();
    const tm = t.mail;
    const form = useForm({
        enabled: true,
        hostname: server.hostname || server.suggested_hostname || '',
        webmail: true,
    });

    function submit(e: FormEvent) {
        e.preventDefault();
        form.transform((data) => ({ ...data, hostname: data.hostname.trim() }));
        form.put('/mail/server', { preserveScroll: true, onSuccess: onDone });
    }

    return (
        <form onSubmit={submit} className="space-y-5 p-5">
            <Field
                name="mail-hostname"
                dir="ltr"
                label={tm.hostname}
                hint={tm.hostnameHint}
                placeholder="mail.example.com"
                required
                value={form.data.hostname}
                onChange={(e) => form.setData('hostname', e.target.value)}
                autoComplete="off"
                spellCheck={false}
                disabled={!!server.hostname && server.status !== ''}
            />
            <CheckOption
                checked={form.data.webmail}
                onChange={(on) => form.setData('webmail', on)}
                label={tm.installWebmail}
                hint={tm.webmailHint}
            />
            {form.errors.hostname && <ErrorNote>{form.errors.hostname}</ErrorNote>}
            <SheetActions>
                <Button type="submit" disabled={!form.data.hostname.trim() || form.processing}>
                    {form.processing ? t.common.working : tm.install}
                </Button>
                <Button type="button" variant="ghost" onClick={onDone}>
                    {t.common.cancel}
                </Button>
            </SheetActions>
        </form>
    );
}

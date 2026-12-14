import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useState, type FormEvent } from 'react';
import { Sheet, SheetActions } from '@/components/sheet';
import { Badge, Button, ConfirmButton, ErrorNote, Field, Panel, QueryState } from '@/components/ui';
import { api, meQuery, type Me, type Org } from './api';
import { router } from '@inertiajs/react';
import { useT } from '@/lib/i18n';
import { useCan } from '@/lib/can';

function switchOrg(id: string) {
    router.put('/org', { org_id: id });
}

/** The organisation every panel starts with; it cannot be suspended. */
const defaultOrgID = '00000000000000000000000000';

const myOrgsQuery = { queryKey: ['orgs'] as const, queryFn: () => api<Org[]>('/orgs') };
const allOrgsQuery = { queryKey: ['orgs', 'all'] as const, queryFn: () => api<Org[]>('/platform/orgs') };

/** The organisations the user belongs to, where to switch; for a platform admin, all of them. */
export function OrgsSettings() {
    const t = useT();
    const can = useCan();
    const me = useQuery(meQuery).data;
    const mine = useQuery(myOrgsQuery);
    const [creating, setCreating] = useState(false);
    if (!me) return null;

    return (
        <>
            <p className="text-sm text-muted">{t.orgs.intro}</p>
            <Panel
                title={t.orgs.mine}
                actions={
                    can.admin && (
                        <Button type="button" className="h-8 px-3 text-xs" onClick={() => setCreating(true)}>
                            {t.orgs.create}
                        </Button>
                    )
                }
            >
                {!mine.data && (
                    <div className="p-4">
                        <QueryState loading={mine.isPending} error={mine.error} what={t.orgs.what} />
                    </div>
                )}
                {mine.data && (
                    <ul className="divide-y divide-line">
                        {mine.data.map((org) => (
                            <OrgRow key={org.id} org={org} me={me} />
                        ))}
                    </ul>
                )}
                {mine.data && mine.data.length < 2 && (
                    <p className="border-t border-line px-4 py-3 text-xs text-muted">{t.orgs.noOthers}</p>
                )}
            </Panel>
            <p className="text-xs text-muted">{t.orgs.membersHint}</p>
            {me.platform_admin && <AllOrgs me={me} />}
            <Sheet open={creating} onOpenChange={setCreating} title={t.orgs.createTitle}>
                {creating && <CreateOrgForm onDone={() => setCreating(false)} />}
            </Sheet>
        </>
    );
}

function OrgRow({ org, me, admin = false }: { org: Org; me: Me; admin?: boolean }) {
    const t = useT();
    const queryClient = useQueryClient();
    const current = org.id === me.org.id;
    const suspended = org.status === 'suspended';
    const setStatus = useMutation({
        mutationFn: (status: Org['status']) =>
            api<Org>(`/platform/orgs/${org.id}/status`, { method: 'PUT', body: { status } }),
        onSuccess: () => {
            void queryClient.invalidateQueries({ queryKey: ['orgs'] });
            void queryClient.invalidateQueries({ queryKey: meQuery.queryKey });
        },
    });

    return (
        <li className="flex flex-wrap items-center justify-between gap-x-6 gap-y-2 px-4 py-3">
            <div className="min-w-0">
                <p className="flex flex-wrap items-center gap-2 text-sm">
                    <span className="truncate">{org.name}</span>
                    <span dir="ltr" className="text-xs text-muted">
                        {org.slug}
                    </span>
                    {org.role && <Badge tone="muted">{t.users.roles[org.role] ?? org.role}</Badge>}
                    {org.id === defaultOrgID && <Badge tone="muted">{t.orgs.defaultOrg}</Badge>}
                    {suspended && <Badge tone="warn">{t.orgs.suspended}</Badge>}
                    {current && <span className="text-xs text-accent">● {t.orgs.current}</span>}
                </p>
                {suspended && <p className="text-xs text-muted">{t.orgs.suspendedHint}</p>}
                {setStatus.error && <p className="text-xs text-danger">{setStatus.error.message}</p>}
            </div>
            <div className="flex flex-wrap items-center gap-2">
                {admin &&
                    org.id !== defaultOrgID &&
                    (suspended ? (
                        <Button
                            type="button"
                            variant="ghost"
                            disabled={setStatus.isPending}
                            onClick={() => setStatus.mutate('active')}
                        >
                            {t.orgs.reactivate}
                        </Button>
                    ) : (
                        <ConfirmButton
                            label={t.orgs.suspend}
                            confirm={t.orgs.yesSuspend}
                            pending={setStatus.isPending}
                            onConfirm={() => setStatus.mutate('suspended')}
                        />
                    ))}
                {!current && (
                    <Button type="button" variant="ghost" onClick={() => switchOrg(org.id)}>
                        {org.role ? t.orgs.switch : t.orgs.actHere}
                    </Button>
                )}
            </div>
        </li>
    );
}

function AllOrgs({ me }: { me: Me }) {
    const t = useT();
    const all = useQuery(allOrgsQuery);
    return (
        <Panel title={t.orgs.all}>
            <p className="border-b border-line px-4 py-3 text-xs text-muted">{t.orgs.allHint}</p>
            {!all.data && (
                <div className="p-4">
                    <QueryState loading={all.isPending} error={all.error} what={t.orgs.what} />
                </div>
            )}
            {all.data && (
                <ul className="divide-y divide-line">
                    {all.data.map((org) => {
                        const role = me.orgs.find((o) => o.id === org.id)?.role;
                        return <OrgRow key={org.id} org={{ ...org, role }} me={me} admin />;
                    })}
                </ul>
            )}
        </Panel>
    );
}

function CreateOrgForm({ onDone }: { onDone: () => void }) {
    const t = useT();
    const queryClient = useQueryClient();
    const [name, setName] = useState('');
    const create = useMutation({
        mutationFn: () => api<Org>('/orgs', { method: 'POST', body: { name: name.trim() } }),
        onSuccess: () => {
            void queryClient.invalidateQueries({ queryKey: ['orgs'] });
            void queryClient.invalidateQueries({ queryKey: meQuery.queryKey });
        },
    });

    if (create.data) {
        const org = create.data;
        return (
            <div className="space-y-4 p-5">
                <p className="text-sm">{t.orgs.created(org.name)}</p>
                <SheetActions>
                    <Button type="button" onClick={() => switchOrg(org.id)}>
                        {t.orgs.switch}
                    </Button>
                    <Button type="button" variant="ghost" onClick={onDone}>
                        {t.common.close}
                    </Button>
                </SheetActions>
            </div>
        );
    }

    function submit(e: FormEvent) {
        e.preventDefault();
        create.mutate();
    }

    return (
        <form onSubmit={submit} className="space-y-4 p-5">
            <Field
                label={t.orgs.name}
                name="org-name"
                required
                autoFocus
                maxLength={80}
                value={name}
                onChange={(e) => setName(e.target.value)}
            />
            {create.error && <ErrorNote>{create.error.message}</ErrorNote>}
            <SheetActions>
                <Button type="submit" disabled={!name.trim() || create.isPending}>
                    {create.isPending ? t.orgs.creating : t.orgs.createButton}
                </Button>
                <Button type="button" variant="ghost" onClick={onDone}>
                    {t.common.cancel}
                </Button>
            </SheetActions>
        </form>
    );
}

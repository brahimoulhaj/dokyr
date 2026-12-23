import { Link, router, useForm } from '@inertiajs/react';

import { useMutation, useQueryClient } from '@tanstack/react-query';
import { useState } from 'react';

import { AppPlacement } from '@/components/app-placement';
import { EditVpc, VpcLabel } from '@/components/vpc';
import { Button, ConfirmButton, cx, ErrorNote, Field, Panel } from '@/components/ui';
import { useCan } from '@/lib/can';
import { useT } from '@/lib/i18n';

import { api } from '../settings/api';
import { EnvironmentSettings } from './Environment';
import { HealthCheckPanel } from './Health';
import { AppMailPanel } from './Mail';
import { VolumeBackupsPanel } from './VolumeBackups';
import { MountSettings } from './Mounts';
import { ProcessSettings } from './Processes';
import { SectionForm } from './SectionForm';
import { SourceSettings } from './SourceSettings';
import { WebhookSettings } from './Webhook';
import type { App, AppDetails } from './detail-types';

const sections = [
    'general',
    'vpc',
    'source',
    'resources',
    'environment',
    'volumes',
    'processes',
    'health',
    'webhook',
    'danger',
] as const;

export function AppSettings({ base, details }: { base: string; details: AppDetails }) {
    const t = useT();
    const can = useCan();
    const { app } = details;
    const visible = sections.filter((name) => name !== 'danger' || can.remove);
    const section = visible.find((name) => name === details.section) ?? 'general';

    return (
        <div className="flex flex-col gap-6 md:flex-row md:items-start">
            <nav
                aria-label={t.app.settingsSections.label}
                className="flex shrink-0 gap-1 overflow-x-auto border-b border-line md:sticky md:top-0 md:w-48 md:flex-col md:overflow-visible md:border-b-0"
            >
                {visible.map((name) => (
                    <Link
                        key={name}
                        href={`${base}?tab=settings&section=${name}`}
                        aria-current={name === section ? 'page' : undefined}
                        className={cx(
                            'border-b-2 px-3 py-1.5 text-start text-sm whitespace-nowrap md:border-b-0 md:border-s-2',
                            name === section
                                ? 'border-accent text-fg md:bg-raised'
                                : 'border-transparent text-muted hover:text-fg',
                            name === 'danger' && name !== section && 'hover:text-danger',
                        )}
                    >
                        {t.app.settingsSections[name]}
                    </Link>
                ))}
            </nav>
            <div key={section} className="min-w-0 flex-1 space-y-6">
                {section === 'vpc' && <AppVpc key={JSON.stringify([app.id, app.vpc, app.pending_vpc])} app={app} />}
                {section === 'general' && <AppPlacement app={app} settings />}
                {section === 'general' && <GeneralSettings app={app} base={base} />}
                {section === 'source' && <SourceSettings base={base} details={details} />}
                {section === 'resources' && <ResourceSettings app={app} base={base} />}
                {section === 'environment' && (
                    <EnvironmentSettings key={JSON.stringify(details.environment)} base={base} details={details} />
                )}
                {section === 'environment' && details.app_mail && (
                    <AppMailPanel base={base} appName={app.name} mail={details.app_mail} />
                )}
                {section === 'volumes' && <MountSettings base={base} initial={details.mounts ?? []} />}
                {section === 'volumes' && details.volume_backups && (
                    <VolumeBackupsPanel base={base} data={details.volume_backups} />
                )}
                {section === 'processes' && <ProcessSettings base={base} initial={app.processes} />}
                {section === 'health' && details.health_check && (
                    <HealthCheckPanel base={base} port={app.port} saved={details.health_check} />
                )}
                {section === 'webhook' && <WebhookSettings base={base} details={details} />}
                {section === 'danger' && (
                    <Panel title={t.app.deleteApp}>
                        <div className="flex flex-wrap items-center justify-between gap-3 p-4">
                            <p className="max-w-md text-xs text-muted">{t.app.deleteAppHint}</p>
                            <ConfirmButton
                                label={t.app.deleteApp}
                                confirm={t.common.yesDelete}
                                onConfirm={() => router.delete(base)}
                            />
                        </div>
                    </Panel>
                )}
            </div>
        </div>
    );
}

function AppVpc({ app }: { app: App }) {
    const t = useT();
    const client = useQueryClient();
    const selected = app.pending_vpc ?? app.vpc;
    const [value, setValue] = useState<string | null | undefined>(selected);
    const save = useMutation({
        mutationFn: (cancel: boolean) =>
            api(`/apps/${app.id}/vpc`, { method: 'PUT', body: cancel ? { cancel: true } : { vpc: value } }),
        onSuccess: () => {
            void client.invalidateQueries({ queryKey: ['vpcs'] });
            router.reload({ only: ['app'] });
        },
    });
    return (
        <Panel title="VPC">
            <form
                className="space-y-4 p-4 text-sm"
                onSubmit={(e) => {
                    e.preventDefault();
                    save.mutate(value === app.vpc);
                }}
            >
                <p>
                    {t.servers.current} · <VpcLabel value={app.vpc} />
                </p>
                {app.pending_vpc != null && (
                    <p className="text-warn">
                        {t.project.nextVpc} · <VpcLabel value={app.pending_vpc} />
                    </p>
                )}
                <EditVpc value={value} onChange={setValue} legacy={app.vpc == null} />
                <p className="text-xs text-muted">{t.project.appVpcHint}</p>
                {save.error && <ErrorNote>{save.error.message}</ErrorNote>}
                <div className="flex flex-wrap gap-2">
                    <Button disabled={save.isPending || value === undefined || selected === value || value === app.vpc}>
                        {t.app.saveSettings}
                    </Button>
                    {app.pending_vpc != null && (
                        <Button
                            type="button"
                            variant="ghost"
                            disabled={save.isPending}
                            onClick={() => save.mutate(true)}
                        >
                            {t.project.cancelVpc}
                        </Button>
                    )}
                </div>
            </form>
        </Panel>
    );
}

function GeneralSettings({ app, base }: { app: App; base: string }) {
    const t = useT();
    const form = useForm({ name: app.name, port: String(app.port), start_command: app.start_command });
    function save() {
        form.transform((data) => ({ ...data, port: Number(data.port) }));
        form.patch(base, { preserveScroll: true });
    }

    return (
        <SectionForm
            section="general"
            dirty={form.isDirty}
            pending={form.processing}
            saved={form.recentlySuccessful}
            error={Object.values(form.errors)[0]}
            onSave={save}
        >
            <Field
                label={t.common.name}
                name="name"
                required
                pattern="[a-z0-9]([a-z0-9\\-]{0,38}[a-z0-9])?"
                title={t.app.nameRule}
                dir="ltr"
                value={form.data.name}
                onChange={(event) => form.setData('name', event.target.value)}
            />
            <div className="max-w-48">
                <Field
                    label={t.app.containerPort}
                    name="port"
                    dir="ltr"
                    type="number"
                    required
                    min={1}
                    max={65535}
                    value={form.data.port}
                    onChange={(event) => form.setData('port', event.target.value)}
                />
            </div>
            <Field
                label={t.app.startCommand}
                name="start_command"
                dir="ltr"
                className="font-mono"
                maxLength={4096}
                placeholder={t.app.startCommandDefault}
                hint={t.app.startCommandHint}
                value={form.data.start_command}
                onChange={(event) => form.setData('start_command', event.target.value)}
            />
        </SectionForm>
    );
}

function ResourceSettings({ app, base }: { app: App; base: string }) {
    const t = useT();
    const form = useForm({ cpu_limit: String(app.cpu_limit), memory_mb: String(app.memory_mb) });
    function save() {
        form.transform((data) => ({ cpu_limit: Number(data.cpu_limit), memory_mb: Number(data.memory_mb) }));
        form.patch(`${base}?section=resources`, { preserveScroll: true });
    }
    return (
        <SectionForm
            section="resources"
            dirty={form.isDirty}
            pending={form.processing}
            saved={form.recentlySuccessful}
            error={Object.values(form.errors)[0]}
            onSave={save}
        >
            <div className="grid gap-4 sm:grid-cols-2">
                <Field
                    label={t.app.cpuLimit}
                    name="cpu"
                    dir="ltr"
                    type="number"
                    min={0}
                    max={256}
                    step="0.05"
                    hintTooltip
                    hint={t.app.zeroUnlimited}
                    value={form.data.cpu_limit}
                    onChange={(event) => form.setData('cpu_limit', event.target.value)}
                />
                <Field
                    label={t.app.memoryLimit}
                    name="memory"
                    dir="ltr"
                    type="number"
                    min={0}
                    step="1"
                    hintTooltip
                    hint={t.app.zeroUnlimited}
                    value={form.data.memory_mb}
                    onChange={(event) => form.setData('memory_mb', event.target.value)}
                />
            </div>
        </SectionForm>
    );
}

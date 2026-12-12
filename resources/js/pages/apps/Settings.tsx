import { Link, router, useForm } from '@inertiajs/react';

import { ConfirmButton, cx, Field, Panel } from '@/components/ui';
import { useCan } from '@/lib/can';
import { useT } from '@/lib/i18n';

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

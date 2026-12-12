import { router, useForm } from '@inertiajs/react';
import { useState } from 'react';

import { Button, CheckOption, ConfirmButton, ErrorNote, HelpTip, Panel } from '@/components/ui';
import { useT } from '@/lib/i18n';
import type { App, AppDetails } from './detail-types';

export function WebhookSettings({ base, details }: { base: string; details: AppDetails }) {
    const t = useT();
    const text = t.deployHook;
    const [copied, setCopied] = useState(false);
    const [pending, setPending] = useState(false);
    const [error, setError] = useState('');
    const url = details.deploy_hook_token
        ? `${window.location.origin}/api/hooks/deploy/${details.deploy_hook_token}`
        : '';
    const git = details.app.source_type === 'git';

    function change(method: 'post' | 'delete') {
        setPending(true);
        setCopied(false);
        setError('');
        router.visit(`${base}/deploy-hook?section=webhook`, {
            method,
            preserveScroll: true,
            onError: (errors) => setError(Object.values(errors)[0] ?? ''),
            onFinish: () => setPending(false),
        });
    }

    return (
        <>
            <Panel
                title={
                    <span className="inline-flex items-center gap-2">
                        {text.title}
                        <HelpTip label={text.title}>{text.intro}</HelpTip>
                    </span>
                }
            >
                <div className="space-y-3 p-4">
                    {!url ? (
                        <div className="flex flex-wrap items-center justify-between gap-3">
                            <p className="text-sm text-muted">{text.off}</p>
                            <Button disabled={pending} onClick={() => change('post')}>
                                {text.turnOn}
                            </Button>
                        </div>
                    ) : (
                        <>
                            <div className="space-y-1.5">
                                <p className="text-xs text-muted">{text.url}</p>
                                <div className="flex flex-col gap-2 sm:flex-row">
                                    <input
                                        readOnly
                                        value={url}
                                        aria-label={text.url}
                                        dir="ltr"
                                        onFocus={(e) => e.target.select()}
                                        className="block h-9 min-w-0 flex-1 border border-line bg-bg px-3 font-mono text-xs text-fg"
                                    />
                                    <Button
                                        variant="ghost"
                                        onClick={() => {
                                            void navigator.clipboard
                                                .writeText(url)
                                                .then(() => setCopied(true))
                                                .catch(() => setCopied(false));
                                        }}
                                    >
                                        {copied ? t.common.copied : t.common.copy}
                                    </Button>
                                </div>
                            </div>
                            {(/^(localhost|127\.|10\.|192\.168\.)/.test(location.hostname) ||
                                /\.(local|test)$/.test(location.hostname)) && (
                                <p className="text-xs text-warn">{text.unreachable}</p>
                            )}
                            <p className="text-xs text-muted">
                                {git ? text.gitHowTo(details.app.git_branch) : text.imageHowTo}
                            </p>
                            {git && <p className="text-xs text-muted">{text.queued}</p>}
                            <div className="flex flex-wrap items-center gap-2 pt-1">
                                <ConfirmButton
                                    label={text.newUrl}
                                    confirm={text.newUrlConfirm}
                                    pending={pending}
                                    onConfirm={() => change('post')}
                                />
                                <ConfirmButton
                                    label={text.turnOff}
                                    confirm={text.turnOffConfirm}
                                    pending={pending}
                                    onConfirm={() => change('delete')}
                                />
                                <span className="text-xs text-muted">{text.newUrlHint}</span>
                            </div>
                        </>
                    )}
                    {error && <ErrorNote>{error}</ErrorNote>}
                </div>
            </Panel>
            {git && (
                <GitPushSettings base={base} app={details.app} automatic={details.push_deploy_available ?? false} />
            )}
        </>
    );
}

function GitPushSettings({ base, app, automatic }: { base: string; app: App; automatic: boolean }) {
    const t = useT();
    const form = useForm({ paths: app.watch_paths.join('\n') });
    return (
        <Panel
            title={t.deployHook.pushTitle}
            actions={<HelpTip label={t.deployHook.pushTitle}>{t.deployHook.pushIntro}</HelpTip>}
        >
            <form
                className="space-y-4 p-4"
                onSubmit={(event) => {
                    event.preventDefault();
                    form.transform(({ paths }) => ({
                        watch_paths: paths
                            .split('\n')
                            .map((path) => path.trim())
                            .filter(Boolean),
                    }));
                    form.patch(`${base}?section=webhook`, { preserveScroll: true });
                }}
            >
                {automatic && <PushDeploy base={base} app={app} section="webhook" />}
                <label className="block space-y-2 text-xs text-muted">
                    <span>{t.deployHook.watchPaths}</span>
                    <textarea
                        className="block min-h-24 w-full border border-line bg-bg p-2 font-mono text-sm text-fg"
                        dir="ltr"
                        value={form.data.paths}
                        onChange={(e) => form.setData('paths', e.target.value)}
                    />
                    <span>{t.deployHook.watchPathsHint}</span>
                </label>
                {Object.values(form.errors)[0] && <ErrorNote>{Object.values(form.errors)[0]}</ErrorNote>}
                <Button type="submit" disabled={!form.isDirty || form.processing}>
                    {t.app.saveSettings}
                </Button>
            </form>
        </Panel>
    );
}

export function PushDeploy({ base, app, section }: { base: string; app: App; section: 'webhook' | 'source' }) {
    const t = useT();
    const [pending, setPending] = useState(false);
    return (
        <CheckOption
            checked={app.push_deploy}
            disabled={pending}
            label={section === 'webhook' ? t.deployHook.appPush(app.git_branch) : t.app.pushDeploy}
            hint={section === 'webhook' ? t.deployHook.appPushHint : t.app.pushDeployHint}
            onChange={(on) => {
                setPending(true);
                router.put(
                    `${base}/push-deploy?section=${section}`,
                    { on },
                    { preserveScroll: true, onFinish: () => setPending(false) },
                );
            }}
        />
    );
}

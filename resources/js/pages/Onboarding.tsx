import { Head, Link, router, usePage } from '@inertiajs/react';
import { type ReactNode, useState } from 'react';

import { Button, cx, ErrorNote } from '@legacy/components/ui';
import { rich, useT } from '@legacy/lib/i18n';

import type { SharedProps } from '@/types';

type Props = {
    step: number;
    completed: boolean;
    panel_domain: string;
    storage_count: number;
    registry_count: number;
    notification_count: number;
};

type StepDef = {
    id: string;
    title: string;
    intro: string;
    body: () => ReactNode;
};

export default function Onboarding({
    step: stepParam,
    panel_domain,
    storage_count,
    registry_count,
    notification_count,
}: Props) {
    const { name } = usePage<SharedProps>().props;
    const t = useT();
    const [finishing, setFinishing] = useState(false);
    const [error, setError] = useState<string | null>(null);

    const steps: StepDef[] = [
        {
            id: 'domain',
            title: t.onboarding.domainTitle,
            intro: t.onboarding.domainIntro,
            body: () => (
                <div className="space-y-2 border border-line bg-surface p-4 text-sm">
                    <p className="text-muted">
                        {panel_domain ? (
                            <span dir="ltr" className="text-accent">
                                https://{panel_domain}
                            </span>
                        ) : (
                            t.onboarding.domainIntro
                        )}
                    </p>
                    <p className="text-xs text-muted">
                        <Link href="/settings" className="text-accent hover:underline">
                            {t.common.settings}
                        </Link>
                    </p>
                </div>
            ),
        },
        {
            id: 'storage',
            title: t.onboarding.storageTitle,
            intro: t.onboarding.storageIntro,
            body: () => (
                <div className="space-y-2 border border-line bg-surface p-4 text-sm text-muted">
                    <p>
                        {storage_count > 0
                            ? `${storage_count} ${t.shell.storage.toLowerCase()}`
                            : t.onboarding.storageIntro}
                    </p>
                    <p className="text-xs">
                        {rich(t.onboarding.storageBuiltin, {
                            a: (c) => (
                                <Link href="/storage" className="text-accent hover:underline">
                                    {c}
                                </Link>
                            ),
                        })}
                    </p>
                </div>
            ),
        },
        {
            id: 'registry',
            title: t.onboarding.registryTitle,
            intro: t.onboarding.registryIntro,
            body: () => (
                <div className="space-y-2 border border-line bg-surface p-4 text-sm text-muted">
                    <p>
                        {registry_count > 0
                            ? `${registry_count} ${t.shell.registry.toLowerCase()}`
                            : t.onboarding.registryIntro}
                    </p>
                    <p className="text-xs">
                        <Link href="/registry" className="text-accent hover:underline">
                            {t.shell.registry}
                        </Link>
                    </p>
                </div>
            ),
        },
        {
            id: 'notifications',
            title: t.onboarding.notificationsTitle,
            intro: t.onboarding.notificationsIntro,
            body: () => (
                <div className="space-y-2 border border-line bg-surface p-4 text-sm text-muted">
                    <p>
                        {notification_count > 0
                            ? `${notification_count} ${t.onboarding.notificationsTitle.toLowerCase()}`
                            : t.onboarding.notificationsIntro}
                    </p>
                    <p className="text-xs">
                        <Link href="/settings?tab=notifications" className="text-accent hover:underline">
                            {t.common.settings}
                        </Link>
                    </p>
                </div>
            ),
        },
        {
            id: 'deploy',
            title: t.onboarding.deployTitle,
            intro: t.onboarding.deployIntro,
            body: () => (
                <ul className="space-y-2 border border-line bg-surface p-4 text-sm text-muted">
                    {[t.onboarding.projectLine, t.onboarding.appLine, t.onboarding.domainLine].map((line) => (
                        <li key={line}>{rich(line, { b: (c) => <span className="text-fg">{c}</span> })}</li>
                    ))}
                </ul>
            ),
        },
    ];

    const index = Math.min(Math.max(stepParam, 0), steps.length - 1);
    const step = steps[index];
    const last = index === steps.length - 1;

    function go(i: number) {
        router.get('/onboarding', { step: i }, { preserveScroll: true });
    }

    function finish(to: '/' | '/projects') {
        setError(null);
        setFinishing(true);
        router.post(
            '/onboarding/complete',
            { to },
            {
                onError: (errors) => {
                    const first = Object.values(errors)[0];
                    setError(typeof first === 'string' ? first : 'Could not complete onboarding.');
                },
                onFinish: () => setFinishing(false),
            },
        );
    }

    return (
        <>
            <Head title={step.title} />
            <main className="flex min-h-full justify-center p-4 md:p-8">
                <div className="w-full max-w-2xl space-y-6">
                    <div className="flex items-baseline justify-between gap-4">
                        <p className="font-pixel text-xl text-accent">{name}</p>
                        <button
                            type="button"
                            className="text-xs text-muted hover:text-fg"
                            disabled={finishing}
                            onClick={() => finish('/')}
                        >
                            {t.onboarding.skip}
                        </button>
                    </div>

                    <ol className="flex flex-wrap gap-2" aria-label={t.onboarding.stepsLabel}>
                        {steps.map((s, i) => (
                            <li key={s.id}>
                                <button
                                    type="button"
                                    onClick={() => go(i)}
                                    aria-current={i === index ? 'step' : undefined}
                                    className={cx(
                                        'flex items-center gap-2 border px-3 py-1.5 text-xs',
                                        i === index
                                            ? 'border-accent text-accent'
                                            : i < index
                                              ? 'border-line text-fg'
                                              : 'border-line text-muted',
                                    )}
                                >
                                    <span className="font-pixel">{i + 1}</span>
                                    {s.title}
                                </button>
                            </li>
                        ))}
                    </ol>

                    <div>
                        <h1 className="font-pixel text-base uppercase">{step.title}</h1>
                        <p className="mt-1 text-sm text-muted">{step.intro}</p>
                    </div>

                    {step.body()}

                    {error && <ErrorNote>{error}</ErrorNote>}

                    <div className="flex flex-wrap items-center justify-between gap-2 border-t border-line pt-4">
                        <Button variant="ghost" type="button" disabled={index === 0} onClick={() => go(index - 1)}>
                            {t.onboarding.back}
                        </Button>
                        {last ? (
                            <span className="flex flex-wrap gap-2">
                                <Button variant="ghost" type="button" disabled={finishing} onClick={() => finish('/')}>
                                    {t.onboarding.goToOverview}
                                </Button>
                                <Button type="button" disabled={finishing} onClick={() => finish('/projects')}>
                                    {t.onboarding.createProject}
                                </Button>
                            </span>
                        ) : (
                            <Button type="button" onClick={() => go(index + 1)}>
                                {t.onboarding.next}
                            </Button>
                        )}
                    </div>
                </div>
            </main>
        </>
    );
}

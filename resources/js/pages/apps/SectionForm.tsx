import { type FormEvent, type ReactNode } from 'react';

import { Button, ErrorNote, HelpTip, Panel } from '@/components/ui';
import { useT } from '@/lib/i18n';

export function SectionForm({
    section,
    dirty,
    pending,
    saved,
    error,
    onSave,
    children,
}: {
    section: 'general' | 'source' | 'resources';
    dirty: boolean;
    pending: boolean;
    saved: boolean;
    error?: string;
    onSave: () => void;
    children: ReactNode;
}) {
    const t = useT();
    const title = t.app.settingsSections[section];
    function submit(event: FormEvent) {
        event.preventDefault();
        onSave();
    }
    return (
        <Panel title={title} actions={<HelpTip label={title}>{t.app.appliesNextDeploy}</HelpTip>}>
            <form onSubmit={submit} className="space-y-4 p-4">
                {children}
                {error && <ErrorNote>{error}</ErrorNote>}
                {saved && !dirty && <p className="text-xs text-accent">{t.common.saved}</p>}
                <Button type="submit" disabled={!dirty || pending}>
                    {pending ? t.common.saving : t.app.saveSettings}
                </Button>
            </form>
        </Panel>
    );
}

import { useForm } from '@inertiajs/react';
import type { FormEvent } from 'react';

import { Sheet, SheetActions } from '@/components/sheet';
import { Button, ErrorNote, Field } from '@/components/ui';
import { useT } from '@/lib/i18n';

export function NewProjectSheet({ open, onOpenChange }: { open: boolean; onOpenChange: (open: boolean) => void }) {
    const t = useT();

    return (
        <Sheet open={open} onOpenChange={onOpenChange} title={t.projects.newProject}>
            {open && <NewProjectForm onClose={() => onOpenChange(false)} />}
        </Sheet>
    );
}

function NewProjectForm({ onClose }: { onClose: () => void }) {
    const t = useT();
    const form = useForm({ name: '', description: '' });

    function submit(e: FormEvent) {
        e.preventDefault();
        form.post('/projects', {
            onSuccess: () => onClose(),
        });
    }

    const error = form.errors.name ?? form.errors.description;

    return (
        <form onSubmit={submit} className="gap-5 p-5">
            <Field
                label={t.common.name}
                name="name"
                required
                autoFocus
                maxLength={64}
                value={form.data.name}
                onChange={(e) => form.setData('name', e.target.value)}
            />
            <Field
                label={`${t.common.description} (${t.common.optional})`}
                name="description"
                maxLength={500}
                value={form.data.description}
                onChange={(e) => form.setData('description', e.target.value)}
            />
            {error && <ErrorNote>{error}</ErrorNote>}
            <SheetActions>
                <Button type="submit" disabled={form.processing}>
                    {form.processing ? t.common.creating : t.projects.createProject}
                </Button>
                <Button type="button" variant="ghost" onClick={onClose}>
                    {t.common.cancel}
                </Button>
            </SheetActions>
        </form>
    );
}

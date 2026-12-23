import { router } from '@inertiajs/react';
import { useEffect, useState, type FormEvent } from 'react';

import { useT } from '@/lib/i18n';
import { requestJson } from '@/lib/json';

import { useDebounced } from './list-controls';
import { FormActions, NewAppLayout } from './new-app-layout';
import { SourceToggle, type OtherSource, type SourceForm } from './source';
import { VpcChoice } from './vpc';
import { Badge, Button, cx, ErrorNote } from './ui';
import { YamlEditor } from './yaml-editor';

type ComposeResult = {
    apps: { id?: string; name: string; image: string; port: number; variables: string[]; volumes: string[] }[];
    notes: { app: string; kind: 'linked' | 'check' | 'skipped'; text: string }[];
};

/** The line a converter message is about: "line 3: …" from the YAML reader, or the service it names. */
function errorLine(message: string, file: string): number | undefined {
    const at = /\bline (\d+)/.exec(message);
    if (at) return Number(at[1]);
    const service = /^service (\S+?):? /.exec(message);
    if (!service) return undefined;
    const i = file.split('\n').findIndex((l) => l.trim().replace(/["']/g, '') === service[1] + ':');
    return i < 0 ? undefined : i + 1;
}

const example = `services:
  web:
    image: wordpress:6
    ports: ["8080:80"]
    environment:
      WORDPRESS_DB_HOST: db
    volumes: ["site:/var/www/html"]
  db:
    image: mariadb:11.4
    volumes: ["data:/var/lib/mysql"]`;

/**
 * The new app form with a Compose file as the source. The file is converted, not run: the
 * summary shows the apps it becomes and what was changed or left out as it is typed. Nothing
 * is deployed. onSource leaves for another source.
 */
export function NewFromCompose({
    projectId,
    onDone,
    onSource,
}: {
    projectId: string;
    onDone: () => void;
    onSource: (v: SourceForm['source_type'] | OtherSource) => void;
}) {
    const t = useT();
    const [file, setFile] = useState('');
    const [vpc, setVpc] = useState<string | null>(null);
    // Checked as it is typed, by the converter itself: what it accepts here is what it creates.
    const typed = useDebounced(file, 400);
    const [check, setCheck] = useState<{ file: string; result?: ComposeResult; error?: string }>({ file: '' });
    const [creating, setCreating] = useState(false);
    const [failure, setFailure] = useState('');

    useEffect(() => {
        if (typed.trim() === '') return;
        const controller = new AbortController();
        requestJson<ComposeResult>(
            `/projects/${projectId}/compose`,
            { compose: typed, dry_run: true },
            controller.signal,
        ).then(
            (result) => setCheck({ file: typed, result }),
            (e: Error) => e.name !== 'AbortError' && setCheck({ file: typed, error: e.message }),
        );
        return () => controller.abort();
    }, [typed, projectId]);

    const settled = typed === file && check.file === file;
    const problem = settled && file.trim() !== '' && check.error ? check.error : '';
    const valid = settled && file.trim() !== '' ? check.result : undefined;

    async function submit(e: FormEvent) {
        e.preventDefault();
        if (!valid) return;
        setCreating(true);
        setFailure('');
        try {
            await requestJson<ComposeResult>(`/projects/${projectId}/compose`, {
                compose: file,
                vpc: vpc ?? '',
                dry_run: false,
            });
            router.visit(`/projects/${projectId}`);
        } catch (error) {
            setFailure((error as Error).message || t.compose.failed);
            setCreating(false);
        }
    }

    // The summary is the conversion itself: the apps the file becomes, and what it lost.
    const tones = { linked: 'accent', check: 'warn', skipped: 'muted' } as const;
    const notes = (app: string) => {
        const list = valid?.notes.filter((n) => n.app === app) ?? [];
        return list.length === 0 ? null : (
            <ul className="space-y-2 pt-2">
                {list.map((n) => (
                    <li key={n.kind + n.text} className="space-y-1">
                        <Badge tone={tones[n.kind]}>{t.compose.kinds[n.kind]}</Badge>
                        <p className="text-xs leading-relaxed [overflow-wrap:anywhere]">{n.text}</p>
                    </li>
                ))}
            </ul>
        );
    };
    const summary = !valid ? (
        <p className="px-4 py-3 text-sm text-muted">—</p>
    ) : (
        <ul className="divide-y divide-line">
            {valid.apps.map((a) => (
                <li key={a.name} className="px-4 py-3">
                    <span className="block text-sm" dir="ltr">
                        {a.name}
                    </span>
                    <span className="block text-xs text-muted [overflow-wrap:anywhere]">
                        <span dir="ltr">{a.image}</span>
                        {[t.compose.summary(a.port, a.variables.length, a.volumes.length)]
                            .filter(Boolean)
                            .map((x) => ` · ${x}`)}
                    </span>
                    {notes(a.name)}
                </li>
            ))}
            {notes('') && <li className="px-4 pt-1 pb-3">{notes('')}</li>}
        </ul>
    );

    return (
        <NewAppLayout onSubmit={submit} summary={summary}>
            <div>
                <SourceToggle value="compose" withOthers onChange={(v) => v !== 'compose' && onSource(v)} />
            </div>
            <div className="space-y-1.5">
                <label htmlFor="compose-file" className="block text-xs text-muted">
                    {t.compose.file}
                </label>
                <YamlEditor
                    id="compose-file"
                    autoFocus
                    value={file}
                    onChange={setFile}
                    placeholder={example}
                    errorLine={problem ? errorLine(problem, file) : undefined}
                />
                <p
                    role="status"
                    className={cx(
                        'min-h-4 text-xs break-words',
                        problem ? 'text-danger' : valid ? 'text-accent' : 'text-muted',
                    )}
                >
                    {file.trim() === ''
                        ? ''
                        : problem
                          ? problem
                          : valid
                            ? t.compose.valid(valid.apps.length, valid.notes.length)
                            : t.compose.checking}
                </p>
            </div>
            <VpcChoice value={vpc} onChange={setVpc} required={(valid?.apps.length ?? 0) > 1} />
            {failure && <ErrorNote>{failure}</ErrorNote>}
            <FormActions>
                <Button type="submit" disabled={!valid || creating}>
                    {creating ? t.common.creating : t.compose.create(valid?.apps.length ?? 0)}
                </Button>
                <Button type="button" variant="ghost" onClick={onDone}>
                    {t.common.cancel}
                </Button>
            </FormActions>
        </NewAppLayout>
    );
}

import { Sheet, SheetActions } from '@/components/sheet';
import { GitRepositories, type Repo } from '@/components/git-repositories';
import { postJSON } from '@/lib/passkeys';
import { Head, router, useForm } from '@inertiajs/react';
import { type FormEvent, type ReactNode, useState } from 'react';

import { Badge, Button, ConfirmButton, Empty, ErrorNote, Field, PageHeader, Panel } from '@/components/ui';
import { rich, useT } from '@/lib/i18n';

import AppLayout from '@/layouts/AppLayout';
import { useCan } from '@/lib/can';

type GitConn = {
    public_key?: string;
    install_url?: string;
    app_url?: string;
    id: string;
    type: string;
    name: string;
    base_url: string;
    created_at: string;
};

type Props = {
    projects: { id: string; name: string }[];
    connections: GitConn[];
};

export default function Git({ connections, projects }: Props) {
    const t = useT();
    const can = useCan();
    const [deployment, setDeployment] = useState<{ source: string; repo: Repo } | null>(null);
    const [github, setGithub] = useState(false);
    const callbackError = new URLSearchParams(location.search).get('git_error');
    const [failure, setFailure] = useState('');

    const [adding, setAdding] = useState<'gitlab' | 'deploy_key' | null>(null);
    const [deleting, setDeleting] = useState<string | null>(null);
    function remove(id: string) {
        setDeleting(id);
        router.delete(`/git/${id}`, {
            onError: (errors) => setFailure(errors.connection || Object.values(errors)[0]),
            onFinish: () => setDeleting(null),
        });
    }

    return (
        <div className="space-y-6">
            <Head title={t.settingsGit.title} />
            <PageHeader
                title={t.settingsGit.title}
                subtitle={t.settingsGit.intro}
                actions={
                    <div className="flex flex-wrap gap-2">
                        <Button onClick={() => setGithub(true)}>{t.settingsGit.connectGitHub}</Button>
                        <Button variant="ghost" onClick={() => setAdding('gitlab')}>
                            {t.settingsGit.connectGitLab}
                        </Button>
                        <Button variant="ghost" onClick={() => setAdding('deploy_key')}>
                            {t.settingsGit.addDeployKey}
                        </Button>
                    </div>
                }
            />

            <Sheet
                open={github}
                onOpenChange={setGithub}
                title={t.settingsGit.connectGitHub}
                description={t.settingsGit.intro}
            >
                {github && <ConnectGitHub onCancel={() => setGithub(false)} />}
            </Sheet>
            {callbackError && <ErrorNote>{t.settingsGit.notConnected(callbackError)}</ErrorNote>}
            {failure && <ErrorNote>{failure}</ErrorNote>}
            <Sheet
                open={!!adding}
                onOpenChange={(open) => {
                    if (!open) setAdding(null);
                }}
                title={adding === 'gitlab' ? t.settingsGit.connectGitLab : t.settingsGit.addDeployKey}
                description={adding === 'deploy_key' ? t.settingsGit.deployKeyIntro : undefined}
            >
                {adding && <AddSource key={adding} kind={adding} onDone={() => setAdding(null)} />}
            </Sheet>
            <Sheet
                open={!!deployment}
                onOpenChange={(open) => {
                    if (!open) setDeployment(null);
                }}
                title="Deploy repository"
                description={deployment?.repo.full_name}
            >
                {deployment && (
                    <DeployRepository {...deployment} projects={projects} cancel={() => setDeployment(null)} />
                )}
            </Sheet>
            <Panel>
                {connections.length === 0 ? (
                    <Empty title={t.settingsGit.empty}>{t.settingsGit.emptyHint}</Empty>
                ) : (
                    <ul className="divide-y divide-line">
                        {connections.map((c) => (
                            <li
                                key={c.id}
                                className="flex flex-wrap items-center justify-between gap-4 px-4 py-3 text-sm"
                            >
                                <div className="min-w-0 flex-1">
                                    <span className="block">{c.name}</span>
                                    {c.base_url && (
                                        <span dir="ltr" className="text-xs text-muted">
                                            {c.base_url}
                                        </span>
                                    )}
                                    {c.public_key && <PublicKey value={c.public_key} />}
                                    {c.type === 'gitlab' && (
                                        <GitRepositories
                                            id={c.id}
                                            onDeploy={(repo) => setDeployment({ source: c.id, repo })}
                                        />
                                    )}
                                    {c.install_url && (
                                        <div className="mt-2 space-y-3">
                                            <div className="flex flex-wrap gap-4 text-xs">
                                                <a
                                                    href={c.install_url}
                                                    target="_blank"
                                                    rel="noreferrer"
                                                    className="text-accent hover:underline"
                                                >
                                                    {t.settingsGit.chooseRepos}
                                                </a>
                                                {c.app_url && (
                                                    <a
                                                        href={c.app_url}
                                                        target="_blank"
                                                        rel="noreferrer"
                                                        className="text-muted hover:underline"
                                                    >
                                                        {t.settingsGit.appPage}
                                                    </a>
                                                )}
                                            </div>
                                            <GitRepositories
                                                id={c.id}
                                                onDeploy={(repo) => setDeployment({ source: c.id, repo })}
                                            />
                                            {can.remove && (
                                                <p className="text-xs text-muted">{t.settingsGit.removeNote}</p>
                                            )}
                                        </div>
                                    )}
                                </div>
                                <div className="flex items-center gap-3">
                                    <Badge tone="muted">
                                        {c.type === 'github_app'
                                            ? 'GitHub App'
                                            : c.type === 'deploy_key'
                                              ? t.settingsGit.deployKeyBadge
                                              : c.type === 'gitlab'
                                                ? 'GitLab'
                                                : c.type}
                                    </Badge>
                                    {can.remove && (
                                        <ConfirmButton
                                            label={t.common.remove}
                                            confirm={t.common.yesRemove}
                                            pending={deleting === c.id}
                                            onConfirm={() => remove(c.id)}
                                        />
                                    )}
                                </div>
                            </li>
                        ))}
                    </ul>
                )}
            </Panel>
        </div>
    );
}

Git.layout = (page: ReactNode) => <AppLayout>{page}</AppLayout>;
function ConnectGitHub({ onCancel }: { onCancel: () => void }) {
    const t = useT();
    const [organization, setOrganization] = useState('');

    const [pending, setPending] = useState(false);
    const [error, setError] = useState('');
    async function submit(e: FormEvent) {
        e.preventDefault();
        setPending(true);
        setError('');
        try {
            const m = await postJSON<{ action_url: string; manifest: string }>('/git/github', {
                organization: organization.trim(),
            });
            const form = document.createElement('form');
            form.method = 'post';
            form.action = m.action_url;
            const input = document.createElement('input');
            input.type = 'hidden';
            input.name = 'manifest';
            input.value = m.manifest;
            form.appendChild(input);
            document.body.appendChild(form);

            form.submit();
        } catch (err) {
            setError(err instanceof Error ? err.message : String(err));
            setPending(false);
        }
    }
    return (
        <form onSubmit={submit} className="space-y-5 p-5">
            <ol className="list-decimal space-y-1 ps-5 text-xs text-muted">
                <li>{t.settingsGit.step1}</li>
                <li>{t.settingsGit.step2}</li>
                <li>{t.settingsGit.step3}</li>
            </ol>
            <div>
                <Field
                    label={t.settingsGit.organization}
                    name="github-organization"
                    placeholder="my-org"
                    dir="ltr"
                    hint={t.settingsGit.organizationHint}
                    value={organization}
                    onChange={(e) => setOrganization(e.target.value)}
                    autoComplete="off"
                />
            </div>
            {error && <ErrorNote>{error}</ErrorNote>}
            <SheetActions>
                <Button type="submit" disabled={pending}>
                    {pending ? t.settingsGit.openingGitHub : t.settingsGit.continueOnGitHub}
                </Button>
                <Button type="button" variant="ghost" onClick={onCancel}>
                    {t.common.cancel}
                </Button>
            </SheetActions>
        </form>
    );
}

function AddSource({ kind, onDone }: { kind: 'gitlab' | 'deploy_key'; onDone: () => void }) {
    const t = useT();
    const gitlab = kind === 'gitlab';
    const form = useForm({ type: kind, base_url: gitlab ? 'https://gitlab.com' : '', name: '', secret: '' });
    const error = Object.values(form.errors)[0];
    return (
        <form
            className="space-y-5 p-5"
            onSubmit={(e) => {
                e.preventDefault();
                form.post('/git', { onSuccess: onDone });
            }}
        >
            {gitlab ? (
                <>
                    <p className="text-xs text-muted">
                        {rich(t.settingsGit.gitlabIntro, {
                            c: (scope) => (
                                <code className="text-fg" dir="ltr">
                                    {scope}
                                </code>
                            ),
                        })}
                    </p>
                    <div className="space-y-5">
                        <Field
                            label={t.settingsGit.gitlabAddress}
                            name="gitlab-url"
                            type="url"
                            required
                            pattern="https://.+"
                            title={t.settingsGit.httpsUrl}
                            dir="ltr"
                            value={form.data.base_url}
                            onChange={(e) => form.setData('base_url', e.target.value)}
                        />
                        <Field
                            label={t.settingsGit.accessToken}
                            name="gitlab-token"
                            type="password"
                            required
                            placeholder="glpat-…"
                            dir="ltr"
                            value={form.data.secret}
                            onChange={(e) => form.setData('secret', e.target.value)}
                            autoComplete="off"
                        />
                    </div>
                </>
            ) : (
                <Field
                    label={t.settingsGit.deployKeyName}
                    name="deploy-key-name"
                    placeholder="shop-api"
                    maxLength={64}
                    value={form.data.name}
                    onChange={(e) => form.setData('name', e.target.value)}
                    autoComplete="off"
                />
            )}
            {error && <ErrorNote>{error}</ErrorNote>}
            <SheetActions>
                <Button type="submit" disabled={form.processing || (gitlab && !form.data.secret.trim())}>
                    {gitlab
                        ? form.processing
                            ? t.settingsGit.checkingToken
                            : t.settingsGit.connect
                        : form.processing
                          ? t.settingsGit.creating
                          : t.settingsGit.create}
                </Button>
                <Button type="button" variant="ghost" onClick={onDone}>
                    {t.common.cancel}
                </Button>
            </SheetActions>
        </form>
    );
}
function PublicKey({ value }: { value: string }) {
    const t = useT();
    const [copied, setCopied] = useState(false);
    async function copy() {
        try {
            await navigator.clipboard.writeText(value);
            setCopied(true);
        } catch {
            setCopied(false);
        }
    }
    return (
        <div className="mt-2 space-y-1.5">
            <div className="flex flex-col gap-2 sm:flex-row">
                <input
                    readOnly
                    value={value}
                    aria-label={t.settingsGit.publicKey}
                    dir="ltr"
                    onFocus={(e) => e.target.select()}
                    className="block h-8 min-w-0 flex-1 border border-line bg-bg px-2 font-mono text-xs text-fg focus:border-accent focus:outline-none"
                />
                <Button type="button" variant="ghost" className="h-8 px-3 text-xs" onClick={copy}>
                    {copied ? t.common.copied : t.common.copy}
                </Button>
            </div>
            <p className="text-xs text-muted">{t.settingsGit.deployKeyWhere}</p>
        </div>
    );
}

function DeployRepository({
    source,
    repo,
    projects,
    cancel,
}: {
    source: string;
    repo: Repo;
    projects: Props['projects'];
    cancel: () => void;
}) {
    const t = useT();
    const [project, setProject] = useState(projects[0]?.id ?? '');
    const form = useForm({ name: '', description: '' });
    function configure(id: string) {
        router.get(`/projects/${id}/new`, {
            git_source_id: source,
            git_repo: repo.clone_url,
            git_branch: repo.default_branch || 'main',
        });
    }
    function submit(event: FormEvent) {
        event.preventDefault();
        if (project) return configure(project);
        form.post('/projects', {
            onSuccess: (page) => configure((page.props.project as { id: string }).id),
        });
    }
    return (
        <form className="space-y-4" onSubmit={submit}>
            <p className="text-sm text-muted">Choose a project, then review the app settings before deployment.</p>
            <label className="block space-y-1 text-xs text-muted">
                <span>Project</span>
                <select
                    className="block h-9 w-full border border-line bg-bg px-3 text-sm text-fg"
                    value={project}
                    onChange={(e) => setProject(e.target.value)}
                >
                    {projects.map((p) => (
                        <option key={p.id} value={p.id}>
                            {p.name}
                        </option>
                    ))}
                    <option value="">{t.projects.newProject}</option>
                </select>
            </label>
            {!project && (
                <Field
                    name="name"
                    label="Project name"
                    required
                    maxLength={64}
                    value={form.data.name}
                    onChange={(e) => form.setData('name', e.target.value)}
                />
            )}
            {!project && form.errors.name && <ErrorNote>{form.errors.name}</ErrorNote>}
            <SheetActions>
                <Button type="button" variant="ghost" onClick={cancel}>
                    {t.common.cancel}
                </Button>
                <Button type="submit" disabled={form.processing}>
                    {project ? 'Configure app' : 'Create project and continue'}
                </Button>
            </SheetActions>
        </form>
    );
}

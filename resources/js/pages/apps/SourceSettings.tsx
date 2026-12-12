import { GitRepositories } from '@/components/git-repositories';
import { useForm } from '@inertiajs/react';

import { ComboField } from '@/components/combobox';
import { CheckOption, cx, Field } from '@/components/ui';
import { useT } from '@/lib/i18n';

import { SectionForm } from './SectionForm';
import { PushDeploy } from './Webhook';
import type { AppDetails } from './detail-types';

const builders = ['auto', 'dockerfile', 'railpack', 'nixpacks', 'buildpacks', 'static'] as const;
const builderNames: Record<string, string> = {
    dockerfile: 'Dockerfile',
    railpack: 'Railpack',
    nixpacks: 'Nixpacks',
    buildpacks: 'Buildpacks',
    static: 'Static',
};

export function builderLabel(builder: string, automatic: string): string {
    return builderNames[builder] ?? automatic;
}

export function SourceSettings({ base, details }: { base: string; details: AppDetails }) {
    const { app } = details;
    const t = useT();
    const s = t.source;
    const form = useForm({
        source_type: app.source_type,
        image: app.image,
        registry_id: app.registry_id,
        git_repo: app.git_repository,
        git_branch: app.git_branch || 'main',
        git_source_id: app.git_source_id,
        builder: app.builder || 'auto',
        build_context: app.build_context,
        dockerfile_path: app.dockerfile_path || 'Dockerfile',
        build_options: {
            build_command: app.build_options.build_command ?? '',
            output_dir: app.build_options.output_dir ?? '',
            image: app.build_options.image ?? '',
            spa: app.build_options.spa ?? false,
        },
    });
    const { data, setData } = form;
    const currentBuilder = data.builder;
    const build = (key: 'build_command' | 'output_dir' | 'image', value: string) => {
        setData('build_options', { ...data.build_options, [key]: value });
    };
    function save() {
        form.patch(`${base}?section=source`, { preserveScroll: true });
    }
    return (
        <SectionForm
            section="source"
            dirty={form.isDirty}
            pending={form.processing}
            saved={form.recentlySuccessful}
            error={Object.values(form.errors)[0]}
            onSave={save}
        >
            <div
                role="radiogroup"
                aria-label={s.source}
                className="inline-flex max-w-full overflow-x-auto border border-line"
            >
                {(['image', 'git'] as const).map((kind) => (
                    <button
                        key={kind}
                        type="button"
                        role="radio"
                        aria-checked={data.source_type === kind}
                        onClick={() => setData('source_type', kind)}
                        className={cx(
                            'h-8 shrink-0 px-3 text-sm whitespace-nowrap',
                            data.source_type === kind ? 'bg-accent text-accent-fg' : 'text-muted hover:text-fg',
                        )}
                    >
                        {kind === 'image' ? s.image : s.gitRepository}
                    </button>
                ))}
            </div>
            {data.source_type === 'image' ? (
                <>
                    <Field
                        label={s.image}
                        name="image"
                        dir="ltr"
                        required
                        hint={s.imageHint}
                        placeholder="nginx:alpine"
                        value={data.image}
                        onChange={(e) => setData('image', e.target.value)}
                    />
                    <ComboField
                        name="registry_id"
                        label={s.registryAccess}
                        value={data.registry_id || 'public'}
                        options={[{ value: 'public', label: s.publicImage }, ...(details.registry_options ?? [])]}
                        onChange={(value) => setData('registry_id', value === 'public' ? '' : value)}
                    />
                </>
            ) : (
                <>
                    <ComboField
                        name="git_source_id"
                        label={s.repositoryAccess}
                        value={data.git_source_id || 'public'}
                        options={[{ value: 'public', label: s.publicByUrl }, ...(details.git_options ?? [])]}
                        onChange={(value) => setData('git_source_id', value === 'public' ? '' : value)}
                    />
                    {details.git_options?.some(
                        (g) => g.value === data.git_source_id && ['github_app', 'gitlab'].includes(g.provider),
                    ) && (
                        <GitRepositories
                            key={data.git_source_id}
                            id={data.git_source_id}
                            onPick={(repo) =>
                                setData({ ...data, git_repo: repo.clone_url, git_branch: repo.default_branch })
                            }
                        />
                    )}
                    <Field
                        label={s.repositoryUrl}
                        name="git_repo"
                        dir="ltr"
                        required
                        placeholder="https://github.com/org/repo"
                        value={data.git_repo}
                        onChange={(e) => setData('git_repo', e.target.value)}
                    />
                    <Field
                        label={s.branch}
                        name="git_branch"
                        dir="ltr"
                        required
                        value={data.git_branch}
                        onChange={(e) => setData('git_branch', e.target.value)}
                    />
                    <ComboField
                        name="builder"
                        label={s.builder}
                        value={currentBuilder}
                        options={builders.map((value) => ({ value, label: builderLabel(value, s.builderAuto) }))}
                        onChange={(value) => setData('builder', value)}
                    />
                    <Field
                        label={s.buildContext}
                        name="build_context"
                        dir="ltr"
                        hint={s.buildContextHint}
                        value={data.build_context}
                        onChange={(e) => setData('build_context', e.target.value)}
                    />
                    {(currentBuilder === 'auto' || currentBuilder === 'dockerfile') && (
                        <Field
                            label="Dockerfile"
                            name="dockerfile_path"
                            dir="ltr"
                            hint={s.dockerfileHint}
                            value={data.dockerfile_path}
                            onChange={(e) => setData('dockerfile_path', e.target.value)}
                        />
                    )}
                    {(currentBuilder === 'nixpacks' || currentBuilder === 'static') && (
                        <Field
                            label={s.buildCommand}
                            name="build_command"
                            value={data.build_options.build_command}
                            hint={currentBuilder === 'static' ? s.staticBuildCommandHint : s.buildCommandHint}
                            onChange={(e) => build('build_command', e.target.value)}
                        />
                    )}
                    {currentBuilder === 'static' && (
                        <>
                            <Field
                                label={s.outputDir}
                                name="output_dir"
                                value={data.build_options.output_dir}
                                hint={s.outputDirHint}
                                onChange={(e) => build('output_dir', e.target.value)}
                            />
                            <CheckOption
                                label={s.spa}
                                hint={s.spaHint}
                                checked={data.build_options.spa}
                                onChange={(checked) =>
                                    setData('build_options', { ...data.build_options, spa: checked })
                                }
                            />
                        </>
                    )}
                    {(currentBuilder === 'buildpacks' ||
                        (currentBuilder === 'static' && data.build_options.build_command)) && (
                        <Field
                            label={currentBuilder === 'buildpacks' ? s.builderImage : s.buildImage}
                            name="build_image"
                            value={data.build_options.image}
                            onChange={(e) => build('image', e.target.value)}
                        />
                    )}
                </>
            )}
            {app.source_type === 'image' && details.push_deploy_available && (
                <PushDeploy base={base} app={app} section="source" />
            )}
        </SectionForm>
    );
}

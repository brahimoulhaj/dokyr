import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { useState, type FormEvent, type ReactNode } from 'react'
import { api, projectsQuery, type Project } from '../lib/api'
import { useT } from '../lib/i18n'
import { Button, ErrorNote, Field } from './ui'

/**
 * The way to a first app: names the project it goes into, creates it and opens the new-app
 * form. before runs first, for what must be saved before leaving the page.
 */
export function FirstApp({ before, children }: { before?: () => Promise<unknown>; children?: ReactNode }) {
  const t = useT()
  const queryClient = useQueryClient()
  const navigate = useNavigate()
  const [name, setName] = useState(t.onboarding.projectDefault)
  const create = useMutation({
    mutationFn: async () => {
      await before?.()
      return api<Project>('/projects', { method: 'POST', body: { name, description: '' } })
    },
    onSuccess: (p) => {
      void queryClient.invalidateQueries({ queryKey: projectsQuery.queryKey })
      void navigate({ to: '/projects/$projectId/new', params: { projectId: p.id } })
    },
  })
  return (
    <form onSubmit={(e: FormEvent) => { e.preventDefault(); create.mutate() }} className="space-y-4 text-start">
      <Field label={t.onboarding.projectName} name="project-name" required maxLength={64} value={name}
        hint={t.onboarding.projectHint} onChange={(e) => setName(e.target.value)} />
      {create.error && <ErrorNote>{create.error.message}</ErrorNote>}
      <div className="flex flex-wrap gap-2">
        <Button type="submit" disabled={create.isPending || !name.trim()}>{create.isPending ? t.common.creating : t.onboarding.deployFirst}</Button>
        {children}
      </div>
    </form>
  )
}

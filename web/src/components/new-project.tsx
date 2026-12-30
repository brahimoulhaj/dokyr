import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { useState, type FormEvent } from 'react'
import { api, projectsQuery, type Project } from '../lib/api'
import { useT } from '../lib/i18n'
import { SheetActions } from './sheet'
import { Button, ErrorNote, Field } from './ui'

export function NewProject({ onDone }: { onDone: () => void }) {
  const t = useT()
  const queryClient = useQueryClient()
  const navigate = useNavigate()
  const [name, setName] = useState('')
  const [description, setDescription] = useState('')

  const create = useMutation({
    mutationFn: () => api<Project>('/projects', { method: 'POST', body: { name, description } }),
    onSuccess: (p) => {
      queryClient.invalidateQueries({ queryKey: projectsQuery.queryKey })
      navigate({ to: '/projects/$projectId', params: { projectId: p.id } })
    },
  })

  function submit(e: FormEvent) {
    e.preventDefault()
    create.mutate()
  }

  return (
    <form onSubmit={submit} className="space-y-5 p-5">
      <Field label={t.common.name} name="name" required autoFocus maxLength={64} value={name} onChange={(e) => setName(e.target.value)} />
      <Field label={`${t.common.description} (${t.common.optional})`} name="description" maxLength={500} value={description} onChange={(e) => setDescription(e.target.value)} />
      {create.error && <ErrorNote>{create.error.message}</ErrorNote>}
      <SheetActions>
        <Button type="submit" disabled={create.isPending}>
          {create.isPending ? t.common.creating : t.projects.createProject}
        </Button>
        <Button type="button" variant="ghost" onClick={onDone}>
          {t.common.cancel}
        </Button>
      </SheetActions>
    </form>
  )
}

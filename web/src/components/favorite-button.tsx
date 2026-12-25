import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Star } from '@phosphor-icons/react/dist/csr/Star'
import { toast } from '@yusufceng1z/ding-react'
import { api, projectsQuery, type Project } from '../lib/api'
import { useT } from '../lib/i18n'
import { cx } from './ui'

/** A star that makes the project one of the signed-in user's favorites, which the sidebar lists first. */
export function FavoriteButton({ projectId, className }: { projectId: string; className?: string }) {
  const t = useT().shell
  const qc = useQueryClient()
  const on = useQuery(projectsQuery).data?.find((p) => p.id === projectId)?.favorite ?? false
  const show = (favorite: boolean) => qc.setQueryData<Project[]>(projectsQuery.queryKey, (list) => list?.map((p) => (p.id === projectId ? { ...p, favorite } : p)))
  const toggle = useMutation({
    mutationFn: (favorite: boolean) => api(`/projects/${projectId}/favorite`, { method: favorite ? 'PUT' : 'DELETE' }),
    onMutate: async (favorite) => {
      // A list being read now would bring the old state back.
      await qc.cancelQueries({ queryKey: projectsQuery.queryKey, exact: true })
      show(favorite)
    },
    onError: (e, favorite) => {
      show(!favorite)
      toast.error(e.message)
    },
    onSettled: () => qc.invalidateQueries({ queryKey: projectsQuery.queryKey, exact: true }),
  })
  return (
    <button type="button" aria-pressed={on} aria-label={t.favorite} title={on ? t.unfavorite : t.favorite} disabled={toggle.isPending} onClick={() => toggle.mutate(!on)}
      className={cx('inline-flex size-8 shrink-0 items-center justify-center hover:text-accent focus-visible:outline-1 focus-visible:outline-accent', on ? 'text-accent' : 'text-muted', className)}>
      <Star aria-hidden size={16} weight={on ? 'fill' : 'regular'} />
    </button>
  )
}

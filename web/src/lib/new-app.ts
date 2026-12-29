import type { FormEvent } from 'react'
import { toast } from '@yusufceng1z/ding-react'
import { api, type Deployment } from './api'
import { tr } from './i18n'

/** The button that creates without deploying has this value; Enter and the main button deploy. */
export const createOnlyValue = 'create'

export const wantsDeploy = (e: FormEvent) =>
  ((e.nativeEvent as SubmitEvent).submitter as HTMLButtonElement | null)?.value !== createOnlyValue

/** The apps just made to use an existing database: their page opens the sheet that connects it. */
export const connectNext = new Set<string>()

/**
 * Starts the first deployment of new apps, one after the other: the ones others depend on
 * first. The apps exist either way, so a refusal is a toast and Deploy on the app's page
 * tries again. Tells whether all were started.
 */
export async function deployNew(apps: { id: string; name: string }[]): Promise<boolean> {
  let all = true
  for (const app of apps) {
    try {
      await api<Deployment>(`/apps/${app.id}/deploy`, { method: 'POST' })
    } catch (e) {
      all = false
      toast.error(tr().newApp.deployRefused(app.name), { description: e instanceof Error ? e.message : String(e) })
    }
  }
  return all
}

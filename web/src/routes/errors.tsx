import { useT } from '../lib/i18n'
import { usePageTitle } from '../lib/title'

/** Shown in place of a page that could not be drawn or loaded; the menu around it stays. */
export function PageError({ error }: { error: unknown }) {
  const t = useT().shell
  usePageTitle(t.wentWrong)
  return (
    <div className="mx-auto my-8 max-w-sm border border-danger/60 p-6 text-sm">
      <h1 className="font-medium text-danger">{t.wentWrong}</h1>
      <p className="mt-2 text-muted">{error instanceof Error ? error.message : String(error)}</p>
      <button type="button" className="mt-4 border border-line px-3 py-1 hover:border-line-strong" onClick={() => location.reload()}>
        {t.reload}
      </button>
    </div>
  )
}

/** The same when there is no menu: signing in, or the frame of the app itself. */
export function ErrorPage({ error }: { error: unknown }) {
  return <main className="p-4"><PageError error={error} /></main>
}

export function NotFoundPage() {
  const t = useT().shell
  usePageTitle('404')
  return (
    <main className="flex min-h-full flex-col items-center justify-center gap-2 p-4 text-sm">
      <h1 className="font-pixel text-lg">404</h1>
      <p className="text-muted">{t.notFound}</p>
      <a className="text-accent underline" href="/">{t.goHome}</a>
    </main>
  )
}

import { tr } from './i18n'

const RELOADED = 'reloaded-from'

/**
 * Loads a part of the app that is not in the first download: a page, a language, a chart.
 * After an update of the panel the files this tab knows are gone from the server; the tab
 * then reloads into the new version. While the panel cannot be reached it does not reload,
 * which would replace the page with the browser's own error.
 */
export async function load<T>(part: () => Promise<T>): Promise<T> {
  try {
    return await part()
  } catch (error) {
    if (await updated()) {
      location.reload()
      return new Promise(() => {}) // nothing to draw while the page goes away
    }
    throw new Error(tr()?.shell.partFailed ?? String(error), { cause: error })
  }
}

/** Whether the server's page names another version of the app than the one running. */
async function updated(): Promise<boolean> {
  const running = document.querySelector('script[type="module"][src]')?.getAttribute('src')
  if (!running) return false
  try {
    const res = await fetch('/', { cache: 'no-store' })
    if (!res.ok || (await res.text()).includes(running)) return false
    // Once per version: a proxy that keeps serving the old page must not make a loop.
    if (sessionStorage.getItem(RELOADED) === running) return false
    sessionStorage.setItem(RELOADED, running)
    return true
  } catch {
    return false // no answer, or no storage to remember the reload in
  }
}

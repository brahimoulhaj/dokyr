import '@fontsource/jetbrains-mono/400.css'
import '@fontsource/jetbrains-mono/500.css'
import '@fontsource/silkscreen/400.css'
import '@fontsource/ibm-plex-sans-arabic/arabic-400.css' // Arabic only; the Latin fonts have no Arabic letters
import '@fontsource/ibm-plex-sans-arabic/arabic-500.css'
import './styles.css'
import './lib/theme' // applies the saved theme before the first render

import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { RouterProvider } from '@tanstack/react-router'
import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { meQuery, metaQuery, onboardingQuery } from './lib/api'
import { startLang } from './lib/i18n' // also sets the saved language and its direction on <html>
import { setProduct } from './lib/title'
import { makeRouter } from './router'

const queryClient = new QueryClient({
  defaultOptions: { queries: { retry: false, refetchOnWindowFocus: false } },
})
const router = makeRouter(queryClient)

queryClient
  .ensureQueryData(metaQuery)
  .then((meta) => setProduct(meta.name))
  .catch(() => {})
// What the router asks before it opens a page, and the page itself, download together with
// the texts instead of one after the other.
void queryClient.prefetchQuery(meQuery)
void queryClient.prefetchQuery(onboardingQuery)
for (const match of router.matchRoutes(router.latestLocation)) void router.loadRouteChunk(router.routesById[match.routeId as keyof typeof router.routesById])

void startLang().then(() => createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <QueryClientProvider client={queryClient}>
      <RouterProvider router={router} />
    </QueryClientProvider>
  </StrictMode>,
))

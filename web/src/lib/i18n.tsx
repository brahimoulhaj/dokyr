import { toast } from '@yusufceng1z/ding-react'
import { Fragment, useSyncExternalStore, type ReactNode } from 'react'
import { loadMessages, type Messages } from '../i18n'
import { load } from './load'

// The interface language. Like the theme, the choice lives in localStorage and is applied
// to <html> (lang and dir) before the first render; components read their text with
// useT(), code outside components with tr(). Only the language in use is downloaded.
// Neither may be called before the first download, which main.tsx waits for.

export type Lang = 'en' | 'fr' | 'ar' | 'es'

export const languages: { code: Lang; name: string; english: string; dir: 'ltr' | 'rtl' }[] = [
  { code: 'en', name: 'English', english: 'English', dir: 'ltr' },
  { code: 'fr', name: 'Français', english: 'French', dir: 'ltr' },
  { code: 'ar', name: 'العربية', english: 'Arabic', dir: 'rtl' },
  { code: 'es', name: 'Español', english: 'Spanish', dir: 'ltr' },
]

const byCode = (code: string | null | undefined) => languages.find((l) => l.code === code)

function apply(lang: Lang) {
  const root = document.documentElement
  root.lang = lang
  root.dir = byCode(lang)!.dir
  // The server writes its own messages (API errors, deployment logs) in this language
  // too. A cookie, since a log stream or a WebSocket cannot carry a header.
  try {
    document.cookie = `lang=${lang}; path=/; max-age=31536000; samesite=lax`
  } catch { /* cookies blocked: the server answers in English */ }
}

// No stored choice: the browser's first language that is supported, else English.
function initial(): Lang {
  let stored: string | null = null
  try {
    stored = localStorage.getItem('lang')
  } catch {
    // storage blocked
  }
  if (byCode(stored)) return stored as Lang
  for (const tag of navigator.languages ?? []) {
    const l = byCode(tag.toLowerCase().split('-')[0])
    if (l) return l.code
  }
  return 'en'
}

let current = initial()
apply(current)
const listeners = new Set<() => void>()

const loaded: Partial<Record<Lang, Messages>> = {}
let wantedLang = current

async function fetchTexts(lang: Lang) {
  loaded[lang] ??= await load(() => loadMessages(lang))
}

/** Downloads the texts of the saved language, before the first render. */
export async function startLang(): Promise<void> {
  while (!loaded[current]) {
    await fetchTexts(current).catch(() => new Promise((again) => setTimeout(again, 2_000)))
  }
}

/** Switches the language once its texts are here; without them nothing changes. */
export async function setLang(lang: Lang): Promise<void> {
  if (!byCode(lang)) return
  wantedLang = lang
  try {
    await fetchTexts(lang)
  } catch (e) {
    toast.error((e as Error).message)
    return
  }
  if (lang !== wantedLang || lang === current) return // another choice came after this one
  current = lang
  apply(lang)
  try {
    localStorage.setItem('lang', lang)
  } catch {
    // the choice lasts until reload
  }
  listeners.forEach((l) => l())
}

const subscribe = (l: () => void) => {
  listeners.add(l)
  return () => listeners.delete(l)
}

export function useLang(): Lang {
  return useSyncExternalStore(subscribe, () => current)
}

/** The texts in the current language. The component re-renders when the language changes. */
export function useT(): Messages {
  return loaded[useLang()]!
}

/** The texts in the current language, for code that is not a component. */
export function tr(): Messages {
  return loaded[current]!
}

/** The current language as a BCP 47 tag, for Intl formatters. */
export function locale(): string {
  return current
}

/**
 * Renders a text that contains markup, so a sentence is translated whole instead of in
 * pieces. "<a>Open settings</a> to change it" with tags={{ a: (c) => <Link>{c}</Link> }}
 * puts the link where each language wants it. "<x/>" marks a value with no text of its own.
 * Tags do not nest.
 */
export function rich(text: string, tags: Record<string, (children: string) => ReactNode>): ReactNode {
  const out: ReactNode[] = []
  const re = /<(\w+)>(.*?)<\/\1>|<(\w+)\/>/gs
  let last = 0
  let m: RegExpExecArray | null
  while ((m = re.exec(text))) {
    if (m.index > last) out.push(text.slice(last, m.index))
    const name = m[1] ?? m[3]
    const render = tags[name]
    out.push(<Fragment key={m.index}>{render ? render(m[2] ?? '') : (m[2] ?? '')}</Fragment>)
    last = m.index + m[0].length
  }
  if (last < text.length) out.push(text.slice(last))
  return out
}

import { useEffect } from 'react'

// The browser tab says which page it holds, then the product: "Logs · web · Dokyr". The
// product name comes from the server; nothing in this app hard-codes it.
let product = ''
let page = ''

const show = () => { document.title = [page, product].filter(Boolean).join(' · ') || document.title }

export function setProduct(name: string) {
  product = name
  show()
}

/** Names the browser tab after the page, most specific part first, while it is open. */
export function usePageTitle(...parts: (string | false | null | undefined)[]) {
  const title = parts.filter(Boolean).join(' · ')
  useEffect(() => {
    if (!title) return
    page = title
    show()
    return () => { page = ''; show() }
  }, [title])
}

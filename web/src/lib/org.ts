// The organisation the web app acts in. The server reads it from a cookie, so that what a
// page opens by URL (event streams, terminals, Adminer, downloads) acts there too.

/** Switches to another organisation and starts the app again inside it. */
export function switchOrg(slug: string, orgID: string) {
  const secure = location.protocol === 'https:' ? '; Secure' : ''
  document.cookie = `${slug}_org=${encodeURIComponent(orgID)}; Path=/; Max-Age=31536000; SameSite=Lax${secure}`
  location.assign('/')
}

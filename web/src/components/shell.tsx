import { useQuery, useQueryClient, useSuspenseQuery } from '@tanstack/react-query'
import { Link, Outlet, useLocation } from '@tanstack/react-router'
import { lazy, Suspense, useEffect, useRef, useState } from 'react'
import { Dialog } from '@base-ui/react/dialog'
import { List, TerminalWindow } from '@phosphor-icons/react'
import { passkeysSupported, unlockHostWithPasskey } from '../lib/passkeys'
import { api, hostTerminalQuery, meQuery, metaQuery, updatesQuery, type Me } from '../lib/api'
import { switchOrg } from '../lib/org'
import { PasswordConfirmDialog } from './password-confirm-dialog'
import { useLogout } from '../lib/logout'
import { useT } from '../lib/i18n'
import { load } from '../lib/load'
import { useTheme } from '../lib/theme'
import { LanguagePicker } from './langpicker'
import { ThemePicker } from './themepicker'
import { DeployToasts } from './deploy-toasts'
import { QueueMenu } from './queue-menu'
import { UpdateCheck } from './update-check'
import { WhatsNew } from './whats-new'
import { Badge, cx } from './ui'
import { useDatabaseOperations } from '../lib/database-operations'
import { useAgentOperations } from '../lib/agents'
import { useMailOperation } from './mail-operation'
import { useCan } from '../lib/roles'
import { CommandPalette } from './command-palette'
import { useLiveChanges } from '../lib/live'
import { Sidebar } from './sidebar'

const HostTerminalDock = lazy(() => load(() => import('./host-terminal')))

// The page itself never scrolls: the navbar and the sidebar stay put and only <main> scrolls.
export function Shell() {
  const { data: meta } = useSuspenseQuery(metaQuery)
  const { data: me } = useSuspenseQuery(meQuery)
  const updates = useQuery(updatesQuery)
  const databaseOperations = useDatabaseOperations()
  const agentOperations = useAgentOperations()
  useLiveChanges()
  const main = useRef<HTMLElement>(null)
  const { pathname } = useLocation()
  const [picking, setPicking] = useState(false)
  const [menu, setMenu] = useState(false) // the main menu, on a phone
  // 'hidden' keeps the shells running under a collapsed dock.
  const [terminal, setTerminal] = useState<'closed' | 'open' | 'hidden'>('closed')
  const t = useT()
  const qc = useQueryClient()
  const can = useCan()
  const mayOpen = can.admin
  const mailOperation = useMailOperation(can.mailOperations)
  const hostTerminal = useQuery({ ...hostTerminalQuery, enabled: mayOpen })
  const canTerminal = mayOpen && hostTerminal.data?.enabled !== false
  // What waits for the password: the host terminal asks for it again before a shell opens.
  const [unlock, setUnlock] = useState<{ run: () => void; user: string; passkey: boolean } | null>(null)
  async function guard(run: () => void) {
    try {
      const now = await qc.fetchQuery({ ...hostTerminalQuery, staleTime: 0 })
      if (!now.enabled) return
      if (!now.unlocked) { setUnlock({ run, user: now.user || 'root', passkey: now.passkey && passkeysSupported() }); return }
    } catch { /* the terminal reports what is wrong */ }
    run()
  }
  const openTerminal = () => (terminal === 'closed' ? guard(() => setTerminal('open')) : setTerminal('open'))
  useEffect(() => {
    if (!canTerminal) setTerminal('closed')
  }, [canTerminal])

  // The router restores window scroll, which no longer moves; a new page starts at the top.
  useEffect(() => {
    main.current?.scrollTo(0, 0)
  }, [pathname])

  const brand = (
    <>
      <Link to="/" className="font-pixel text-lg text-accent">
        {meta.name}
      </Link>
      <div className="flex items-center gap-1">
        {updates.data?.available ? (
          <Link to="/settings" title={t.shell.updateAvailable(updates.data.latest ?? '')}>
            <Badge tone="warn">{t.shell.update}</Badge>
          </Link>
        ) : (
          <span className="text-xs text-muted">{meta.version}</span>
        )}
        <UpdateCheck updates={updates.data} />
      </div>
    </>
  )

  return (
    <div className="flex h-full flex-col">
      <a href="#content" onClick={(e) => { e.preventDefault(); main.current?.focus() }}
        className="sr-only focus:not-sr-only focus:fixed focus:start-2 focus:top-2 focus:z-50 focus:border focus:border-accent focus:bg-surface focus:px-4 focus:py-2 focus:text-sm">
        {t.shell.skip}
      </a>
      <header className="flex h-12 shrink-0 items-center justify-between border-b border-line bg-surface">
        <div className="flex items-center gap-1 ps-2 md:hidden">
          <Dialog.Root open={menu} onOpenChange={setMenu}>
            <Dialog.Trigger aria-label={t.shell.menu} className="flex size-9 items-center justify-center text-fg">
              <List size={20} aria-hidden />
            </Dialog.Trigger>
            <Dialog.Portal>
              <Dialog.Backdrop className="fixed inset-0 z-40 bg-bg/70 transition-opacity duration-200 data-[ending-style]:opacity-0 data-[starting-style]:opacity-0 motion-reduce:transition-none" />
              <Dialog.Popup
                // Following any link of the menu closes it, to the open page too.
                onClick={(e) => { if ((e.target as Element).closest('a')) setMenu(false) }}
                className={cx(
                  'fixed inset-y-0 start-0 z-50 flex w-72 max-w-[85vw] flex-col border-e border-line bg-surface shadow-2xl outline-none',
                  'transition-transform duration-200 ease-out motion-reduce:transition-none',
                  'data-[starting-style]:-translate-x-full data-[ending-style]:-translate-x-full',
                  'rtl:data-[starting-style]:translate-x-full rtl:data-[ending-style]:translate-x-full',
                )}
              >
                <Dialog.Title className="sr-only">{t.shell.menu}</Dialog.Title>
                <div className="flex h-12 shrink-0 items-center justify-between gap-3 border-b border-line ps-4 pe-2">
                  <div className="flex min-w-0 items-center gap-3">{brand}</div>
                  <Dialog.Close aria-label={t.common.close} className="flex size-9 shrink-0 items-center justify-center text-muted hover:text-fg">×</Dialog.Close>
                </div>
                <div className="min-h-0 flex-1 overflow-y-auto overscroll-contain pb-6"><Sidebar /></div>
              </Dialog.Popup>
            </Dialog.Portal>
          </Dialog.Root>
          <Link to="/" className="font-pixel text-lg text-accent">{meta.name}</Link>
        </div>
        <div className="hidden h-full w-64 shrink-0 items-center justify-between gap-3 border-e border-line px-4 md:flex">{brand}</div>
        <div className="flex min-w-0 flex-1 items-center justify-end gap-2 px-2 sm:justify-between sm:px-4">
          <CommandPalette onOpenTerminal={canTerminal ? openTerminal : undefined} />
          <div className="flex shrink-0 items-center gap-1 sm:gap-2">
            <button
              type="button"
              onClick={() => setPicking(true)}
              aria-label={t.shell.chooseTheme}
              title={t.shell.theme}
              className="hidden size-8 items-center justify-center border border-transparent text-muted hover:border-line hover:text-fg sm:flex"
            >
              <PaletteIcon />
            </button>
            <WhatsNew version={meta.version} />
            {canTerminal && (
              <button
                type="button"
                onClick={() => (terminal === 'open' ? setTerminal('hidden') : openTerminal())}
                aria-label={t.shell.hostTerminal}
                aria-pressed={terminal === 'open'}
                title={t.shell.hostTerminal}
                className={cx(
                  'relative flex size-8 items-center justify-center border hover:border-line hover:text-fg',
                  terminal === 'open' ? 'border-line text-fg' : 'border-transparent text-muted',
                )}
              >
                <TerminalWindow size={16} aria-hidden />
                {terminal !== 'closed' && <span aria-hidden className="absolute end-1 top-1 size-1.5 rounded-full bg-accent" />}
              </button>
            )}
            <QueueMenu databaseOperations={databaseOperations.operations} agentOperations={agentOperations.operations} />
            <LanguagePicker />
            {me && <UserMenu user={me} onPickTheme={() => setPicking(true)} />}
          </div>
        </div>
      </header>

      <div className="flex min-h-0 flex-1">
        <aside className="hidden w-64 shrink-0 overflow-y-auto border-e border-line bg-surface md:block">
          <Sidebar />
        </aside>
        <div className="flex min-h-0 min-w-0 flex-1 flex-col">
          <main ref={main} id="content" tabIndex={-1} className="min-h-0 min-w-0 flex-1 overflow-y-auto p-4 outline-none md:p-6">
            <Outlet />
          </main>
          {terminal !== 'closed' && (
            <Suspense fallback={null}>
              <HostTerminalDock hidden={terminal === 'hidden'} guard={guard} onHide={() => setTerminal('hidden')} onClose={() => setTerminal('closed')} />
            </Suspense>
          )}
        </div>
      </div>
      <DeployToasts databaseOperations={databaseOperations.operations} onDismissDatabase={databaseOperations.dismiss}
        agentOperations={agentOperations.operations} onDismissAgent={agentOperations.dismiss}
        mailOperation={mailOperation.operation} onDismissMail={mailOperation.dismiss} />
      {unlock && (
        <PasswordConfirmDialog
          action={{
            title: t.shell.hostTerminal,
            confirm: t.shell.openTerminal,
            detail: t.shell.hostTerminalAs(unlock.user),
            onConfirm: (password) => api('/host/terminal/unlock', { method: 'POST', body: { password } }),
            onPasskey: unlock.passkey ? unlockHostWithPasskey : undefined,
          }}
          onClose={() => setUnlock(null)}
          onComplete={() => { unlock.run(); setUnlock(null) }}
        />
      )}
      {picking && <ThemePicker brand={meta.name} onClose={() => setPicking(false)} />}
    </div>
  )
}

function PaletteIcon() {
  return (
    <svg viewBox="0 0 16 16" className="size-4" fill="currentColor" aria-hidden>
      <path d="M8 1.5a6.5 6.5 0 0 0 0 13c.9 0 1.4-.6 1.4-1.3 0-.4-.2-.7-.4-1-.2-.2-.3-.5-.3-.8 0-.7.6-1.2 1.3-1.2h1.5a3 3 0 0 0 3-3C14.5 4 11.6 1.5 8 1.5Zm-3.5 7a1 1 0 1 1 0-2 1 1 0 0 1 0 2Zm1.5-3a1 1 0 1 1 0-2 1 1 0 0 1 0 2Zm4 0a1 1 0 1 1 0-2 1 1 0 0 1 0 2Zm2 3a1 1 0 1 1 0-2 1 1 0 0 1 0 2Z" />
    </svg>
  )
}

function UserMenu({ user, onPickTheme }: { user: Me; onPickTheme: () => void }) {
  const { data: meta } = useSuspenseQuery(metaQuery)
  const [open, setOpen] = useState(false)
  const theme = useTheme()
  const t = useT()
  const root = useRef<HTMLDivElement>(null)
  const logout = useLogout()

  // Close on a click outside or on Escape.
  useEffect(() => {
    if (!open) return
    const onDown = (e: PointerEvent) => {
      if (!root.current?.contains(e.target as Node)) setOpen(false)
    }
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setOpen(false)
    }
    document.addEventListener('pointerdown', onDown)
    document.addEventListener('keydown', onKey)
    return () => {
      document.removeEventListener('pointerdown', onDown)
      document.removeEventListener('keydown', onKey)
    }
  }, [open])

  const initial = user.email.charAt(0).toUpperCase() || '?'

  return (
    <div ref={root} className="relative">
      <button
        type="button"
        onClick={() => setOpen((o) => !o)}
        aria-haspopup="menu"
        aria-expanded={open}
        aria-label={t.shell.accountMenu}
        title={user.email}
        className={cx(
          'flex size-8 items-center justify-center border bg-raised font-pixel text-sm text-accent',
          open ? 'border-accent' : 'border-line hover:border-line-strong',
        )}
      >
        {initial}
      </button>
      {open && (
        <div role="menu" className="absolute top-full end-0 z-20 mt-2 w-64 border border-line bg-surface shadow-lg">
          <div className="border-b border-line px-4 py-3">
            <p dir="ltr" className="truncate text-start text-sm" title={user.email}>
              {user.email}
            </p>
            <p className="text-xs text-muted">
              {t.users.roles[user.role] ?? user.role}
              {user.orgs.length > 1 && <> · {user.org.name}</>}
            </p>
          </div>
          {user.orgs.length > 1 && (
            <div className="border-b border-line p-1">
              <p className="px-3 pt-1 pb-0.5 text-xs text-muted">{t.shell.organisations}</p>
              {user.orgs.map((o) => (
                <button
                  key={o.id}
                  type="button"
                  role="menuitemradio"
                  aria-checked={o.id === user.org.id}
                  disabled={o.id === user.org.id}
                  onClick={() => switchOrg(meta.slug, o.id)}
                  className="flex w-full items-center justify-between gap-3 px-3 py-1.5 text-start text-sm text-muted hover:bg-raised hover:text-fg disabled:text-fg disabled:hover:bg-transparent"
                >
                  <span className="truncate">{o.name}</span>
                  <span className="shrink-0 text-xs">{o.id === user.org.id ? '●' : o.status === 'suspended' ? t.shell.suspended : ''}</span>
                </button>
              ))}
            </div>
          )}
          <div className="p-1">
            <button
              type="button"
              role="menuitem"
              onClick={() => {
                setOpen(false)
                onPickTheme()
              }}
              className="flex w-full items-center justify-between px-3 py-1.5 text-start text-sm text-muted hover:bg-raised hover:text-fg"
            >
              {t.shell.theme}
              <span className="text-xs">{theme.name}</span>
            </button>
            <Link
              to="/settings"
              role="menuitem"
              onClick={() => setOpen(false)}
              className="block px-3 py-1.5 text-sm text-muted hover:bg-raised hover:text-fg"
            >
              {t.common.settings}
            </Link>
            <button
              type="button"
              role="menuitem"
              onClick={() => logout.mutate()}
              disabled={logout.isPending}
              className="block w-full px-3 py-1.5 text-start text-sm text-muted hover:bg-raised hover:text-danger disabled:opacity-50"
            >
              {logout.isPending ? t.shell.signingOut : t.shell.signOut}
            </button>
            {logout.error && <p role="alert" className="px-3 py-1.5 text-xs text-danger">{logout.error.message}</p>}
          </div>
        </div>
      )}
    </div>
  )
}

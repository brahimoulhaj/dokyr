import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState, type FormEvent } from 'react'
import { ActionsMenu } from '../components/actions-menu'
import { ConfirmModal } from '../components/confirm-dialog'
import { PasswordConfirmDialog } from '../components/password-confirm-dialog'
import { Sheet, SheetActions } from '../components/sheet'
import { Badge, Button, CheckOption, cx, ErrorNote, Field, Panel, QueryState } from '../components/ui'
import { api, inviteMailQuery, invitesQuery, meQuery, projectsQuery, usersQuery, type Invite, type ProjectAccess, type Role, type User } from '../lib/api'
import { dateTime, timeAgo } from '../lib/format'
import { rich, useT } from '../lib/i18n'

type MemberRole = Exclude<Role, 'owner'>
const memberRoles: MemberRole[] = ['viewer', 'maintainer', 'admin']
/** Admins see every project; the choice of projects is for the other two. */
const limitable = (role: Role) => role === 'viewer' || role === 'maintainer'

/** What the forms edit: a role and the projects it covers. */
type Access = { role: MemberRole } & ProjectAccess
const complete = (a: Access) => !limitable(a.role) || a.all_projects || a.project_ids.length > 0
/** The part of a request that says it. */
const accessBody = (a: Access) => (limitable(a.role) && !a.all_projects ? { role: a.role, all_projects: false, project_ids: a.project_ids } : { role: a.role, all_projects: true })

/** The people who can sign in, their roles, and the invites not accepted yet. Owners only. */
export function UsersSettings() {
  const t = useT()
  const users = useQuery(usersQuery)
  const invites = useQuery(invitesQuery)
  const { data: me } = useQuery(meQuery)
  const [inviting, setInviting] = useState(false)
  // A link just made by "New link" on a pending invite; the sheet shows it.
  const [renewed, setRenewed] = useState<Invite | null>(null)
  const open = inviting || renewed !== null
  const close = () => {
    setInviting(false)
    setRenewed(null)
  }

  return (
    <>
      <Panel title={t.users.title} actions={<Button type="button" className="h-8 px-3 text-xs" onClick={() => setInviting(true)}>{t.users.invite}</Button>}>
        {!users.data && (
          <div className="p-4">
            <QueryState loading={users.isPending} error={users.error} what={t.users.what} />
          </div>
        )}
        {users.data && (
          <ul className="divide-y divide-line">
            {users.data.map((user) => (
              <UserRow key={user.id} user={user} self={user.id === me?.id} original={!!me?.original_owner} />
            ))}
          </ul>
        )}
      </Panel>
      {invites.error && <ErrorNote>{invites.error.message}</ErrorNote>}
      {invites.data && invites.data.length > 0 && (
        <Panel title={t.users.pending}>
          <ul className="divide-y divide-line">
            {invites.data.map((invite) => (
              <InviteRow key={invite.id} invite={invite} onRenewed={setRenewed} />
            ))}
          </ul>
        </Panel>
      )}
      <Sheet open={open} onOpenChange={(o) => !o && close()} title={renewed ? t.users.linkTitle : t.users.inviteTitle}>
        {open && <InviteForm created={renewed} onDone={close} />}
      </Sheet>
    </>
  )
}

/** The projects a limited member sees, by name; nothing for one who sees them all. */
function SeenProjects({ all_projects, project_ids }: ProjectAccess) {
  const t = useT().users
  const projects = useQuery(projectsQuery).data
  if (all_projects || !projects) return null
  const names = projects.filter((p) => project_ids.includes(p.id)).map((p) => p.name)
  if (names.length === 0) return <span className="text-warn">{t.noAccess}</span>
  const shown = names.slice(0, 3).join(', ')
  return <span title={names.join(', ')}>{t.seesProjects(names.length > 3 ? t.moreProjects(shown, names.length - 3) : shown)}</span>
}

/** original: the signed-in user is the original owner, who alone can hand the panel over. */
function UserRow({ user, self, original }: { user: User; self: boolean; original: boolean }) {
  const queryClient = useQueryClient()
  const t = useT()
  const [removing, setRemoving] = useState(false)
  const [editing, setEditing] = useState(false)
  // The two ways to make this user an owner: beside the caller, or in their place.
  const [asking, setAsking] = useState<'make-owner' | 'transfer' | null>(null)
  const done = () => queryClient.invalidateQueries({ queryKey: usersQuery.queryKey })
  const remove = useMutation({ mutationFn: () => api<void>(`/users/${user.id}`, { method: 'DELETE' }), onSuccess: done })
  const owner = user.role === 'owner'

  return (
    <li className="flex flex-wrap items-center justify-between gap-x-6 gap-y-2 px-4 py-3">
      <div className="min-w-0">
        <p className="flex flex-wrap items-center gap-2 text-sm">
          <span dir="ltr" className="truncate">{user.email}</span>
          <Badge tone={owner ? 'accent' : 'muted'}>{t.users.roles[user.role] ?? user.role}</Badge>
          {user.original_owner && <span title={t.users.originalOwnerHint}><Badge tone="muted">{t.users.originalOwner}</Badge></span>}
          {self && <span className="text-xs text-muted">{t.users.you}</span>}
        </p>
        <p className="flex flex-wrap gap-x-3 text-xs text-muted">
          <span title={dateTime(user.created_at)}>{t.users.joined(timeAgo(user.created_at))}</span>
          <SeenProjects all_projects={user.all_projects} project_ids={user.project_ids} />
        </p>
        {remove.error && <p className="text-xs text-danger">{remove.error.message}</p>}
      </div>
      {!self && !user.original_owner && (
        <ActionsMenu
          label={t.users.actions}
          ariaLabel={`${t.users.actions}: ${user.email}`}
          disabled={remove.isPending}
          items={[
            { label: t.users.access, onSelect: () => setEditing(true) },
            ...(owner ? [] : [{ label: t.users.makeOwner, onSelect: () => setAsking('make-owner') }]),
            ...(original ? [{ label: t.users.handOver, danger: true, onSelect: () => setAsking('transfer') }] : []),
            { label: t.users.remove, danger: true, onSelect: () => setRemoving(true) },
          ]}
        />
      )}
      <Sheet open={editing} onOpenChange={setEditing} title={t.users.accessTitle} description={<span dir="ltr">{user.email}</span>}>
        {editing && <AccessForm user={user} onDone={() => setEditing(false)} />}
      </Sheet>
      <ConfirmModal open={removing} onOpenChange={setRemoving} title={t.users.removeTitle} message={t.users.removeMessage(user.email)} confirm={t.users.yesRemove} onConfirm={() => remove.mutate()} />
      {asking && (
        <PasswordConfirmDialog
          action={{
            ...(asking === 'transfer'
              ? { title: t.users.handOverTitle, confirm: t.users.handOverConfirm, detail: t.users.handOverDetail(user.email) }
              : { title: t.users.makeOwnerTitle, confirm: t.users.makeOwnerConfirm, detail: t.users.makeOwnerDetail(user.email) }),
            tone: 'danger',
            onConfirm: (password) => api<User>(`/users/${user.id}/${asking}`, { method: 'POST', body: { password } }),
          }}
          onClose={() => setAsking(null)}
          onComplete={() => {
            setAsking(null)
            // Once handed over, this account is an admin: what it may see changes.
            void queryClient.invalidateQueries({ queryKey: meQuery.queryKey })
            void done()
          }}
        />
      )}
    </li>
  )
}

function AccessForm({ user, onDone }: { user: User; onDone: () => void }) {
  const queryClient = useQueryClient()
  const t = useT()
  const [access, setAccess] = useState<Access>({
    // An owner who stops being one stays the closest to it, unless another role is chosen.
    role: user.role === 'owner' ? 'admin' : user.role, all_projects: user.all_projects, project_ids: user.project_ids,
  })
  const save = useMutation({
    mutationFn: () => api<User>(`/users/${user.id}`, { method: 'PATCH', body: accessBody(access) }),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: usersQuery.queryKey })
      onDone()
    },
  })
  return (
    <form onSubmit={(e) => { e.preventDefault(); save.mutate() }} className="space-y-4 p-5">
      <AccessFields value={access} onChange={setAccess} />
      {save.error && <ErrorNote>{save.error.message}</ErrorNote>}
      <SheetActions>
        <Button type="submit" disabled={!complete(access) || save.isPending}>{save.isPending ? t.common.saving : t.common.save}</Button>
        <Button type="button" variant="ghost" onClick={onDone}>{t.common.cancel}</Button>
      </SheetActions>
    </form>
  )
}

/** One choice of a list, as a card with its explanation. */
function Choice({ name, checked, onChange, label, hint }: { name: string; checked: boolean; onChange: () => void; label: string; hint: string }) {
  return (
    <label className={cx('flex cursor-pointer gap-3 border p-3', checked ? 'border-accent' : 'border-line hover:border-line-strong')}>
      <input type="radio" name={name} checked={checked} onChange={onChange} className="mt-0.5 accent-(--color-accent)" />
      <span className="min-w-0">
        <span className="block text-sm">{label}</span>
        <span className="mt-0.5 block text-xs text-muted">{hint}</span>
      </span>
    </label>
  )
}

/** The role, then the projects it covers when the role leaves the choice. */
function AccessFields({ value, onChange }: { value: Access; onChange: (a: Access) => void }) {
  const t = useT().users
  const projects = useQuery(projectsQuery)
  const list = [...(projects.data ?? [])].sort((a, b) => a.name.localeCompare(b.name, undefined, { sensitivity: 'base' }))
  const toggle = (id: string, on: boolean) => onChange({ ...value, project_ids: on ? [...value.project_ids, id] : value.project_ids.filter((x) => x !== id) })
  return (
    <>
      <fieldset className="space-y-2">
        <legend className="mb-1.5 text-xs text-muted">{t.role}</legend>
        {memberRoles.map((r) => (
          <Choice key={r} name="member-role" checked={value.role === r} onChange={() => onChange({ ...value, role: r })} label={t.roles[r]} hint={t.roleHints[r]} />
        ))}
      </fieldset>
      {!limitable(value.role) ? <p className="text-xs text-muted">{t.everyProject}</p> : (
        <fieldset className="space-y-2">
          <legend className="mb-1.5 text-xs text-muted">{t.projects}</legend>
          <Choice name="member-projects" checked={value.all_projects} onChange={() => onChange({ ...value, all_projects: true })} label={t.allProjects} hint={t.allProjectsHint} />
          <Choice name="member-projects" checked={!value.all_projects} onChange={() => onChange({ ...value, all_projects: false })} label={t.someProjects} hint={t.someProjectsHint} />
          {!value.all_projects && (
            <div role="group" aria-label={t.chooseProjects} className="max-h-64 overflow-y-auto border border-line">
              <QueryState loading={projects.isPending} error={projects.error} what={t.projects} />
              {projects.data && list.length === 0 && <p className="p-3 text-xs text-muted">{t.noProjects}</p>}
              {list.map((p) => (
                <label key={p.id} className="flex cursor-pointer items-center gap-3 px-3 py-2 text-sm hover:bg-raised">
                  <input type="checkbox" className="accent-(--color-accent)" checked={value.project_ids.includes(p.id)} onChange={(e) => toggle(p.id, e.target.checked)} />
                  <span className="min-w-0 truncate">{p.name}</span>
                </label>
              ))}
            </div>
          )}
        </fieldset>
      )}
    </>
  )
}

function InviteRow({ invite, onRenewed }: { invite: Invite; onRenewed: (i: Invite) => void }) {
  const queryClient = useQueryClient()
  const t = useT()
  const [revoking, setRevoking] = useState(false)
  const done = () => queryClient.invalidateQueries({ queryKey: invitesQuery.queryKey })
  // Inviting the same email again replaces the invite, so the old link stops working.
  const renew = useMutation({
    mutationFn: () => api<Invite>('/invites', { method: 'POST', body: { email: invite.email, role: invite.role, all_projects: invite.all_projects, project_ids: invite.project_ids } }),
    onSuccess: (i) => {
      done()
      onRenewed(i)
    },
  })
  const revoke = useMutation({ mutationFn: () => api<void>(`/invites/${invite.id}`, { method: 'DELETE' }), onSuccess: done })
  const error = renew.error ?? revoke.error

  return (
    <li className="flex flex-wrap items-center justify-between gap-x-6 gap-y-2 px-4 py-3">
      <div className="min-w-0">
        <p className="flex flex-wrap items-center gap-2 text-sm">
          <span dir="ltr" className="truncate">{invite.email}</span>
          <Badge tone="muted">{t.users.roles[invite.role] ?? invite.role}</Badge>
          {invite.expired && <Badge tone="warn">{t.users.expired}</Badge>}
        </p>
        <p className="flex flex-wrap gap-x-3 text-xs text-muted">
          {!invite.expired && <span>{t.users.expires(dateTime(invite.expires_at))}</span>}
          <SeenProjects all_projects={invite.all_projects} project_ids={invite.project_ids} />
        </p>
        {error && <p className="text-xs text-danger">{error.message}</p>}
      </div>
      <ActionsMenu
        label={t.users.actions}
        ariaLabel={`${t.users.actions}: ${invite.email}`}
        disabled={renew.isPending || revoke.isPending}
        items={[
          { label: t.users.newLink, onSelect: () => renew.mutate() },
          { label: t.users.revoke, danger: true, onSelect: () => setRevoking(true) },
        ]}
      />
      <ConfirmModal open={revoking} onOpenChange={setRevoking} title={t.users.revokeTitle} message={t.users.revokeMessage(invite.email)} confirm={t.users.yesRevoke} onConfirm={() => revoke.mutate()} />
    </li>
  )
}

/** The invite sheet: the form, then the link it made. `created` skips straight to a link. */
function InviteForm({ created, onDone }: { created: Invite | null; onDone: () => void }) {
  const queryClient = useQueryClient()
  const t = useT()
  const [email, setEmail] = useState('')
  const [access, setAccess] = useState<Access>({ role: 'maintainer', all_projects: true, project_ids: [] })
  const [send, setSend] = useState(false)
  const mail = useQuery(inviteMailQuery).data
  const create = useMutation({
    mutationFn: () => api<Invite>('/invites', { method: 'POST', body: { email, ...accessBody(access), send: send && !!mail?.available } }),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: invitesQuery.queryKey }),
  })
  const invite = created ?? create.data
  if (invite) return <InviteLink invite={invite} onDone={onDone} />

  function submit(e: FormEvent) {
    e.preventDefault()
    create.mutate()
  }

  return (
    <form onSubmit={submit} className="space-y-4 p-5">
      <Field label={t.common.email} name="invite-email" type="email" dir="ltr" required autoFocus autoComplete="off" value={email} onChange={(e) => setEmail(e.target.value)} />
      <AccessFields value={access} onChange={setAccess} />
      {mail?.available ? (
        <CheckOption checked={send} onChange={setSend} label={t.users.sendEmail} hint={t.users.sendEmailHint(mail.channel)} />
      ) : mail && (
        <p className="text-xs text-muted">{t.users.sendEmailUnavailable}</p>
      )}
      {create.error && <ErrorNote>{create.error.message}</ErrorNote>}
      <SheetActions>
        <Button type="submit" disabled={!email.trim() || !complete(access) || create.isPending}>
          {create.isPending ? t.common.creating : t.users.createInvite}
        </Button>
        <Button type="button" variant="ghost" onClick={onDone}>
          {t.common.cancel}
        </Button>
      </SheetActions>
    </form>
  )
}

function InviteLink({ invite, onDone }: { invite: Invite; onDone: () => void }) {
  const t = useT()
  const [copied, setCopied] = useState(false)
  const link = `${location.origin}/invite?token=${invite.token ?? ''}`

  async function copy() {
    try {
      await navigator.clipboard.writeText(link)
      setCopied(true)
    } catch {
      setCopied(false)
    }
  }

  return (
    <div className="space-y-4 p-5">
      {invite.emailed && <p className="text-sm">{t.users.emailed(invite.email)}</p>}
      {invite.email_error && <p className="text-sm text-warn">{t.users.emailFailed(invite.email_error)}</p>}
      <p className="text-sm">
        {rich(t.users.linkReady, {
          email: () => <span dir="ltr" className="text-accent">{invite.email}</span>,
          date: () => <span>{dateTime(invite.expires_at)}</span>,
        })}
      </p>
      <textarea
        readOnly
        rows={3}
        value={link}
        aria-label={t.users.linkLabel}
        dir="ltr"
        onFocus={(e) => e.target.select()}
        className="block w-full resize-none border border-accent bg-bg p-3 text-xs break-all text-fg focus:outline-none"
      />
      <SheetActions>
        <Button type="button" onClick={copy}>
          {copied ? t.common.copied : t.common.copy}
        </Button>
        <Button type="button" variant="ghost" onClick={onDone}>
          {t.common.done}
        </Button>
      </SheetActions>
    </div>
  )
}

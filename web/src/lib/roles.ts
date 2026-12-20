import { useQuery } from '@tanstack/react-query'
import { meQuery } from './api'

// What the signed-in user's role allows. The server enforces the same rules; this only
// keeps the interface from offering what would be refused.
export function useCan() {
  const me = useQuery(meQuery).data
  const role = me?.role
  const admin = role === 'owner' || role === 'admin'
  return {
    /** Install or turn off what serves every team, like the mail server: the server's owner. */
    serverOwner: role === 'owner' && !!me?.platform_admin,
    /** Invite and remove users, change roles: the owner. */
    manageUsers: role === 'owner',
    /** The host terminal, the panel's backups, sign-in configuration: owner and admins. */
    admin,
    platformAdmin: admin && !!me?.platform_admin,
    mailOperations: admin && !!me?.platform_admin,
    /** Delete apps, databases, domains and other resources: everyone but maintainers. */
    remove: admin,
  }
}

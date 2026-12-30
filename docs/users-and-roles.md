# Users and roles

Back to the [docs index](README.md).

Settings → Users (owners only) invites people with a one-time link, valid 7 days. Copy the
link and send it yourself; the invited person opens it, picks a password and is signed in.

| | Owner | Admin | Maintainer | Viewer |
|---|---|---|---|---|
| See apps, databases, domains, logs, metrics and backups | yes | yes | yes | yes |
| Create, deploy and configure apps, databases, routes | yes | yes | yes | no |
| Open an app's terminal, read variables and database passwords | yes | yes | yes | no |
| Delete apps, databases, routes, projects, backups and other resources | yes | yes | no | no |
| Make a database [accessible from all projects](databases.md#access-from-all-projects) | yes | yes | no | no |
| Host terminal, cron jobs, panel backups, GitHub sign-in configuration | yes | yes | no | no |
| Invite and remove users, change roles, choose their projects | yes | no | no | no |
| Can be limited to some projects | no | no | yes | yes |

## Several owners

An owner can make other members owners: **Make owner…** in a member's actions asks for the
password, then both are owners. The new owner can do everything the first one can, except
change or remove the **original owner**: the account that set up the panel. The list shows
who that is.

- Owners can change and remove each other, but not the original owner.
- Nobody changes their own role or removes themselves: another owner does it.
- Only the original owner sees **Hand over the panel…**. That member becomes the original
  owner and the former one an admin. Only the new original owner can hand it back.

Restoring the panel from its backups stays open to every owner. The protection of the
original owner is a rule of the panel, not a wall: owners and admins can open the host
terminal, and whoever is root on the server can change anything, this account included
([Security](security.md)). Make someone an owner only if you would give them the server.

## Viewers

A viewer looks and changes nothing. Buttons that act are hidden and forms are disabled; the
server refuses the request in any case, and refuses by default whatever is added later.

A viewer sees the names of an app's variables but never their values, secret or not. The
terminal, the project's shared variables, database passwords, Adminer and the deploy hook's
address are closed to them. Logs are open: an app that prints a password to its log shows it
to viewers.

A viewer still manages their own account: password, passkeys, sessions, favorites and API
tokens. A token of theirs can only read as well.

## Access to some projects only

Maintainers and viewers see every project unless an owner chooses. In the invite, or later
with **Role and projects…** in the member's actions, pick **Only the projects I choose** and
tick them. Owners and admins always see every project.

A limited member sees these projects, with their apps, databases, domains, backups and
activity. Everything else is absent from their lists and search, and answers "not found" by
address.

- A maintainer works as usual inside these projects, but cannot create a project, nor add or
  change what the whole team shares: registries, Git connections, S3 connections, AI agents,
  build limits. They can use the existing ones in an app.
- AI agents, mailboxes, the built-in storage and registry, and the containers list are closed
  to limited members: they belong to no project.
- A hostname, volume or named network that another project uses is refused, without saying
  which project it is.
- A project created later is not added by itself. When their last project is deleted, they
  see an empty panel until an owner gives them another.
- Databases [accessible from all projects](databases.md#access-from-all-projects) can be
  connected to their apps, though they cannot open the database's own page.

## Invites and changes

An invite is a link that works once and expires. The owner who made it passes it on, or ticks **Send
the link by email**: the panel then mails it to the invited address through the mail
server of the first email notification channel (Settings → Notifications). This needs
that channel and the panel opened on its own HTTPS domain, so the link in the mail is
one the panel answers on. If the mail fails the invite stands and the link is still
shown.

A change of role or projects applies to the next request. A terminal or a log that is
already open keeps running until it is closed. Removing a user ends their sessions, API
tokens and connected AI applications, and what they created stays. An API token, and an AI
agent connected over [MCP](mcp.md), carries the role and the projects of its user.

A maintainer cannot reach the
host through an app either: mounting a host path and choosing a Buildpacks builder image
need an admin (a maintainer keeps what an admin set). Inside an app the roles are no
sandbox: a maintainer can open the container's terminal and read its variables.

## Host terminal confirmation

The host terminal asks for the password again before a shell opens (valid 15 minutes for
that browser session). An account with a passkey registered on the panel's domain can
confirm with it instead: the dialog offers **Use a passkey instead**, and the challenge is
for that user's own passkeys, with user verification. Settings → Security chooses the user
the terminal opens as (root by default), switches it off for everyone, and sets after how
many minutes without input a shell is closed (30 by default, 0 for never, 480 at most);
what a shell prints does not count as activity, so a `tail -f` left open still closes.

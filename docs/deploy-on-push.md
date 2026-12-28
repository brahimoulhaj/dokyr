# Deploy on push

A Git app deploys when its branch is pushed. This is on for a new app, with nothing to set
up: the panel follows the branch itself. A webhook makes it immediate. However the panel
learns of a push the same rules apply, and a commit seen twice is deployed once.

## Following the branch

Every minute the panel asks the repository which commit the branch is on, with the app's own
Git connection, and deploys when it moved. It works for a public repository, a read-only
GitLab token, a deploy key, and a panel the Git host cannot reach. A branch whose pushes a
GitHub App or a GitLab webhook reports (below) is looked at every ten minutes only, to catch
a delivery that was lost.

**Deploy when <branch> is pushed** in App → Settings → Deploy webhook turns it off. Turned
on again, or after a change of repository or branch, it starts from the commit the branch is
on then: only later pushes deploy.

- An app that is stopped, or that nobody deployed yet, is left alone.
- A commit whose deployment failed is not tried again; the next push is.
- A repository that cannot be read is tried again less and less often, up to every 15
  minutes. The panel's log says why.
- Git apps from before this was added keep it off, except those of a GitHub App with a
  webhook, which already deployed on push. Turn it on for each app that should have it.

## The app's deploy webhook

App → Settings → Deploy webhook gives a secret URL (`/api/hooks/deploy/<token>`), ready on a
new app, to add to the repository on GitHub, GitLab, Gitea or Forgejo, or to call from CI. A push to the
app's branch deploys; other branches, tags and deleted branches are ignored, with the
reason in the answer. An image app takes a `tag` to switch to.

## The GitHub App's own webhook

A GitHub App connection made from Git connections registers its own webhook
(`/api/hooks/github`, push events): GitHub tells the panel about pushes to every repository
the app is installed on, so no webhook is added per repository. Each delivery is checked
against the app's webhook secret (`X-Hub-Signature-256`) before anything is read from it.
The apps of that connection on the pushed repository and branch deploy, unless
**Deploy when <branch> is pushed** is turned off for the app (it is on by default).

A connection made before this (its app was created without a webhook) reports no pushes: the
panel never received a webhook secret for it. Its apps can follow the branch, like any
other. Connect GitHub again to get a connection with the webhook.

## Webhooks the panel makes in GitLab

GitLab has no app that reports every push, so the panel can make the webhooks itself. This is
off until you ask for it: tick **Deploy at once on push** when you connect GitLab, or on an
existing connection with **Change** in Settings → Git connections (admins only). It needs:

- an access token with the `api` scope as well as `read_repository`, and the Maintainer role
  on the projects. That scope can also change your projects: without it, the panel follows
  the branches every minute and needs read access only;
- an address of the panel that GitLab reaches: the panel's domain, or the public URL it was
  installed with, with a valid certificate when it is HTTPS.

The panel then keeps one webhook (push events) in each GitLab project that an app deploys
from through that connection, however many apps share it. It is made shortly after the app
is, follows the panel when its domain changes, and is removed when no app needs it any more:
the last one was deleted, moved to another repository, or had **Deploy when <branch> is
pushed** turned off. Turning the option off or removing the connection removes them all; when
GitLab does not answer then, delete the webhook named after the panel in the project's
settings. The panel refuses what it still sends.

Each webhook has its own secret, checked (`X-Gitlab-Token`) before anything is read from a
delivery. Git connections lists the projects, with the reason when a webhook could not be
made. The panel tries again every 15 minutes, and at once when you change the token. It
writes a working webhook again once a day, which brings back one removed by hand. Until a
webhook reported its first push, its branch is still followed every minute.

## An image on the built-in registry

An image app deploys when its image is pushed to the [built-in registry](first-deploy.md)
again: the same repository and the same tag, `latest` when the app's image names none. This
is on by default (App → Settings → Source, **Deploy when this tag is pushed**). A push of
another tag does not deploy: call the app's deploy webhook with that `tag` to switch to it.

## Only when these paths change

For an app that is one part of a repository, **Only when these paths change** lists the
paths a push must touch, one pattern per line, from the repository's root:

| Pattern | Matches |
| --- | --- |
| `services/api` | that file, or everything under that folder |
| `services/api/` | everything under the folder |
| `*.md` | `*` and `?` stay inside one name |
| `docs/**/*.png` | `**` crosses folders |
| `!**/*.md` | leaves paths out; with only such lines, every other path deploys |

Empty means every push to the branch deploys. The files come from the commits the Git host
lists in its push event, or from comparing the two commits when the panel follows the
branch; when they are not all known (an event for a forced push, a new branch, or more
commits than it carries), the push deploys. A deploy started by hand, from CI without a
push event, or by a rollback is never filtered.

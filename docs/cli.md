# CLI

Back to the [docs index](README.md).

```
dokyr serve
dokyr setup:token                                  new one-time setup link (15 min)
dokyr owner:create --email E [--password P]
dokyr user:reset-password [--email E] [--password P]   new password, all sessions signed out
dokyr panel:version
dokyr update [--check] [--yes]                      update the panel to the newest release
```

These commands run on the server via the Laravel Go panel binary. To manage a panel from your
own machine through its API, see the [Remote CLI](remote-cli.md).

On a server, the installer adds a `dokyr` host command that runs the CLI inside the panel container (see [Install](install.md)).

`owner:create` and `user:reset-password` ask for the password on standard input when
`--password` is left out, which keeps it out of the shell history. `--email` on
`user:reset-password` is only needed to name the account explicitly.

What each command is for: [Install and update](install.md), [Backups and restore](backups.md),
[Recovery](recovery.md).

## In development

Run any command directly with `go run . <command>` (or `laravel <command>`), for example:
`go run . user:reset-password --email admin@example.com`.

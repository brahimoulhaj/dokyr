# Design: mail for every domain on the server

Status: milestones 1 and 2 built, plus forwards, forward-only domains, the webmail, SMTP for apps, domain proof by MX and claim-specific TXT, a relay, the queue page, a forwarded-mail sender rewrite and a sending limit (internal/mail, /api/mail, the Mail page, Send mail on an app). Builds on [multi-tenant.md](multi-tenant.md): each mail domain and
mailbox belongs to one organisation.

## Goal

Anyone running the panel gets email on their own domains, without being a mail admin:

- **Mailboxes for people**: `anna@shop.ma`, with IMAP/SMTP for phones and mail apps.
- **SMTP for apps**: an app sends its password resets and invoices from `noreply@shop.ma`.
- **Many domains, many organisations, one server**, each organisation seeing only its own.

Non-goals: writing a mail server, a webmail of our own, newsletters (listmonk is a template).

## Engine: Stalwart, installed and driven by the panel

The panel installs [Stalwart](https://stalw.art) (one container, Rust, AGPL) and manages
it through its admin API, as it manages Caddy for the proxy. Stalwart does SMTP, IMAP,
POP3, JMAP, CalDAV/CardDAV, DKIM/SPF/DMARC/ARC, spam filtering and per-account quotas.

**One Stalwart per server, holding every domain.** Incoming mail for all domains arrives
on port 25 of the server's IP, which one process can hold: several mail servers on one
IP cannot work. A second Stalwart only comes with a second IP or server (phase 2 of
multi-tenant.md: a dedicated mail node).

### Verified against Stalwart 1.2.4 (`stalwartlabs/stalwart:v1`, 2026-12-08)

Tried on a real container, not just read:

| Need | How |
|---|---|
| Known admin from the start | `STALWART_RECOVERY_ADMIN=admin:<secret>` env var. Stalwart warns while it is set outside recovery mode: the panel uses it once, creates its own admin, then drops it |
| First setup, no wizard | Starts in bootstrap mode (only port 8080, only `x:Bootstrap` editable). `x:Bootstrap/set` with `defaultHostname`, `defaultDomain`, `requestTlsCertificate:false` writes `/etc/stalwart/config.json` (just the RocksDB store) and returns the admin `username`/`secret`; restart to leave bootstrap mode |
| Admin API | JMAP at `POST /jmap/`, `using: ["urn:ietf:params:jmap:core","urn:stalwart:jmap"]`, HTTP Basic auth, account id from `/jmap/session` → `primaryAccounts["urn:stalwart:jmap"]` |
| Domains | `x:Domain/set` create `{name}` → id. DKIM keys (Ed25519 + RSA) are generated on creation |
| DNS records to publish | `x:Domain/get` → `dnsZoneFile`: MX, SPF, both DKIM keys, DMARC, MTA-STS, TLS-RPT, SRV for IMAP/submission/JMAP, autoconfig/autodiscover, as a zone file |
| Mailboxes | `x:Account/set` create `{"@type":"User", name, domainId, description, credentials:{"0":{"@type":"Password","secret":…}}, quotas:{maxDiskQuota:bytes}, aliases:{"0":{name, domainId}}}` → `emailAddress` = name@domain. Lists are maps keyed by index |
| Change password | `x:Account/set` update `credentials` (old password then refused: checked) |
| List a domain's mailboxes | `x:Account/query` `filter:{domainId}` |
| Delete | `x:Account/set destroy`; a domain is refused while its `DkimSignature`s exist (`objectIsLinked`): delete those first |
| Disk use | `usedDiskQuota` (read only) |
| Tenants | `x:Tenant/set` works in the free build; domains and accounts carry `memberTenantId` |
| Sending limits | `x:MtaOutboundThrottle` with `key` ⊂ {mx, remoteIp, localIp, sender, senderDomain, rcptDomain} and `rate {count, period}`; over the rate, mail is delayed, not refused |
| TLS | `x:Certificate` with the PEM as text (`certificate:{"@type":"Text","value"}`, `privateKey:{"@type":"Text","secret"}`), made the default with `x:SystemSettings.defaultCertificateId`; a renewal is an update plus the `ReloadTlsCertificates` action (`x:Action/set create {"@type":…}`), no restart |
| Listeners | After the setup: 25, 465, 993, 995, 4190, 443, 8080. No 587: the panel adds a `submission` listener (`x:NetworkListener`), which starts after a restart |
| DKIM | The Ed25519 key is made with the domain, the RSA key a moment later: the zone file lists it a few seconds after |
| Admin account id | Changes after the setup (`d333333` in bootstrap mode, then the admin's own): read from the session again |
| App passwords | `x:AppPassword/set` with `accountId` = the mailbox's own id works as admin; the create answer holds `{id, secret: "app_…"}`, shown once. `/get ids:null` lists, destroy revokes. They log in over SMTP like the password |
| Password change | Replacing `credentials` wipes the app passwords: the panel patches `credentials/<key>/secret` only |
| Forwards | `x:MailingList {name, domainId, recipients: {addr: true}}` delivers to outside addresses too; `x:Domain.catchAllAddress` takes an outside address. No SRS: the return path stays the sender's, so DMARC passes at the receiver through the sender's DKIM |
| DKIM rotation | `dkimManagement.rotateAfter` is 90 days by default, with new selectors: the panel sets it to 100 years so the records published by hand stay right |
| Network name | The container has the mail hostname as a network alias, so apps on the shared network send to `<hostname>:587` and the certificate matches |

## How it fits the panel

```
            internet
   25 465 587 993 (143 4190)         80 443
           │                           │
     ┌─────▼──────┐   certificate  ┌───▼───┐
     │  Stalwart  │◄── files ──────│ Caddy │── mail.<host> /.well-known, autoconfig
     └─────▲──────┘   (read-only)  └───────┘
           │ JMAP admin, internal network only
     ┌─────┴──────┐        SMTP 587, internal       ┌──────┐
     │   panel    │                                  │ apps │──► stalwart:587
     └────────────┘                                  └──────┘
```

- **Container**: a system container like the proxy (`<slug>-mail`), image pinned,
  volumes for `/etc/stalwart` and `/var/lib/stalwart`, on the panel's network.
  Port 8080 (admin) is never published: only the panel reaches it.
- **Admin credential**: generated by the panel, sealed in the store like other secrets.
- **Hostname**: `mail.<panel domain>` by default (one MX hostname for every domain).
- **TLS**: Caddy already gets certificates; the panel routes `mail.<host>` in Caddy (it
  answers 503 there) so it holds one. The panel reads it from the proxy's folder and gives
  it to Stalwart through the admin API, again whenever the file changes (checked every
  minute). No second ACME client fighting Caddy for port 80, no shared mount.
- **Autoconfig/autodiscover/MTA-STS**: those hostnames route through Caddy to Stalwart's
  HTTP listener, paths limited to what mail clients fetch.

## Data model (panel side)

The panel keeps the ownership and the IDs; Stalwart keeps the mail.

```
mail_server     (singleton) status, hostname, image, stalwart account id, sealed admin secret
mail_domains    id, org_id, name, stalwart_id, verified_at, created_at
mail_accounts   id, org_id, domain_id, local_part, display_name, kind (person|app),
                quota_mb, stalwart_id, app_id (for app SMTP), created_at
```

`mail_domain`, `mail_account` join the `orgOf` map, so the API scope check (scope.go)
covers them like every other resource. One Stalwart tenant per organisation
(`memberTenantId`), so Stalwart's own limits apply per customer too.

## Features

**Mail server (platform admin)** — Settings → Mail:
- Install: pulls Stalwart, bootstraps it, sets the hostname, routes `mail.<host>`.
- Checks: ports 25/465/587/993 reachable, reverse DNS (PTR) of the server IP equals the
  mail hostname (set at the host provider; the panel shows the value to set), IP on
  common blocklists, outbound port 25 open.
- Version, update, restart, disk use; the data volume backed up with volume backups.

**Domains (per organisation)** — Mail → Domains:
- Add `shop.ma`: created in Stalwart; DKIM made there.
- The records to publish, from `dnsZoneFile`, as a table with copy buttons, each checked
  live (✓/✗) with the panel's resolver, like route hostnames. MX and SPF/DKIM/DMARC first;
  SRV/autoconfig/MTA-STS marked optional.
- Multi-tenant panels: a domain is usable once a TXT `_<slug>-verify.<domain>` proves the
  organisation owns it (the DNS proof multi-tenant.md already plans for routes).
- Catch-all address, domain aliases.

**Mailboxes** — Mail → Mailboxes:
- Create `anna@shop.ma`: display name, quota, password, or an invite link where the person
  sets it.
- Aliases (`contact@` → anna), forwards, disable, reset password, app passwords.
- "Connect a device" card: IMAP/SMTP host, ports, security; autoconfig does it for most apps.
- Webmail: an app template (Roundcube or SnappyMail) wired to the server.

**SMTP for apps** — on an app, "Connect mail", like "Connect database":
- Creates a sending account `noreply@<domain>` (kind app) with a random password.
- Sets `SMTP_HOST` (the internal name), `SMTP_PORT=587`, `SMTP_USER`, `SMTP_PASSWORD`
  (secret), `SMTP_FROM`, `SMTP_SECURE` on the app. Traffic stays on the internal network.
- The panel's own invites and alerts can use the server: a built-in notification channel.

**Limits** (plans of multi-tenant.md): domains, mailboxes, total storage
(`maxDiskQuota` per account, summed per org), messages per hour per sender domain
(`MtaOutboundThrottle` keyed on `senderDomain`). A suspended organisation's accounts are
disabled; its mail stays.

## Risks

- **Deliverability** is the hard part: one IP, its reputation shared by every domain.
  The panel cannot fix a bad PTR or a blocklisted IP, only show it. An optional outbound
  relay (Amazon SES, Brevo, Mailgun) per server, later per domain, takes reputation off
  the IP.
- **One customer spamming** hurts all: sending limits per org from day one, alerts on
  queue growth and bounces, suspension stops sending at once.
- **Port 25 blocked** by some hosts (many clouds block outbound 25): the install checks
  it and points to the relay.
- **Stalwart's admin API changed in v1** (JMAP objects instead of REST): the panel talks
  to it through one small client package with tests against a real container, pinned to
  `v1` and a known minor version.
- **Licence**: Stalwart is AGPL-3.0; run unmodified as a separate container, it does not
  affect the panel's licence. Its enterprise features (some multi-tenant extras) stay unused.

## Milestones

1. **Mail server and mailboxes**: install and bootstrap Stalwart, certificate from Caddy,
   domains with DNS records and live checks, mailboxes, aliases, password reset. One org
   is enough to start; the tables already carry `org_id`.
2. **SMTP for apps** (built): "Send mail" on an app makes or reuses a mailbox, gives the
   app its own app password and sets `SMTP_HOST/PORT/SECURE/USER/PASSWORD/FROM`
   (`mail_app_links`); disconnecting or deleting the app revokes it. App passwords per
   mailbox, and "Send alerts" makes an email notification channel through the server.
- **Built after milestone 2**: forwards and a catch-all per domain, forward-only domains
  (no mailboxes), and the webmail: Roundcube (`roundcube/roundcubemail:1.6.12-apache`,
  SQLite) on the mail hostname at `/webmail` (and `/`), reading over IMAP 993 and sending
  over 587 on the mail hostname, so it needs the certificate to be a public one. The Mail
  page has Domains and Server tabs; a domain has Mailboxes, Forwards, DNS records and
  Settings.
- **SMTP for apps** on a domain, for apps hosted elsewhere: a sending address (made or
  reused) and an app password, with host, port and the `SMTP_*` variables to copy.
3. **Organisations**: domain ownership proof (built: on a multi-tenant panel a domain
   added by someone other than a platform admin is *pending*, kept in the panel only,
   until "Verify" finds both the expected MX and the TXT value for this claim; then it goes on the server. A
   name left unproven 7 days can be added by another team). Left: Stalwart tenants,
   limits per plan, suspension.
4. **Deliverability and extras**. Built:
   - **Relay** (Mail → Server, owner only): a Stalwart `Relay` route (`dokyr-relay`) and
     the outbound strategy's route pointed at it for non-local domains; password sealed.
   - **Queue** tab: `x:QueuedMessage` with each recipient's state, error and the host
     that answered; retry now (sets `nextRetry`) or delete. A team sees the messages sent
     from its own domains.
   - **Forwarded mail's sender**: Stalwart 1.2.4 has no SRS. A system Sieve script
     (`dokyr-forwards`) run at the RCPT stage sets the envelope sender of mail to a
     forward, or to any address of a forward-only domain, to that address, so SPF passes
     for the forwarding domain; bounces (empty sender) are left alone. A new script needs
     a settings reload before the stage may name it.
   - **Sending limit** (Mail → Server): one `x:MtaInboundThrottle` keyed by sender
     domain for signed-in senders of local domains, so N messages an hour per domain;
     past it "452 try again later". A rule with no key shares its count with any other
     rule of the same rate, so a per-team count is not possible this way.
   Left: PTR/blocklist checks, DMARC reports, bounce history (only the queue shows
   errors; refused mail bounces to its sender), an alert when a domain hits its limit.

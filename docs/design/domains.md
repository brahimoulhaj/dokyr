# Domains and authoritative DNS

Open **Domains** to see the hostnames of routes, redirects, built-in services,
mail and managed DNS zones. Selecting a hostname shows its routes and those
of its subdomains. Opening a new name is a preview until you add a route,
redirect, mail domain or zone. Existing bookmarks for /routing open the same page.

## Enable hosting

The server owner can choose **Enable PowerDNS**. The operation appears in
Queue while Docker pulls the official PowerDNS Authoritative 5.0 image,
starts it and checks its API. It uses the shared Docker network. Only DNS
on port 53, TCP and UDP, is published. Keep those ports free and reachable
on the server. The API key lives in powerdns.key in the panel data directory.
Zone data lives in a separate Docker volume, dokyr-powerdns-data. Back up
that volume separately. Disabling the service keeps the volume and stops
answering queries for all its zones.

## Delegate a domain

1. Point one or two shared nameserver hostnames at the server using your external
   provider. Save them under **Domains → PowerDNS → Shared nameservers**.
   Changes apply to new zones only.
2. Choose **Add domain → Host DNS with PowerDNS**, or open an existing domain's
   **DNS records** tab. Select **Import existing DNS records** to review public
   answers from Cloudflare for the domain and common hosts. Compare them with
   your current provider. Custom names, DKIM selectors and addresses behind
   a proxy can be missing. Enter any missing record sets in DNS
   presentation format, one value per line. Use @ for the apex, quote TXT
   values and end host targets such as MX destinations with a dot.
3. Verify the answers directly against the server, including over TCP.
   For example, run `dig @SERVER_IP example.org SOA` and
   `dig +tcp @SERVER_IP example.org NS` with your own values.
4. Copy the shared nameservers from the zone for the registrar. Two names
   on the same server provide no redundancy. Some registrars require separate
   addresses and a secondary DNS server.
5. Coordinate existing DNSSEC DS records with the registrar before switching.
   This integration creates unsigned zones. Change the delegation only after
   checking all required records, then verify public resolution.

## Mail

Enable the mail server first. Adding mail to an exact managed zone publishes
the records supplied by Stalwart for supported mail features. Creating a zone
for an existing mail domain also triggers synchronization. Pending ownership
proofs are excluded. Check that the mail server hostname has a working address
record. Existing conflicting mail sets are left for manual review. Use **Sync
missing mail records** to retry. Removing mail does not delete DNS records.

See the [PowerDNS Docker instructions](https://github.com/PowerDNS/pdns/blob/master/Docker-README.md)
and [zone API](https://doc.powerdns.com/authoritative/http-api/zone.html).

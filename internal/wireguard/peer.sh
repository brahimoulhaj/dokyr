set -euo pipefail
umask 077
exec 9>/run/dokyr-wg.lock
flock -n 9
conf=/etc/wireguard/dokyr-wg.conf
grep -qx '# Dokyr manager' "$conf"
test "$(wg show dokyr-wg public-key)" = "$manager"
test "$key" != "$manager"
addr=$(awk -v key="$key" '$1=="PublicKey" {found=($3==key)} found && $1=="AllowedIPs" {print $3;exit}' "$conf")
if test -z "$addr"; then
    addr=$(awk '$1=="AllowedIPs" {used[$3]=1}
        END {for (i=2;i<=254;i++) {
            ip="192.168.231." i "/32"
            if (!(ip in used)) {print ip;exit}
        }}' "$conf")
    test -n "$addr"
    tmp=$(mktemp "$conf.XXXXXX")
    cat "$conf" >"$tmp"
    printf '\n[Peer]\nPublicKey = %s\nAllowedIPs = %s\n' "$key" "$addr" >>"$tmp"
    mv "$tmp" "$conf"
fi
wg set dokyr-wg peer "$key" allowed-ips "$addr"
echo "dokyr-address ${addr%/*}"

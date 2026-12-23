set -euo pipefail
umask 077
dev=dokyr-wg
conf=/etc/wireguard/$dev.conf
unit=wg-quick@$dev
exec 9>/run/dokyr-wg.lock
flock -n 9
fail() { echo "dokyr-error: $1" >&2; exit 1; }
command -v systemctl >/dev/null && test -d /run/systemd/system || fail "systemd is required"
if ! command -v wg-quick >/dev/null || ! command -v nft >/dev/null; then
    command -v apt-get >/dev/null || fail "Install wireguard-tools first"
    export DEBIAN_FRONTEND=noninteractive
    apt-get -qq update && apt-get -qq install -y --no-install-recommends wireguard-tools nftables || fail "Could not install wireguard-tools"
fi
command -v iptables >/dev/null || fail "Install iptables first"
mkdir -p /etc/wireguard
if test -e "$conf"; then
    grep -qx "# Dokyr $role" "$conf" || fail "Unmanaged dokyr-wg configuration"
elif ip link show "$dev" >/dev/null 2>&1 || test -n "$(ip -4 route show match 192.168.231.0/24 | grep -v '^default ' || true)$(ip -4 route show root 192.168.231.0/24)"; then
    fail "Interface or route conflicts with 192.168.231.0/24"
fi

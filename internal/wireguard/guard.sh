protect_swarm() {
# Docker may listen on wildcard addresses even with --advertise-addr.
# Keep the guard active when the tunnel is stopped or loses a handshake.
guard=/etc/systemd/system/dokyr-wg-guard.service
command -v nft >/dev/null || fail "Install nftables first"
if test -e "$guard"; then
    grep -Fxq '# Dokyr WireGuard' "$guard" || fail "Unmanaged firewall unit"
elif nft list table inet dokyr_wg >/dev/null 2>&1; then
    fail "Unmanaged firewall table"
fi
cat >/etc/wireguard/dokyr-wg.nft <<'RULES'
table inet dokyr_wg
flush table inet dokyr_wg
table inet dokyr_wg {
    chain input {
        type filter hook input priority -10; policy accept;
        iifname { "lo", "dokyr-wg" } return
        tcp dport { 2377, 7946 } drop
        udp dport { 4789, 7946 } drop
    }
}
RULES
nft -c -f /etc/wireguard/dokyr-wg.nft
cat > "$guard" <<'UNIT'
# Dokyr WireGuard
[Unit]
Description=Restrict Swarm traffic to Dokyr WireGuard
After=nftables.service wg-quick@dokyr-wg.service
Before=docker.service
[Service]
Type=oneshot
RemainAfterExit=yes
ExecStart=/usr/sbin/nft -f /etc/wireguard/dokyr-wg.nft
[Install]
WantedBy=multi-user.target
UNIT
if test "$role" = worker; then
    # On simultaneous boot, let the manager open its gossip listener first.
    # Never hold up local Docker indefinitely if the manager is offline.
    cat >> "$guard" <<'UNIT'
[Service]
ExecStartPost=-/usr/bin/timeout 30 /bin/bash -c 'if ! ip link show dokyr-wg >/dev/null 2>&1; then exit 0; fi; until echo >/dev/tcp/192.168.231.1/7946; do sleep 1; done'
UNIT
fi
systemctl daemon-reload
systemctl enable dokyr-wg-guard.service
systemctl restart dokyr-wg-guard.service || fail "Could not restrict Swarm ports"
}

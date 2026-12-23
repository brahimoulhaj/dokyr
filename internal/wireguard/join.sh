test "$(wg pubkey < "$file")" = "$key" || fail "Wrong worker key"
if test -e "$conf"; then
    grep -Fxq "Address = $addr/24" "$conf" && grep -Fxq "PublicKey = $manager" "$conf" && grep -Fxq "Endpoint = $endpoint:51820" "$conf" || fail "Worker configuration differs"
else
    tmp=$(mktemp "$conf.XXXXXX")
    cat >"$tmp" <<CFG
# Dokyr worker
[Interface]
Address = $addr/24
PrivateKey = $(cat "$file")
[Peer]
PublicKey = $manager
Endpoint = $endpoint:51820
AllowedIPs = 192.168.231.0/24
PersistentKeepalive = 25
CFG
    mv "$tmp" "$conf"
fi
protect_swarm
systemctl enable --now "$unit"
timeout 12 bash -c 'until echo >/dev/tcp/192.168.231.1/2377; do sleep 1; done' 2>/dev/null || fail "Manager unreachable through WireGuard"
read -rs -p "Swarm worker token: " token </dev/tty
echo
docker swarm join --advertise-addr "$addr" --listen-addr "$addr:2377" --data-path-addr "$addr" --token "$token" 192.168.231.1:2377

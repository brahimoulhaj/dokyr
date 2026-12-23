test "$(docker info --format '{{.Swarm.LocalNodeState}}')" = inactive || fail "Worker already belongs to a swarm"
file=/etc/wireguard/dokyr-wg.key
if ! test -s "$file"; then
    test ! -e "$conf" || fail "Restore the original worker key"
    wg genkey > "$file"
fi
echo "Worker public key"
wg pubkey < "$file"

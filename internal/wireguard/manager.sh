if ! test -e "$conf"; then
    test -z "$(ss -H -lun 'sport = :51820')" || fail "UDP 51820 is in use"
    tmp=$(mktemp "$conf.XXXXXX")
    cat > "$tmp" <<CFG
# Dokyr manager
[Interface]
Address = 192.168.231.1/24
ListenPort = 51820
PrivateKey = $(wg genkey)
PostUp = iptables -I FORWARD -i %i -o %i -j ACCEPT
PostDown = iptables -D FORWARD -i %i -o %i -j ACCEPT
CFG
    mv "$tmp" "$conf"
fi
protect_swarm
systemctl enable --now "$unit" || fail "Check wg-quick@dokyr-wg on the manager"
ip -4 addr show "$dev" | grep -q 'inet 192.168.231.1/24 ' || fail "Wrong manager address"
echo "dokyr-key $(wg show "$dev" public-key)"

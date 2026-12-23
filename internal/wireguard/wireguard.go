// Package wireguard provisions a private hub on the Docker host. Private
// keys are generated on each host and never travel through the panel.
package wireguard

import (
	"context"
	"crypto/ecdh"
	_ "embed"
	"encoding/base64"
	"errors"
	"fmt"
	"net/netip"
	"strings"
)

const Address = "192.168.231.1"

//go:embed setup.sh
var setup string

//go:embed guard.sh
var guard string

//go:embed manager.sh
var manager string

//go:embed peer.sh
var peer string

//go:embed worker.sh
var worker string

//go:embed join.sh
var join string

type Runner func(context.Context, string) (string, error)

func ValidKey(key string) bool {
	raw, err := base64.StdEncoding.DecodeString(key)
	if err != nil || base64.StdEncoding.EncodeToString(raw) != key {
		return false
	}
	pub, err := ecdh.X25519().NewPublicKey(raw)
	if err != nil {
		return false
	}
	// Reject low-order public keys as well as malformed encodings.
	probe, _ := ecdh.X25519().NewPrivateKey(make([]byte, 32))
	_, err = probe.ECDH(pub)
	return err == nil
}

func (run Runner) Manager(ctx context.Context) (string, error) {
	if run == nil {
		return "", errors.New("WireGuard unavailable")
	}
	out, err := run(ctx, "#!/bin/bash\nrole=manager\n"+setup+guard+manager)
	if err == nil {
		_, key, ok := strings.Cut(out, "dokyr-key ")
		if ok && ValidKey(strings.TrimSpace(key)) {
			return strings.TrimSpace(key), nil
		}
	}
	for _, line := range strings.Split(out, "\n") {
		if strings.HasPrefix(line, "dokyr-error: ") {
			return "", errors.New(line)
		}
	}
	return "", errors.New("WireGuard setup failed. Check systemd, wireguard-tools and the host network")
}

func workerCommand(extra string) string {
	return "sudo bash <<'DOKYR_WIREGUARD'\nrole=worker\n" + setup + worker + extra + "DOKYR_WIREGUARD"
}
func Prepare() string { return workerCommand("") }

func Endpoint(s string) bool {
	ip, err := netip.ParseAddr(s)
	return err == nil && ip.Is4() && ip.IsGlobalUnicast() && !netip.MustParsePrefix("192.168.231.0/24").Contains(ip)
}

func (run Runner) Add(ctx context.Context, hub, key, endpoint string) (string, string, error) {
	if run == nil || !ValidKey(hub) || !ValidKey(key) || key == hub || !Endpoint(endpoint) {
		return "", "", errors.New("invalid WireGuard peer")
	}
	vars := fmt.Sprintf("manager='%s'\nkey='%s'\n", hub, key)
	out, err := run(ctx, "#!/bin/bash\n"+vars+peer)
	_, value, ok := strings.Cut(out, "dokyr-address ")
	addr, parseErr := netip.ParseAddr(strings.TrimSpace(value))
	if err != nil || !ok || parseErr != nil || !netip.MustParsePrefix("192.168.231.0/24").Contains(addr) || addr.As4()[3] < 2 || addr.As4()[3] == 255 {
		return "", "", errors.New("cannot register WireGuard peer. Check the manager interface and peer capacity")
	}
	return addr.String(), workerCommand(vars + "addr=" + addr.String() + "\nendpoint=" + endpoint + "\n" + guard + join), nil
}

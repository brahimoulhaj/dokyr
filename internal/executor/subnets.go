package executor

import (
	"context"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"strings"

	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/client"

	"panel/internal/brand"
)

// Docker cuts the network of every VPC and isolated workload out of its own address
// ranges, which by default hold about 30 networks for the whole server. Once they are
// used up, bridges get a range from here: room for 1024 more. The ranges of the daemon
// (default-address-pools) still go first, so that whoever set them keeps control.
var spareSubnets = netip.MustParsePrefix("10.212.0.0/14")

const spareSubnetBits = 24

// createBridge creates a bridge network and returns its ID.
func (d *Docker) createBridge(ctx context.Context, name string, opts client.NetworkCreateOptions) (string, error) {
	res, err := d.cli.NetworkCreate(ctx, name, opts)
	if err == nil || !addressPoolsFull(err) {
		return res.ID, err
	}
	list, listErr := d.cli.NetworkList(ctx, client.NetworkListOptions{})
	if listErr != nil {
		return "", listErr
	}
	taken := hostRoutes()
	for _, n := range list.Items {
		for _, c := range n.IPAM.Config {
			taken = append(taken, c.Subnet)
		}
	}
	for subnet := range freeSubnets(spareSubnets, spareSubnetBits, taken) {
		opts.IPAM = &network.IPAM{Config: []network.IPAMConfig{{Subnet: subnet}}}
		res, createErr := d.cli.NetworkCreate(ctx, name, opts)
		if createErr == nil || !strings.Contains(createErr.Error(), "Pool overlaps") {
			return res.ID, createErr
		}
		// Another Docker user took it since the list was read.
	}
	return "", fmt.Errorf("no free subnet in %s either: %w", spareSubnets, err)
}

// addressPoolsFull recognises the daemon's answer when its ranges are used up, in the
// words of Docker 27 and later, and of the versions before. It has no error code.
func addressPoolsFull(err error) bool {
	return strings.Contains(err.Error(), "all predefined address pools have been fully subnetted") ||
		strings.Contains(err.Error(), "could not find an available, non-overlapping IPv4 address pool")
}

// freeSubnets yields the subnets of pool that overlap none of taken, in order.
func freeSubnets(pool netip.Prefix, bits int, taken []netip.Prefix) func(yield func(netip.Prefix) bool) {
	return func(yield func(netip.Prefix) bool) {
		first := pool.Masked().Addr().As4()
		start, step := binary.BigEndian.Uint32(first[:]), uint32(1)<<(32-bits)
	next:
		for i := range uint32(1) << (bits - pool.Bits()) {
			var ip [4]byte
			binary.BigEndian.PutUint32(ip[:], start+i*step)
			subnet := netip.PrefixFrom(netip.AddrFrom4(ip), bits)
			for _, t := range taken {
				if t.IsValid() && t.Overlaps(subnet) {
					continue next
				}
			}
			if !yield(subnet) {
				return
			}
		}
	}
}

// hostRoutes lists the networks the host has a route to, such as a provider's private
// network or a VPN: a bridge on one of them would hide it from the whole server. The host's
// /proc is mounted for its metrics; without it there is nothing to go by.
func hostRoutes() []netip.Prefix {
	root := os.Getenv(brand.EnvPrefix() + "HOST_PROC")
	if root == "" {
		root = "/host/proc"
		if _, err := os.Stat(root + "/stat"); err != nil {
			root = "/proc" // not in a container
		}
	}
	b, err := os.ReadFile(filepath.Join(root, "1/net/route"))
	if err != nil {
		return nil
	}
	return parseRoutes(string(b))
}

// parseRoutes reads /proc/net/route: interface, destination, gateway, flags, three
// counters, mask; addresses in little-endian hex. A route wider than the spare range, like
// the default one or all of 10.0.0.0/8, does not say that a part of it is in use.
func parseRoutes(s string) []netip.Prefix {
	var out []netip.Prefix
	for _, line := range strings.Split(s, "\n") {
		f := strings.Fields(line)
		if len(f) < 8 {
			continue
		}
		dst, err1 := hex.DecodeString(f[1])
		mask, err2 := hex.DecodeString(f[7])
		if err1 != nil || err2 != nil || len(dst) != 4 || len(mask) != 4 {
			continue
		}
		bits := 0
		for m := binary.LittleEndian.Uint32(mask); m&(1<<31) != 0; m <<= 1 {
			bits++
		}
		if bits < spareSubnets.Bits() {
			continue
		}
		out = append(out, netip.PrefixFrom(netip.AddrFrom4([4]byte{dst[3], dst[2], dst[1], dst[0]}), bits))
	}
	return out
}

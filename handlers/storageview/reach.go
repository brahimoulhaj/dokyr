package storageview

import (
	"context"
	"net"
	"net/netip"
	"strings"
	"time"

	"go.laravel.com/web"
)

// cgnat is the shared address space of carrier NAT (and of some private overlays).
var cgnat = netip.MustParsePrefix("100.64.0.0/10")

func internalAddr(a netip.Addr) bool {
	a = a.Unmap()
	return a.IsLoopback() || a.IsPrivate() || a.IsLinkLocalUnicast() || a.IsLinkLocalMulticast() ||
		a.IsMulticast() || a.IsUnspecified() || cgnat.Contains(a)
}

// LookupHost resolves an endpoint's name; a test swaps it.
var LookupHost = net.DefaultResolver.LookupHost

// mayReach refuses (for a non-admin) an endpoint that names an address inside the server's
// own networks: the panel would make the request from where those are reachable. A name
// that does not resolve is let through; the check then fails on its own.
func mayReach(r *web.Request, hostport string) *web.Response {
	host := hostport
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		host = h
	}
	host = strings.Trim(host, "[]")
	var addrs []string
	if _, err := netip.ParseAddr(host); err == nil {
		addrs = []string{host}
	} else {
		ctx, cancel := context.WithTimeout(r, 3*time.Second)
		addrs, _ = LookupHost(ctx, host)
		cancel()
	}
	for _, raw := range addrs {
		if a, err := netip.ParseAddr(raw); err == nil && internalAddr(a) {
			return web.Invalid("endpoint", host+" is an address inside the server's own network; ask an admin to add it")
		}
	}
	return nil
}

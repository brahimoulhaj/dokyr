package services

import (
	"net"
	"strconv"
	"strings"

	"app/internal/store"
)

type RoutePorts struct {
	HTTP  int `json:"http"`
	HTTPS int `json:"https"`
}

// URL uses the published port while the proxy and DNS keep the bare hostname.
func (p RoutePorts) URL(route store.Route) string {
	scheme, port, standard := "https://", p.HTTPS, 443
	if route.TLSMode == store.TLSHTTPOnly {
		scheme, port, standard = "http://", p.HTTP, 80
	}
	host := route.Hostname
	if port > 0 && port != standard {
		host = net.JoinHostPort(host, strconv.Itoa(port))
	}
	return scheme + host + strings.TrimSuffix(route.Path, "/")
}

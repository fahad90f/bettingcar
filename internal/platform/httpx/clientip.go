package httpx

import (
	"net/http"
	"net/netip"
	"strings"
)

// ClientIP returns the address of the client that originated the request.
//
// The address of the direct peer is used unless that peer is one of trustedProxies,
// in which case the X-Forwarded-For header it sent is consulted. The header is read
// from the right, the end written by the nearest proxy, and the first address that
// is not itself a trusted proxy is the client. Everything further left was supplied
// by that client and is ignored, so a caller cannot choose its own address by
// sending the header.
//
// The zero Addr is returned when the peer address cannot be parsed.
func ClientIP(r *http.Request, trustedProxies []netip.Prefix) netip.Addr {
	client, _ := resolveClient(r, trustedProxies)
	return client
}

// resolveClient is ClientIP, and reports besides whether the address it returns is
// only the nearest one known, because the entry before it could not be read.
func resolveClient(r *http.Request, trustedProxies []netip.Prefix) (client netip.Addr, malformed bool) {
	client = parseHop(r.RemoteAddr)
	if !client.IsValid() || !isTrusted(client, trustedProxies) {
		return client, false
	}
	hops := forwardedFor(r)
	for i := len(hops) - 1; i >= 0; i-- {
		hop := parseHop(hops[i])
		if !hop.IsValid() {
			return client, true // nothing left of a malformed entry can be relied on
		}
		client = hop
		if !isTrusted(hop, trustedProxies) {
			break
		}
	}
	return client, false
}

// forwardedFor returns the entries of every X-Forwarded-For header, in order.
func forwardedFor(r *http.Request) []string {
	var hops []string
	for _, header := range r.Header.Values("X-Forwarded-For") {
		hops = append(hops, strings.Split(header, ",")...)
	}
	return hops
}

// parseHop reads an address written as "ip", "ip:port" or "[ipv6]:port".
func parseHop(s string) netip.Addr {
	s = strings.TrimSpace(s)
	if addr, err := netip.ParseAddr(s); err == nil {
		return addr.Unmap().WithZone("")
	}
	if addrPort, err := netip.ParseAddrPort(s); err == nil {
		return addrPort.Addr().Unmap().WithZone("")
	}
	return netip.Addr{}
}

func isTrusted(addr netip.Addr, proxies []netip.Prefix) bool {
	for _, prefix := range proxies {
		if prefix.Contains(addr) {
			return true
		}
	}
	return false
}

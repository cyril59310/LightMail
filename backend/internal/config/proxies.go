package config

import (
	"net"
	"net/netip"
)

// localNetworks lists the networks of this machine's interfaces (replaced in
// tests).
var localNetworks = func() []netip.Prefix {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return nil
	}
	var out []netip.Prefix
	for _, a := range addrs {
		n, ok := a.(*net.IPNet)
		if !ok {
			continue
		}
		ip, ok := netip.AddrFromSlice(n.IP)
		if !ok {
			continue
		}
		ones, _ := n.Mask.Size()
		out = append(out, netip.PrefixFrom(ip.Unmap(), ones).Masked())
	}
	return out
}

// autoTrustedProxies is the default of TRUSTED_PROXIES: loopback, plus the
// private networks this machine is directly attached to. In a container that
// is the Docker network shared with the bundled Caddy or cloudflared, and the
// gateway through which a proxy on the host reaches the published port. Other
// machines of the LAN, other private networks and public networks are not
// trusted: a client there cannot choose its address with X-Forwarded-For to
// slip past the per-IP login limits.
func autoTrustedProxies() []netip.Prefix {
	out := []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8"), netip.MustParsePrefix("::1/128")}
	seen := map[netip.Prefix]bool{}
	for _, p := range localNetworks() {
		a := p.Addr()
		// Only private networks: a public interface network (a VPS's /24)
		// would trust other customers of the hosting provider.
		if !a.IsPrivate() || a.IsLoopback() || seen[p] {
			continue
		}
		seen[p] = true
		out = append(out, p)
	}
	return out
}

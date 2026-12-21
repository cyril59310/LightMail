package config

import (
	"net/netip"
	"testing"
)

func TestTrustedProxiesAuto(t *testing.T) {
	orig := localNetworks
	defer func() { localNetworks = orig }()
	localNetworks = func() []netip.Prefix {
		return []netip.Prefix{
			netip.MustParsePrefix("127.0.0.0/8"),
			netip.MustParsePrefix("172.18.0.0/16"),  // Docker network
			netip.MustParsePrefix("51.68.10.0/24"),  // public interface of a VPS
			netip.MustParsePrefix("fe80::/64"),      // link-local
			netip.MustParsePrefix("fd12:3456::/64"), // ULA
			netip.MustParsePrefix("172.18.0.0/16"),  // duplicate
		}
	}
	has := func(ps []netip.Prefix, addr string) bool {
		a := netip.MustParseAddr(addr)
		for _, p := range ps {
			if p.Contains(a) {
				return true
			}
		}
		return false
	}

	c, err := load(envMap(map[string]string{"LIGHTMAIL_MASTER_KEY": testKey}))
	if err != nil {
		t.Fatal(err)
	}
	for _, ok := range []string{"127.0.0.1", "::1", "172.18.0.1", "fd12:3456::9"} {
		if !has(c.TrustedProxies, ok) {
			t.Errorf("%s should be trusted: %v", ok, c.TrustedProxies)
		}
	}
	// The rest of the LAN, other private ranges, public neighbours and
	// link-local are not.
	for _, no := range []string{"192.168.1.20", "10.0.0.5", "172.17.0.2", "51.68.10.7", "fe80::1", "8.8.8.8"} {
		if has(c.TrustedProxies, no) {
			t.Errorf("%s should not be trusted: %v", no, c.TrustedProxies)
		}
	}
	if len(c.TrustedProxies) != 4 {
		t.Errorf("duplicates or extras: %v", c.TrustedProxies)
	}

	// An explicit list replaces the default and can include "auto".
	c, err = load(envMap(map[string]string{"LIGHTMAIL_MASTER_KEY": testKey, "LIGHTMAIL_TRUSTED_PROXIES": "auto, 10.20.0.0/16"}))
	if err != nil {
		t.Fatal(err)
	}
	if !has(c.TrustedProxies, "10.20.3.4") || !has(c.TrustedProxies, "172.18.0.1") {
		t.Fatalf("auto + CIDR: %v", c.TrustedProxies)
	}
	c, err = load(envMap(map[string]string{"LIGHTMAIL_MASTER_KEY": testKey, "LIGHTMAIL_TRUSTED_PROXIES": "10.20.0.0/16"}))
	if err != nil || has(c.TrustedProxies, "127.0.0.1") {
		t.Fatalf("explicit list: %v %v", c.TrustedProxies, err)
	}
}
